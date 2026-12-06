package feature_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/database/seeders"
	"app/models"
	"app/tests"
)

func TestDemoSeederIsIdempotentAndDoesNotRunByDefault(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"PUBLIC_DISK_ROOT":   "",
		"DEMO_SEED_ALLOW":    "",
		"DEMO_SEED_PASSWORD": "test-demo-pass-custom",
	}))

	// Fresh test database must not auto-seed demo data.
	userCount, err := model.Query[models.User]().Count(client.Context())
	if err != nil {
		t.Fatalf("count users before seed: %v", err)
	}
	playerCount, err := model.Query[models.Player]().Count(client.Context())
	if err != nil {
		t.Fatalf("count players before seed: %v", err)
	}
	if userCount != 0 || playerCount != 0 {
		t.Fatalf("expected empty database before seed, got users=%d players=%d", userCount, playerCount)
	}

	client.Seed("demo")

	client.AssertDatabaseCount("users", 1)
	client.AssertDatabaseCount("players", 16)
	client.AssertDatabaseEmpty("championships")

	demoTeam, err := model.Query[models.User]().WhereEq("email", "demo@naquadra.test").First(client.Context())
	if err != nil {
		t.Fatalf("load demo team: %v", err)
	}
	if demoTeam.Name != "Hockey da Vila" || demoTeam.PrimaryColor != "#166534" || demoTeam.SecondaryColor != "#f59e0b" {
		t.Fatalf("unexpected demo team fields: %+v", demoTeam)
	}
	if !hash.Check("test-demo-pass-custom", demoTeam.Password) {
		t.Fatal("expected demo team password hash to verify DEMO_SEED_PASSWORD")
	}
	if hash.Check("hockey123", demoTeam.Password) {
		t.Fatal("demo team password must never default to hardcoded hockey123")
	}

	presentCount, err := model.Query[models.Player]().
		WhereEq("user_id", demoTeam.ID).
		WhereEq("present", true).
		Count(client.Context())
	if err != nil {
		t.Fatalf("count present players: %v", err)
	}
	absentCount, err := model.Query[models.Player]().
		WhereEq("user_id", demoTeam.ID).
		WhereEq("present", false).
		Count(client.Context())
	if err != nil {
		t.Fatalf("count absent players: %v", err)
	}
	if presentCount != 14 || absentCount != 2 {
		t.Fatalf("expected 14 present and 2 absent demo players, got present=%d absent=%d", presentCount, absentCount)
	}

	// Running demo seeder a second time must be idempotent.
	client.Seed("demo")

	client.AssertDatabaseCount("users", 1)
	client.AssertDatabaseCount("players", 16)
	client.AssertDatabaseHas("players", db.Values{"user_id": demoTeam.ID, "jersey_number": 10, "present": true})
	client.AssertDatabaseHas("players", db.Values{"user_id": demoTeam.ID, "jersey_number": 77, "present": false})
}

func TestDemoSeederBlockedInProductionWithoutAllowFlag(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"APP_ENV":            "production",
		"PUBLIC_DISK_ROOT":   "",
		"DEMO_SEED_ALLOW":    "",
		"DEMO_SEED_PASSWORD": "",
	}))

	var out bytes.Buffer
	err := seeders.RunDemo(seeders.WithDemoOutput(client.Context(), &out))
	if !errors.Is(err, seeders.ErrDemoSeederDisabledInProduction) {
		t.Fatalf("RunDemo in production without DEMO_SEED_ALLOW: err=%v, want ErrDemoSeederDisabledInProduction", err)
	}
	if out.Len() != 0 {
		t.Fatalf("expected no output in production block, got %q", out.String())
	}

	client.Command("db:seed demo --force").AssertFailed()
	client.AssertDatabaseCount("users", 0)
	client.AssertDatabaseCount("players", 0)
}

func TestDemoSeederAllowedInProductionWithFlagAndDoesNotPrintPassword(t *testing.T) {
	const prodPass = "prod-explicit-secret-9988"
	client := tests.New(t, laraveltest.Env(map[string]string{
		"APP_ENV":            "production",
		"PUBLIC_DISK_ROOT":   "",
		"DEMO_SEED_ALLOW":    "true",
		"DEMO_SEED_PASSWORD": prodPass,
	}))

	var out bytes.Buffer
	if err := seeders.RunDemo(seeders.WithDemoOutput(client.Context(), &out)); err != nil {
		t.Fatalf("RunDemo in production with DEMO_SEED_ALLOW=true: %v", err)
	}
	if strings.Contains(out.String(), prodPass) || out.Len() != 0 {
		t.Fatalf("demo seeder must not print password outside APP_ENV=local, got %q", out.String())
	}

	client.AssertDatabaseCount("users", 1)
	client.AssertDatabaseCount("players", 16)

	demoTeam, err := model.Query[models.User]().WhereEq("email", "demo@naquadra.test").First(client.Context())
	if err != nil {
		t.Fatalf("load demo team: %v", err)
	}
	if !hash.Check(prodPass, demoTeam.Password) {
		t.Fatal("expected DEMO_SEED_PASSWORD hash to match in production when allowed")
	}
}

func TestDemoSeederRandomPasswordVariesAndPrintsOnlyInLocal(t *testing.T) {
	// Outside local (testing), random password varies across runs and is never printed.
	var hash1, hash2 string
	t.Run("testing_run_1", func(t *testing.T) {
		c1 := tests.New(t, laraveltest.Env(map[string]string{
			"PUBLIC_DISK_ROOT":   "",
			"DEMO_SEED_ALLOW":    "",
			"DEMO_SEED_PASSWORD": "",
		}))
		var out1 bytes.Buffer
		if err := seeders.RunDemo(seeders.WithDemoOutput(c1.Context(), &out1)); err != nil {
			t.Fatalf("run 1 in testing: %v", err)
		}
		if out1.Len() != 0 {
			t.Fatalf("expected empty output in testing env, got %q", out1.String())
		}
		u1, err := model.Query[models.User]().WhereEq("email", "demo@naquadra.test").First(c1.Context())
		if err != nil {
			t.Fatalf("load user 1: %v", err)
		}
		if hash.Check("hockey123", u1.Password) {
			t.Fatal("run 1 must not use hardcoded hockey123")
		}
		hash1 = u1.Password
	})

	t.Run("testing_run_2", func(t *testing.T) {
		c2 := tests.New(t, laraveltest.Env(map[string]string{
			"PUBLIC_DISK_ROOT":   "",
			"DEMO_SEED_ALLOW":    "",
			"DEMO_SEED_PASSWORD": "",
		}))
		var out2 bytes.Buffer
		if err := seeders.RunDemo(seeders.WithDemoOutput(c2.Context(), &out2)); err != nil {
			t.Fatalf("run 2 in testing: %v", err)
		}
		if out2.Len() != 0 {
			t.Fatalf("expected empty output in testing env run 2, got %q", out2.String())
		}
		u2, err := model.Query[models.User]().WhereEq("email", "demo@naquadra.test").First(c2.Context())
		if err != nil {
			t.Fatalf("load user 2: %v", err)
		}
		hash2 = u2.Password
	})

	if hash1 == hash2 {
		t.Fatal("expected distinct random password hashes across independent runs")
	}

	// In APP_ENV=local, generated random passwords are printed once and verify against the stored hash.
	extractPassword := func(t *testing.T, output string) string {
		t.Helper()
		const marker = "password="
		idx := strings.Index(output, marker)
		if idx < 0 {
			t.Fatalf("expected %q in local output, got %q", marker, output)
		}
		return strings.TrimSpace(output[idx+len(marker):])
	}

	var pw1, pw2 string
	var localHash1 string
	t.Run("local_run_1", func(t *testing.T) {
		local1 := tests.New(t, laraveltest.Env(map[string]string{
			"APP_ENV":            "local",
			"PUBLIC_DISK_ROOT":   "",
			"DEMO_SEED_ALLOW":    "",
			"DEMO_SEED_PASSWORD": "",
		}))
		var localOut1 bytes.Buffer
		if err := seeders.RunDemo(seeders.WithDemoOutput(local1.Context(), &localOut1)); err != nil {
			t.Fatalf("local run 1: %v", err)
		}
		pw1 = extractPassword(t, localOut1.String())
		lu1, err := model.Query[models.User]().WhereEq("email", "demo@naquadra.test").First(local1.Context())
		if err != nil {
			t.Fatalf("load local user 1: %v", err)
		}
		if !hash.Check(pw1, lu1.Password) {
			t.Fatal("local printed password 1 does not match stored hash")
		}
		localHash1 = lu1.Password

		// Second idempotent run in local does not recreate the user or reprint a password.
		var localOut1Repeat bytes.Buffer
		if err := seeders.RunDemo(seeders.WithDemoOutput(local1.Context(), &localOut1Repeat)); err != nil {
			t.Fatalf("local repeat run: %v", err)
		}
		if localOut1Repeat.Len() != 0 {
			t.Fatalf("expected no password output on idempotent re-run, got %q", localOut1Repeat.String())
		}
	})

	t.Run("local_run_2", func(t *testing.T) {
		local2 := tests.New(t, laraveltest.Env(map[string]string{
			"APP_ENV":            "local",
			"PUBLIC_DISK_ROOT":   "",
			"DEMO_SEED_ALLOW":    "",
			"DEMO_SEED_PASSWORD": "",
		}))
		var localOut2 bytes.Buffer
		if err := seeders.RunDemo(seeders.WithDemoOutput(local2.Context(), &localOut2)); err != nil {
			t.Fatalf("local run 2: %v", err)
		}
		pw2 = extractPassword(t, localOut2.String())
		lu2, err := model.Query[models.User]().WhereEq("email", "demo@naquadra.test").First(local2.Context())
		if err != nil {
			t.Fatalf("load local user 2: %v", err)
		}
		if !hash.Check(pw2, lu2.Password) {
			t.Fatal("local printed password 2 does not match stored hash")
		}
	})

	if pw1 == pw2 {
		t.Fatal("expected distinct random passwords across local runs")
	}
	if hash.Check(pw1, localHash1) && hash.Check(pw2, localHash1) {
		t.Fatal("unexpected hash collision")
	}
}

func TestDemoSeederDoesNotPrintPasswordFromEnvInLocal(t *testing.T) {
	const envPass = "local-explicit-env-pass-4321"
	client := tests.New(t, laraveltest.Env(map[string]string{
		"APP_ENV":            "local",
		"PUBLIC_DISK_ROOT":   "",
		"DEMO_SEED_ALLOW":    "",
		"DEMO_SEED_PASSWORD": envPass,
	}))

	var out bytes.Buffer
	if err := seeders.RunDemo(seeders.WithDemoOutput(client.Context(), &out)); err != nil {
		t.Fatalf("RunDemo in local with DEMO_SEED_PASSWORD: %v", err)
	}
	if out.Len() != 0 || strings.Contains(out.String(), envPass) {
		t.Fatalf("demo seeder must not print DEMO_SEED_PASSWORD even in APP_ENV=local, got %q", out.String())
	}

	demoTeam, err := model.Query[models.User]().WhereEq("email", "demo@naquadra.test").First(client.Context())
	if err != nil {
		t.Fatalf("load demo team: %v", err)
	}
	if !hash.Check(envPass, demoTeam.Password) {
		t.Fatal("expected DEMO_SEED_PASSWORD hash to match in local")
	}
}
