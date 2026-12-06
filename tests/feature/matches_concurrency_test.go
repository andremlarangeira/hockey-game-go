package feature_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/db/postgres"
	"go.laravel.com/laraveltest"
	"uuid"

	"app/bootstrap"
	"app/database/factories"
	"app/models"
	"app/tenancy"
	"app/tests"
)

func randomRaceSuffix(t *testing.T) string {
	t.Helper()
	var buf [6]byte
	if _, err := rand.Read(buf[:]); err != nil {
		t.Fatalf("rand read: %v", err)
	}
	return hex.EncodeToString(buf[:])
}

// newConcurrentTestClient boots a test application without RefreshDatabase so
// concurrent goroutines run against real committed transactions in either a
// temporary SQLite WAL file (t.TempDir) or an ephemeral PostgreSQL database.
func newConcurrentTestClient(t *testing.T) *laraveltest.Client {
	t.Helper()

	baseURL := tests.DatabaseURL()
	targetURL := ""

	if strings.HasPrefix(baseURL, "postgres://") || strings.HasPrefix(baseURL, "postgresql://") {
		adminConn, err := db.Open(db.Config{URL: baseURL}, postgres.Driver)
		if err != nil {
			t.Fatalf("open postgres admin connection: %v", err)
		}
		dbName := "hockey_race_" + randomRaceSuffix(t)
		if _, err := adminConn.Exec(context.Background(), fmt.Sprintf(`CREATE DATABASE "%s"`, dbName)); err != nil {
			_ = adminConn.Close()
			t.Fatalf("create ephemeral postgres db %s: %v", dbName, err)
		}

		// Register cleanup BEFORE laraveltest.New so LIFO runs this AFTER the app pool closes.
		t.Cleanup(func() {
			_, _ = adminConn.Exec(context.Background(), fmt.Sprintf(`DROP DATABASE IF EXISTS "%s" WITH (FORCE)`, dbName))
			_ = adminConn.Close()
		})

		parsed, err := url.Parse(baseURL)
		if err != nil {
			t.Fatalf("parse postgres url: %v", err)
		}
		parsed.Path = "/" + dbName
		targetURL = parsed.String()
	} else {
		targetURL = "sqlite:" + filepath.Join(t.TempDir(), "concurrent.sqlite")
	}

	client := laraveltest.New(t, bootstrap.Options(), laraveltest.Env(map[string]string{
		"APP_NAME":             "Hockey Game",
		"APP_ENV":              "testing",
		"APP_DEBUG":            "true",
		"APP_URL":              "http://example.com",
		"BCRYPT_ROUNDS":        "4",
		"BROADCAST_CONNECTION": "discard",
		"CACHE_STORE":          "memory",
		"DATABASE_URL":         targetURL,
		"DB_MAX_CONNECTIONS":   "24",
		"DEMO_SEED_ALLOW":      "",
		"DEMO_SEED_PASSWORD":   "",
		"FEATURE_STORE":        "memory",
		"INERTIA_SSR":          "false",
		"MAIL_MAILER":          "log",
		"OTEL_SDK_DISABLED":    "true",
		"PUBLIC_DISK_ROOT":     "",
		"QUEUE_CONNECTION":     "sync",
		"REGISTRATION_ENABLED": "false",
		"SEARCH_ENGINE":        "database",
		"SESSION_DRIVER":       "memory",
		"SMS_SENDER":           "log",
		"WORKFLOW_STORE":       "memory",
	}))
	client.CommandArgs([]string{"migrate", "--force"}).AssertSuccessful()
	return client
}

func TestMatchStoreConcurrentClientUUIDRace(t *testing.T) {
	client := newConcurrentTestClient(t)
	team := client.Create(factories.User)
	scorer := client.Create(factories.Player.For("user", team), func(p *models.Player) {
		p.Name = "Corredor"
		p.JerseyNumber = 10
	})
	assist := client.Create(factories.Player.For("user", team), func(p *models.Player) {
		p.Name = "Assistente"
		p.JerseyNumber = 11
	})

	payload := makeMatchPayload(t, client, team, scorer, &assist)
	goal0 := payload["goals"].([]any)[0].(map[string]any)
	goal0["assist_id"] = assist.ID
	goal0["assist_name"] = assist.Name
	clientUUID := uuid.New().String()
	payload["client_uuid"] = clientUUID
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}

	const workers = 16
	type outcome struct {
		status    int
		id        int64
		url       string
		duplicate *bool
		bodyErr   string
	}
	results := make([]outcome, workers)

	start := make(chan struct{})
	var ready sync.WaitGroup
	var wg sync.WaitGroup
	ready.Add(workers)
	wg.Add(workers)

	for i := range workers {
		browser := client.NewBrowser().ActingAs(&team)
		go func(idx int, b *laraveltest.Client) {
			defer wg.Done()
			ready.Done()
			<-start

			res := b.WithHeader("Accept", "application/json").
				PostBody("/partidas", "application/json", bodyBytes)

			var parsed struct {
				ID        int64  `json:"id"`
				URL       string `json:"url"`
				Duplicate *bool  `json:"duplicate"`
			}
			if decErr := json.Unmarshal([]byte(res.Body), &parsed); decErr != nil {
				results[idx] = outcome{status: res.Status, bodyErr: decErr.Error()}
				return
			}
			results[idx] = outcome{
				status:    res.Status,
				id:        parsed.ID,
				url:       parsed.URL,
				duplicate: parsed.Duplicate,
			}
		}(i, browser)
	}

	ready.Wait()
	close(start)
	wg.Wait()

	createdCount := 0
	duplicateCount := 0
	var canonicalID int64
	var canonicalURL string

	for i, r := range results {
		if r.bodyErr != "" {
			t.Fatalf("worker %d status=%d json err=%s", i, r.status, r.bodyErr)
		}
		if r.id <= 0 || r.url == "" {
			t.Fatalf("worker %d returned empty id/url: %+v", i, r)
		}
		if canonicalID == 0 {
			canonicalID = r.id
			canonicalURL = r.url
		} else if r.id != canonicalID || r.url != canonicalURL {
			t.Fatalf("worker %d mismatch id/url: got (%d, %q), want (%d, %q)", i, r.id, r.url, canonicalID, canonicalURL)
		}

		switch r.status {
		case http.StatusCreated:
			if r.duplicate != nil {
				t.Fatalf("worker %d returned 201 with unexpected duplicate=%v", i, *r.duplicate)
			}
			createdCount++
		case http.StatusOK:
			if r.duplicate == nil || !*r.duplicate {
				t.Fatalf("worker %d returned 200 without duplicate=true: %+v", i, r)
			}
			duplicateCount++
		default:
			t.Fatalf("worker %d unexpected status %d", i, r.status)
		}
	}

	if createdCount != 1 || duplicateCount != workers-1 {
		t.Fatalf("created=%d duplicate=%d, want 1 and %d", createdCount, duplicateCount, workers-1)
	}

	ctx := client.ActingAs(&team).Context()
	if cnt, err := tenancy.Query[models.HockeyMatch](ctx, nil).Count(ctx); err != nil || cnt != 1 {
		t.Fatalf("matches count = %d, err = %v, want 1", cnt, err)
	}
	if cnt, err := tenancy.Query[models.Goal](ctx, nil).Count(ctx); err != nil || cnt != 1 {
		t.Fatalf("goals count = %d, err = %v, want 1", cnt, err)
	}
	if cnt, err := tenancy.Query[models.MatchPlayer](ctx, nil).Count(ctx); err != nil || cnt != 3 {
		t.Fatalf("match_players count = %d, err = %v, want 3", cnt, err)
	}
}

func TestMatchStoreSameClientUUIDAcrossDifferentTenants(t *testing.T) {
	client := newConcurrentTestClient(t)
	teamA := client.Create(factories.User)
	scorerA := client.Create(factories.Player.For("user", teamA))
	teamB := client.Create(factories.User)
	scorerB := client.Create(factories.Player.For("user", teamB))

	sharedUUID := uuid.New().String()
	payloadA := makeMatchPayload(t, client, teamA, scorerA, nil)
	payloadA["client_uuid"] = sharedUUID
	bytesA, err := json.Marshal(payloadA)
	if err != nil {
		t.Fatalf("marshal payloadA: %v", err)
	}

	payloadB := makeMatchPayload(t, client, teamB, scorerB, nil)
	payloadB["client_uuid"] = sharedUUID
	bytesB, err := json.Marshal(payloadB)
	if err != nil {
		t.Fatalf("marshal payloadB: %v", err)
	}

	type resInfo struct {
		status int
		id     int64
		url    string
		dup    bool
	}
	var outA, outB resInfo
	start := make(chan struct{})
	var ready sync.WaitGroup
	var wg sync.WaitGroup
	ready.Add(2)
	wg.Add(2)

	send := func(b *laraveltest.Client, raw []byte, dst *resInfo) {
		defer wg.Done()
		ready.Done()
		<-start
		res := b.WithHeader("Accept", "application/json").PostBody("/partidas", "application/json", raw)
		var parsed struct {
			ID        int64  `json:"id"`
			URL       string `json:"url"`
			Duplicate bool   `json:"duplicate"`
		}
		_ = json.Unmarshal([]byte(res.Body), &parsed)
		*dst = resInfo{status: res.Status, id: parsed.ID, url: parsed.URL, dup: parsed.Duplicate}
	}

	go send(client.NewBrowser().ActingAs(&teamA), bytesA, &outA)
	go send(client.NewBrowser().ActingAs(&teamB), bytesB, &outB)

	ready.Wait()
	close(start)
	wg.Wait()

	if outA.status != http.StatusCreated || outB.status != http.StatusCreated || outA.dup || outB.dup {
		t.Fatalf("expected two 201 creates for distinct tenants: A=%+v B=%+v", outA, outB)
	}
	if outA.id == 0 || outB.id == 0 || outA.id == outB.id || outA.url == outB.url {
		t.Fatalf("expected distinct ids/urls for A and B: A=%+v B=%+v", outA, outB)
	}

	ctxA := client.ActingAs(&teamA).Context()
	if cnt, err := tenancy.Query[models.HockeyMatch](ctxA, nil).Count(ctxA); err != nil || cnt != 1 {
		t.Fatalf("teamA matches count = %d, err = %v, want 1", cnt, err)
	}
	ctxB := client.ActingAs(&teamB).Context()
	if cnt, err := tenancy.Query[models.HockeyMatch](ctxB, nil).Count(ctxB); err != nil || cnt != 1 {
		t.Fatalf("teamB matches count = %d, err = %v, want 1", cnt, err)
	}

	client.ActingAs(&teamA).Get(fmt.Sprintf("/partidas/%d", outB.id)).AssertNotFound()
	client.ActingAs(&teamB).Get(fmt.Sprintf("/partidas/%d", outA.id)).AssertNotFound()
}
