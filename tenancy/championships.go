package tenancy

import (
	"context"

	"go.laravel.com/auth"
	"go.laravel.com/model"

	"app/models"
)

func lockChampionshipQuery(userID, championshipID int64) *model.Builder[models.Championship] {
	return model.Query[models.Championship]().
		WhereEq("id", championshipID).
		WhereEq("user_id", userID).
		LockForUpdate()
}

func lockChampionshipTeamQuery(userID, championshipID, teamID int64) *model.Builder[models.ChampionshipTeam] {
	return model.Query[models.ChampionshipTeam]().
		WhereEq("championship_id", championshipID).
		WhereEq("id", teamID).
		WhereEq("user_id", userID).
		LockForUpdate()
}

func lockChampionshipTeamsQuery(userID, championshipID int64) *model.Builder[models.ChampionshipTeam] {
	return model.Query[models.ChampionshipTeam]().
		WhereEq("championship_id", championshipID).
		WhereEq("user_id", userID).
		OrderBy("id").
		LockForUpdate()
}

func lockChampionshipPlayerQuery(userID, championshipID, playerID int64) *model.Builder[models.ChampionshipPlayer] {
	return model.Query[models.ChampionshipPlayer]().
		WhereEq("championship_id", championshipID).
		WhereEq("id", playerID).
		WhereEq("user_id", userID).
		LockForUpdate()
}

func lockChampionshipGameQuery(userID, championshipID, gameID int64) *model.Builder[models.ChampionshipGame] {
	return model.Query[models.ChampionshipGame]().
		WhereEq("championship_id", championshipID).
		WhereEq("id", gameID).
		WhereEq("user_id", userID).
		LockForUpdate()
}

func lockChampionshipGamesQuery(
	userID, championshipID int64,
	build func(*Filter[models.ChampionshipGame]) *Filter[models.ChampionshipGame],
) *model.Builder[models.ChampionshipGame] {
	q := model.Query[models.ChampionshipGame]()
	if build != nil {
		q = q.WhereGroup(func(sub *model.Builder[models.ChampionshipGame]) *model.Builder[models.ChampionshipGame] {
			if built := build(&Filter[models.ChampionshipGame]{b: sub}); built != nil && built.b != nil {
				return built.b
			}
			return sub
		})
	}

	return q.
		WhereEq("championship_id", championshipID).
		WhereEq("user_id", userID).
		OrderBy("id").
		LockForUpdate()
}

func lockChampionshipGameEventWithTrashedQuery(userID, championshipID, gameID, eventID int64) *model.Builder[models.ChampionshipGameEvent] {
	return model.Query[models.ChampionshipGameEvent]().
		WhereEq("championship_id", championshipID).
		WhereEq("championship_game_id", gameID).
		WhereEq("id", eventID).
		WhereEq("user_id", userID).
		LockForUpdate()
}

// LockChampionship locks and loads a championship owned by the authenticated user.
// On PostgreSQL this emits SELECT ... FOR UPDATE; on SQLite write transactions serialize via BEGIN IMMEDIATE.
func LockChampionship(ctx context.Context, championshipID int64) (models.Championship, error) {
	user := currentUser(ctx)
	if user == nil {
		return models.Championship{}, auth.ErrUnauthenticated
	}

	return lockChampionshipQuery(user.ID, championshipID).First(ctx)
}

// LockChampionshipTeam locks and loads a championship team owned by the authenticated user.
func LockChampionshipTeam(ctx context.Context, championshipID, teamID int64) (models.ChampionshipTeam, error) {
	user := currentUser(ctx)
	if user == nil {
		return models.ChampionshipTeam{}, auth.ErrUnauthenticated
	}

	return lockChampionshipTeamQuery(user.ID, championshipID, teamID).First(ctx)
}

// LockChampionshipTeams locks and loads all teams in a championship owned by the authenticated user, ordered by id.
func LockChampionshipTeams(ctx context.Context, championshipID int64) ([]models.ChampionshipTeam, error) {
	user := currentUser(ctx)
	if user == nil {
		return nil, auth.ErrUnauthenticated
	}

	return lockChampionshipTeamsQuery(user.ID, championshipID).Get(ctx)
}

// LockChampionshipPlayer locks and loads a championship player owned by the authenticated user.
func LockChampionshipPlayer(ctx context.Context, championshipID, playerID int64) (models.ChampionshipPlayer, error) {
	user := currentUser(ctx)
	if user == nil {
		return models.ChampionshipPlayer{}, auth.ErrUnauthenticated
	}

	return lockChampionshipPlayerQuery(user.ID, championshipID, playerID).First(ctx)
}

// LockChampionshipGame locks and loads a championship game owned by the authenticated user.
func LockChampionshipGame(ctx context.Context, championshipID, gameID int64) (models.ChampionshipGame, error) {
	user := currentUser(ctx)
	if user == nil {
		return models.ChampionshipGame{}, auth.ErrUnauthenticated
	}

	return lockChampionshipGameQuery(user.ID, championshipID, gameID).First(ctx)
}

// LockChampionshipGames locks and loads championship games matching build within the authenticated user's championship.
func LockChampionshipGames(
	ctx context.Context,
	championshipID int64,
	build func(*Filter[models.ChampionshipGame]) *Filter[models.ChampionshipGame],
) ([]models.ChampionshipGame, error) {
	user := currentUser(ctx)
	if user == nil {
		return nil, auth.ErrUnauthenticated
	}

	return lockChampionshipGamesQuery(user.ID, championshipID, build).Get(ctx)
}

// LockChampionshipGameEventWithTrashed locks and loads a championship game event (including soft-deleted rows)
// owned by the authenticated user.
func LockChampionshipGameEventWithTrashed(ctx context.Context, championshipID, gameID, eventID int64) (models.ChampionshipGameEvent, error) {
	user := currentUser(ctx)
	if user == nil {
		return models.ChampionshipGameEvent{}, auth.ErrUnauthenticated
	}

	return lockChampionshipGameEventWithTrashedQuery(user.ID, championshipID, gameID, eventID).First(ctx)
}
