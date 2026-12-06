package tenancy

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/db"

	"app/models"
)

// ErrInvalidRelinkTarget is returned when a player_relinks entry targets an unsupported table or column.
var ErrInvalidRelinkTarget = errors.New("tenancy: invalid player_relinks target table or column")

// ForEachTenant iterates over every tenant user ID in ascending order, invoking fn with a
// tenant-scoped context whose User carries only ID. It stops at the first error returned by fn.
func ForEachTenant(ctx context.Context, fn func(ctx context.Context) error) error {
	if fn == nil {
		return nil
	}

	type userIDRow struct {
		ID int64
	}
	rows, err := db.Table("users").
		Select("id").
		OrderBy("id"). // determinismo de log e erro (primeiro tenant que falha é sempre o mesmo)
		Get[userIDRow](ctx)
	if err != nil {
		return err
	}

	for _, row := range rows {
		tenantCtx := auth.WithUser(ctx, &models.User{ID: row.ID})
		if err := fn(tenantCtx); err != nil {
			return err
		}
	}
	return nil
}

func isValidRelinkTarget(tableName, columnName string) bool {
	return (tableName == "goals" && (columnName == "scorer_id" || columnName == "assist_id")) ||
		(tableName == "match_players" && columnName == "player_id")
}

func scopeRelinksToUser(q *db.Query, userID int64) *db.Query {
	return q.WhereGroup(func(sub *db.Query) *db.Query {
		return sub.
			WhereGroup(func(g *db.Query) *db.Query {
				return g.WhereEq("player_relinks.table_name", "goals").
					WhereRaw("exists (select 1 from goals where goals.id = player_relinks.row_id and goals.user_id = ?)", userID)
			}).
			OrWhereGroup(func(g *db.Query) *db.Query {
				return g.WhereEq("player_relinks.table_name", "match_players").
					WhereRaw("exists (select 1 from match_players where match_players.id = player_relinks.row_id and match_players.user_id = ?)", userID)
			})
	})
}

// InsertPlayerRelinks inserts relink audit entries for the authenticated tenant using INSERT OR IGNORE,
// verifying that every referenced player_id and target row belongs to the current user.
func InsertPlayerRelinks(ctx context.Context, entries []models.PlayerRelink) (int64, error) {
	user := currentUser(ctx)
	if user == nil {
		return 0, auth.ErrUnauthenticated
	}
	if len(entries) == 0 {
		return 0, nil
	}

	for _, entry := range entries {
		if !isValidRelinkTarget(entry.TargetTable, entry.ColumnName) {
			return 0, fmt.Errorf("%w: %s.%s", ErrInvalidRelinkTarget, entry.TargetTable, entry.ColumnName)
		}
	}

	return db.TransactionValue(ctx, func(txCtx context.Context) (int64, error) {
		verifiedPlayers := make(map[int64]bool, len(entries))
		verifiedRows := make(map[string]bool, len(entries))
		now := date.Now(txCtx).UTC()
		values := make([]db.Values, 0, len(entries))

		for _, entry := range entries {
			if !verifiedPlayers[entry.PlayerID] {
				if err := verifyTenantRef(txCtx, user.ID, "player_id", "players", entry.PlayerID); err != nil {
					return 0, err
				}
				verifiedPlayers[entry.PlayerID] = true
			}
			rowKey := fmt.Sprintf("%s:%d", entry.TargetTable, entry.RowID)
			if !verifiedRows[rowKey] {
				if err := verifyTenantRef(txCtx, user.ID, "row_id", entry.TargetTable, entry.RowID); err != nil {
					return 0, err
				}
				verifiedRows[rowKey] = true
			}

			createdAt := now
			if entry.CreatedAt != nil && !entry.CreatedAt.IsZero() {
				createdAt = entry.CreatedAt.UTC()
			}
			values = append(values, db.Values{
				"table_name":  entry.TargetTable,
				"row_id":      entry.RowID,
				"column_name": entry.ColumnName,
				"player_id":   entry.PlayerID,
				"created_at":  createdAt,
			})
		}

		return db.Table("player_relinks").InsertOrIgnore(txCtx, values...)
	})
}

// ReadPlayerRelinksForCurrentUser returns ordered player_relinks entries whose target row
// (in goals or match_players) belongs to the authenticated user.
func ReadPlayerRelinksForCurrentUser(ctx context.Context, afterID int64, limit int) ([]models.PlayerRelink, error) {
	user := currentUser(ctx)
	if user == nil {
		return nil, auth.ErrUnauthenticated
	}
	if limit <= 0 {
		limit = 100
	}

	q := scopeRelinksToUser(
		db.Table("player_relinks").
			WhereGt("player_relinks.id", afterID),
		user.ID,
	).
		Select(
			"player_relinks.id",
			"player_relinks.table_name",
			"player_relinks.row_id",
			"player_relinks.column_name",
			"player_relinks.player_id",
			"player_relinks.created_at",
		).
		OrderBy("player_relinks.id").
		Limit(limit)

	return q.Get[models.PlayerRelink](ctx)
}

// DeletePlayerRelinksForCurrentUser deletes player_relinks entries by ID only when their
// target row belongs to the authenticated user.
func DeletePlayerRelinksForCurrentUser(ctx context.Context, ids []int64) (int64, error) {
	user := currentUser(ctx)
	if user == nil {
		return 0, auth.ErrUnauthenticated
	}
	if len(ids) == 0 {
		return 0, nil
	}

	unique := make([]int64, 0, len(ids))
	seen := make(map[int64]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	slices.Sort(unique)

	return scopeRelinksToUser(
		db.Table("player_relinks").
			WhereIn("player_relinks.id", unique),
		user.ID,
	).Delete(ctx)
}

// InsertMatchPlayersOrIgnore inserts match_players rows for the authenticated tenant
// using INSERT OR IGNORE, forcing user_id and validating match_id and player_id ownership.
func InsertMatchPlayersOrIgnore(ctx context.Context, rows []models.MatchPlayer) (int64, error) {
	user := currentUser(ctx)
	if user == nil {
		return 0, auth.ErrUnauthenticated
	}
	if len(rows) == 0 {
		return 0, nil
	}

	return db.TransactionValue(ctx, func(txCtx context.Context) (int64, error) {
		verifiedMatches := make(map[int64]bool, len(rows))
		verifiedPlayers := make(map[int64]bool, len(rows))
		now := date.Now(txCtx).UTC()
		values := make([]db.Values, 0, len(rows))

		for _, row := range rows {
			if !verifiedMatches[row.MatchID] {
				if err := verifyTenantRef(txCtx, user.ID, "match_id", "matches", row.MatchID); err != nil {
					return 0, err
				}
				verifiedMatches[row.MatchID] = true
			}
			var playerID any
			if row.PlayerID != nil {
				if !verifiedPlayers[*row.PlayerID] {
					if err := verifyTenantRef(txCtx, user.ID, "player_id", "players", *row.PlayerID); err != nil {
						return 0, err
					}
					verifiedPlayers[*row.PlayerID] = true
				}
				playerID = *row.PlayerID
			}

			createdAt := now
			if !row.CreatedAt.IsZero() {
				createdAt = row.CreatedAt.UTC()
			}
			updatedAt := createdAt
			if !row.UpdatedAt.IsZero() {
				updatedAt = row.UpdatedAt.UTC()
			}

			values = append(values, db.Values{
				"match_id":    row.MatchID,
				"user_id":     user.ID,
				"player_id":   playerID,
				"player_name": row.PlayerName,
				"team":        row.Team,
				"present":     row.Present,
				"created_at":  createdAt,
				"updated_at":  updatedAt,
			})
		}

		return db.Table("match_players").InsertOrIgnore(txCtx, values...)
	})
}
