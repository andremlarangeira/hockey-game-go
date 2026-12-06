package matches

import (
	"context"
	"net/http"
	"sync"
	"uuid"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/urls"
	"go.laravel.com/web"

	"app/models"
	"app/rules"
	"app/services"
	"app/support"
	"app/tenancy"
)

var (
	hookMu             sync.RWMutex
	beforeStoreTxHook  func(ctx context.Context) error
	afterMatchCreateTx func(ctx context.Context, match models.HockeyMatch) error
)

// SetBeforeStoreTransactionHook installs a test-only callback executed between the
// initial client_uuid lookup and the write transaction in Store. Passing nil clears it.
func SetBeforeStoreTransactionHook(fn func(ctx context.Context) error) {
	hookMu.Lock()
	defer hookMu.Unlock()
	beforeStoreTxHook = fn
}

// SetAfterMatchCreateInTxHook installs a test-only callback executed inside the Store
// transaction right after inserting the HockeyMatch row and before inserting goals/match_players.
func SetAfterMatchCreateInTxHook(fn func(ctx context.Context, match models.HockeyMatch) error) {
	hookMu.Lock()
	defer hookMu.Unlock()
	afterMatchCreateTx = fn
}

type MatchListItem struct {
	ID         int64   `json:"id"`
	Title      string  `json:"title"`
	HomeName   string  `json:"home_name"`
	AwayName   string  `json:"away_name"`
	HomeColor  string  `json:"home_color"`
	AwayColor  string  `json:"away_color"`
	HomeScore  int     `json:"home_score"`
	AwayScore  int     `json:"away_score"`
	GoalsCount int     `json:"goals_count"`
	FinishedAt *string `json:"finished_at"`
}

func Create(r *web.Request) *web.Response {
	return inertia.Render("matches/Create", inertia.Props{
		"settings": map[string]any{
			"minutes":           10,
			"periods":           2,
			"rest_seconds":      120,
			"countdown_seconds": 5,
		},
		"sounds": map[string]any{
			"start":    map[string]any{"type": "builtin", "file": "/sons/apito-inicio.wav"},
			"end":      map[string]any{"type": "builtin", "file": "/sons/buzzer-fim.wav"},
			"rest_end": map[string]any{"type": "builtin", "file": "/sons/bip-fim-descanso.wav"},
		},
	})
}

func Pending(r *web.Request) *web.Response {
	return inertia.Render("matches/Pending")
}

func Index(r *web.Request) *web.Response {
	rows, err := tenancy.Query[models.HockeyMatch](r, nil).
		Select("id", "user_id", "home_score", "away_score", "roster", "finished_at", "created_at").
		OrderByDesc("finished_at").
		OrderByDesc("created_at").
		OrderByDesc("id").
		Get(r)
	if err != nil {
		return web.Fail(err)
	}

	matchIDs := make([]int64, len(rows))
	for i, m := range rows {
		matchIDs[i] = m.ID
	}
	goalCounts, err := tenancy.CountGoalsByMatchID(r, matchIDs)
	if err != nil {
		return web.Fail(err)
	}

	loc := support.LoadDisplayLocation(services.DisplayTimezoneName(r))
	items := make([]MatchListItem, len(rows))
	for i, m := range rows {
		homeName := m.Roster.V.Home.Name
		awayName := m.Roster.V.Away.Name
		items[i] = MatchListItem{
			ID:         m.ID,
			Title:      homeName + " × " + awayName,
			HomeName:   homeName,
			AwayName:   awayName,
			HomeColor:  m.Roster.V.Home.Color,
			AwayColor:  m.Roster.V.Away.Color,
			HomeScore:  m.HomeScore,
			AwayScore:  m.AwayScore,
			GoalsCount: goalCounts[m.ID],
			FinishedAt: FormatDisplayDateTime(m.FinishedAt, loc),
		}
	}

	return inertia.Render("matches/Index", inertia.Props{
		"matches": items,
	})
}

func Show(r *web.Request) *web.Response {
	match, err := tenancy.Find[models.HockeyMatch](r, "match")
	if err != nil {
		return web.Fail(err)
	}

	goals, err := tenancy.Query[models.Goal](r, func(q *tenancy.Filter[models.Goal]) *tenancy.Filter[models.Goal] {
		return q.WhereEq("match_id", match.ID)
	}).OrderBy("recorded_at").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	loc := support.LoadDisplayLocation(services.DisplayTimezoneName(r))
	publicLink := map[string]any{
		"enabled": false,
		"url":     nil,
	}
	if match.PublicEnabledAt != nil && match.PublicTokenEnc != nil && match.PublicTokenEnc.Value != "" {
		publicURL, err := urls.Route(r, "public.matches.show", "token", match.PublicTokenEnc.Value)
		if err != nil {
			return web.Fail(err)
		}
		publicLink = map[string]any{
			"enabled": true,
			"url":     publicURL,
		}
	}

	return inertia.Render("matches/Show", buildShowProps(match, goals, loc, publicLink))
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[StoreMatchInput]()
	if err != nil {
		return web.Fail(err)
	}

	data, semanticErrs, err := validateMatchSemantics(r, form)
	if err != nil {
		return web.Fail(err)
	}
	if semanticErrs != nil {
		return web.InvalidErrors(*semanticErrs)
	}

	if data.ClientUUID != nil {
		existing, err := findMatchByClientUUID(r, *data.ClientUUID)
		if err == nil {
			return duplicateResponse(r, existing)
		}
		if !db.IsNotFound(err) {
			return web.Fail(err)
		}
	}

	hookMu.RLock()
	beforeHook := beforeStoreTxHook
	afterCreateHook := afterMatchCreateTx
	hookMu.RUnlock()

	if beforeHook != nil {
		if err := beforeHook(r); err != nil {
			return web.Fail(err)
		}
	}

	ownPlayerLookup, uniquePlayersByName, err := loadPlayerLookup(r)
	if err != nil {
		return web.Fail(err)
	}

	var createdMatch models.HockeyMatch
	txErr := db.Transaction(r, func(txCtx context.Context) error {
		finishedAt := data.FinishedAt
		if finishedAt == nil {
			now := date.Now(txCtx).UTC()
			finishedAt = &now
		}

		timelineJSON := db.JSON[[]models.TimelineEvent]{V: data.Timeline}
		match := models.HockeyMatch{
			ClientUUID: data.ClientUUID,
			HomeScore:  form.HomeScore,
			AwayScore:  form.AwayScore,
			Settings:   db.JSON[models.MatchSettings]{V: data.Settings},
			Roster:     db.JSON[models.MatchRoster]{V: data.Roster},
			Timeline:   &timelineJSON,
			StartedAt:  data.StartedAt,
			FinishedAt: finishedAt,
		}
		if err := tenancy.Create(txCtx, &match); err != nil {
			return err
		}

		if afterCreateHook != nil {
			if err := afterCreateHook(txCtx, match); err != nil {
				return err
			}
		}

		goalModels, err := buildGoalModels(match.ID, form.Goals, data.Roster, ownPlayerLookup, uniquePlayersByName)
		if err != nil {
			return err
		}
		for i := range goalModels {
			if err := tenancy.Create(txCtx, &goalModels[i]); err != nil {
				return err
			}
		}

		matchPlayers := buildMatchPlayerModels(match.ID, data.Roster, ownPlayerLookup, uniquePlayersByName)
		for i := range matchPlayers {
			if err := tenancy.Create(txCtx, &matchPlayers[i]); err != nil {
				return err
			}
		}

		createdMatch = match
		return nil
	})
	if txErr != nil {
		if data.ClientUUID != nil && db.FailureOf(txErr) == db.UniqueViolation {
			existing, lookupErr := findMatchByClientUUID(r, *data.ClientUUID)
			if lookupErr == nil {
				return duplicateResponse(r, existing)
			}
			if !db.IsNotFound(lookupErr) {
				return web.Fail(lookupErr)
			}
		}
		return web.Fail(txErr)
	}

	showURL, err := urls.Route(r, "matches.show", "match", createdMatch.ID)
	if err != nil {
		return web.Fail(err)
	}

	if r.ExpectsJSON() {
		return web.Created(map[string]any{
			"id":  createdMatch.ID,
			"url": showURL,
		})
	}

	return inertia.Location(showURL)
}

func Destroy(r *web.Request) *web.Response {
	match, err := tenancy.Find[models.HockeyMatch](r, "match")
	if err != nil {
		return web.Fail(err)
	}

	if err := db.Transaction(r, func(txCtx context.Context) error {
		if _, err := tenancy.DeleteWhere[models.Goal](txCtx, func(q *tenancy.Filter[models.Goal]) *tenancy.Filter[models.Goal] {
			return q.WhereEq("match_id", match.ID)
		}); err != nil {
			return err
		}
		if _, err := tenancy.DeleteWhere[models.MatchPlayer](txCtx, func(q *tenancy.Filter[models.MatchPlayer]) *tenancy.Filter[models.MatchPlayer] {
			return q.WhereEq("match_id", match.ID)
		}); err != nil {
			return err
		}
		_, err := tenancy.Delete[models.HockeyMatch](txCtx, match.ID)
		return err
	}); err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("matches.index").With("success", rules.MatchDeletedMessage)
}

func findMatchByClientUUID(ctx context.Context, clientUUID uuid.UUID) (models.HockeyMatch, error) {
	return tenancy.Query[models.HockeyMatch](ctx, func(q *tenancy.Filter[models.HockeyMatch]) *tenancy.Filter[models.HockeyMatch] {
		return q.WhereEq("client_uuid", clientUUID)
	}).First(ctx)
}

func duplicateResponse(r *web.Request, existing models.HockeyMatch) *web.Response {
	showURL, err := urls.Route(r, "matches.show", "match", existing.ID)
	if err != nil {
		return web.Fail(err)
	}

	if r.ExpectsJSON() {
		res := web.JSON(map[string]any{
			"id":        existing.ID,
			"url":       showURL,
			"duplicate": true,
		})
		res.Status = http.StatusOK
		return res
	}

	return inertia.Location(showURL)
}
