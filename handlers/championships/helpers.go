package championships

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/web"
	"uuid"

	"app/models"
	championshipsvc "app/services/championships"
	"app/tenancy"
)

const maxLogoUploadBytes = 4096 * 1024

// FindChampionship loads a championship owned by the authenticated tenant from {championship}.
func FindChampionship(r *web.Request) (models.Championship, error) {
	return tenancy.Find[models.Championship](r, "championship")
}

// FindTeam loads a team scoped to both the authenticated tenant and championshipID from {team}.
func FindTeam(r *web.Request, championshipID int64) (models.ChampionshipTeam, error) {
	id, ok := parseRouteID(r.PathValue("team"))
	if !ok {
		return models.ChampionshipTeam{}, &db.NotFoundError{Table: "championship_teams"}
	}
	return tenancy.Query[models.ChampionshipTeam](r, func(q *tenancy.Filter[models.ChampionshipTeam]) *tenancy.Filter[models.ChampionshipTeam] {
		return q.WhereEq("championship_id", championshipID).WhereEq("id", id)
	}).First(r)
}

// FindPlayer loads a player scoped to the tenant, championshipID, and teamID from {player}.
func FindPlayer(r *web.Request, championshipID, teamID int64) (models.ChampionshipPlayer, error) {
	id, ok := parseRouteID(r.PathValue("player"))
	if !ok {
		return models.ChampionshipPlayer{}, &db.NotFoundError{Table: "championship_players"}
	}
	return tenancy.Query[models.ChampionshipPlayer](r, func(q *tenancy.Filter[models.ChampionshipPlayer]) *tenancy.Filter[models.ChampionshipPlayer] {
		return q.WhereEq("championship_id", championshipID).
			WhereEq("championship_team_id", teamID).
			WhereEq("id", id)
	}).First(r)
}

// FindGame loads a game scoped to both the authenticated tenant and championshipID from {game}.
func FindGame(r *web.Request, championshipID int64) (models.ChampionshipGame, error) {
	id, ok := parseRouteID(r.PathValue("game"))
	if !ok {
		return models.ChampionshipGame{}, &db.NotFoundError{Table: "championship_games"}
	}
	return tenancy.Query[models.ChampionshipGame](r, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", championshipID).WhereEq("id", id)
	}).First(r)
}

// FindEventWithTrashed mirrors ChampionshipGame::resolveChildRouteBinding, resolving {event}
// by numeric id or client_uuid (including soft-deleted events) scoped to tenant, championship, and game.
func FindEventWithTrashed(r *web.Request, championshipID, gameID int64) (models.ChampionshipGameEvent, error) {
	raw := strings.TrimSpace(r.PathValue("event"))
	if raw == "" {
		return models.ChampionshipGameEvent{}, &db.NotFoundError{Table: "championship_game_events"}
	}

	if id, ok := parseRouteID(raw); ok {
		return tenancy.QueryWithTrashed[models.ChampionshipGameEvent](r, func(q *tenancy.Filter[models.ChampionshipGameEvent]) *tenancy.Filter[models.ChampionshipGameEvent] {
			return q.WhereEq("championship_id", championshipID).
				WhereEq("championship_game_id", gameID).
				WhereEq("id", id)
		}).First(r)
	}

	parsedUUID, err := uuid.Parse(raw)
	if err != nil {
		return models.ChampionshipGameEvent{}, &db.NotFoundError{Table: "championship_game_events"}
	}
	return tenancy.QueryWithTrashed[models.ChampionshipGameEvent](r, func(q *tenancy.Filter[models.ChampionshipGameEvent]) *tenancy.Filter[models.ChampionshipGameEvent] {
		return q.WhereEq("championship_id", championshipID).
			WhereEq("championship_game_id", gameID).
			WhereEq("client_uuid", parsedUUID)
	}).First(r)
}

// WantsJSON reports whether the request expects a plain JSON response (not an Inertia visit).
func WantsJSON(r *web.Request) bool {
	return r.Header.Get("X-Inertia") == "" && r.WantsJSON()
}

// ReadLogoUpload reads an optional validated *web.Upload into a LogoUpload payload.
func ReadLogoUpload(upload *web.Upload) (*championshipsvc.LogoUpload, error) {
	if upload == nil {
		return nil, nil
	}
	f, err := upload.Open()
	if err != nil {
		return nil, err
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, maxLogoUploadBytes+1))
	if err != nil {
		return nil, err
	}
	return &championshipsvc.LogoUpload{
		Filename:    upload.Name,
		ContentType: upload.ContentType(),
		Data:        data,
	}, nil
}

// FailOrNotFound converts not-found and cross-tenant reference errors into uniform 404s.
func FailOrNotFound(err error) *web.Response {
	if db.IsNotFound(err) || errors.Is(err, tenancy.ErrCrossTenantReference) {
		return web.Abort(http.StatusNotFound)
	}
	return web.Fail(err)
}

func parseRouteID(raw string) (int64, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, false
	}
	id, err := strconv.ParseInt(trimmed, 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}
