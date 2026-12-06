package maintenance

import (
	"context"

	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/schema"

	"app/models"
	"app/support/playernames"
	"app/tenancy"
)

const defaultChunkSize = 100

// RelinkOrphanPlayerStats runs orphan stat relinking across all tenant accounts,
// matching PHP's OrphanStatsRelinker::run. Enumerating user IDs is the sole
// cross-tenant read; each tenant is processed with an isolated tenant context.
func RelinkOrphanPlayerStats(ctx context.Context, chunkSize int) (int, error) {
	if chunkSize <= 0 {
		chunkSize = defaultChunkSize
	}
	hasPlayers, err := schema.HasTable(ctx, "players")
	if err != nil || !hasPlayers {
		return 0, err
	}
	hasRelinks, err := schema.HasTable(ctx, "player_relinks")
	if err != nil || !hasRelinks {
		return 0, err
	}

	users, err := model.Query[models.User]().Select("id").OrderBy("id").Get[models.User](ctx) // tenancy:public — manutenção multi-tenant enumera apenas IDs dos usuários
	if err != nil {
		return 0, err
	}

	total := 0
	for i := range users {
		tenantCtx := auth.WithUser(ctx, &users[i])
		n, err := RelinkOrphanPlayerStatsForCurrentUser(tenantCtx, chunkSize)
		if err != nil {
			return total, err
		}
		total += n
	}
	return total, nil
}

// RollbackOrphanPlayerStatsRelink reverts only relinked references recorded in player_relinks
// across all tenant accounts, matching PHP's OrphanStatsRelinker::rollback.
func RollbackOrphanPlayerStatsRelink(ctx context.Context, chunkSize int) (int, error) {
	if chunkSize <= 0 {
		chunkSize = defaultChunkSize
	}
	hasRelinks, err := schema.HasTable(ctx, "player_relinks")
	if err != nil || !hasRelinks {
		return 0, err
	}

	users, err := model.Query[models.User]().Select("id").OrderBy("id").Get[models.User](ctx) // tenancy:public — manutenção multi-tenant enumera apenas IDs dos usuários
	if err != nil {
		return 0, err
	}

	total := 0
	for i := range users {
		tenantCtx := auth.WithUser(ctx, &users[i])
		n, err := RollbackOrphanPlayerStatsRelinkForCurrentUser(tenantCtx, chunkSize)
		if err != nil {
			return total, err
		}
		total += n
	}
	return total, nil
}

// RelinkOrphanPlayerStatsForCurrentUser relinks orphan goals (scorer_id/assist_id) and
// match_players (player_id) for the authenticated tenant by unique normalized player name.
func RelinkOrphanPlayerStatsForCurrentUser(ctx context.Context, chunkSize int) (int, error) {
	if models.CurrentUser(ctx) == nil {
		return 0, auth.ErrUnauthenticated
	}
	if chunkSize <= 0 {
		chunkSize = defaultChunkSize
	}

	hasPlayers, err := schema.HasTable(ctx, "players")
	if err != nil || !hasPlayers {
		return 0, err
	}

	players, err := tenancy.Query[models.Player](ctx, nil).
		Select("id", "name").
		OrderBy("id").
		Get(ctx)
	if err != nil {
		return 0, err
	}
	if len(players) == 0 {
		return 0, nil
	}

	records := make([]playernames.PlayerRecord, len(players))
	for i, p := range players {
		records[i] = playernames.PlayerRecord{ID: p.ID, Name: p.Name}
	}
	uniqueMap := playernames.UniquePlayerMap(records)
	if len(uniqueMap) == 0 {
		return 0, nil
	}

	total := 0
	if hasGoals, err := schema.HasTable(ctx, "goals"); err != nil {
		return 0, err
	} else if hasGoals {
		n, err := relinkGoalsForCurrentUser(ctx, uniqueMap, chunkSize)
		if err != nil {
			return total, err
		}
		total += n
	}

	if hasMP, err := schema.HasTable(ctx, "match_players"); err != nil {
		return total, err
	} else if hasMP {
		n, err := relinkMatchPlayersForCurrentUser(ctx, uniqueMap, chunkSize)
		if err != nil {
			return total, err
		}
		total += n
	}

	return total, nil
}

func relinkGoalsForCurrentUser(ctx context.Context, uniqueMap map[string]int64, chunkSize int) (int, error) {
	relinkedTotal := 0
	var lastID int64

	for {
		goals, err := tenancy.Query[models.Goal](ctx, func(q *tenancy.Filter[models.Goal]) *tenancy.Filter[models.Goal] {
			return q.WhereGt("id", lastID).
				WhereGroup(func(sub *tenancy.Filter[models.Goal]) *tenancy.Filter[models.Goal] {
					return sub.WhereNull("scorer_id").
						OrWhereGroup(func(a *tenancy.Filter[models.Goal]) *tenancy.Filter[models.Goal] {
							return a.WhereNull("assist_id").WhereNotNull("assist_name")
						})
				})
		}).
			Select("id", "scorer_id", "scorer_name", "assist_id", "assist_name").
			OrderBy("id").
			Limit(chunkSize).
			Get(ctx)
		if err != nil {
			return relinkedTotal, err
		}
		if len(goals) == 0 {
			break
		}
		lastID = goals[len(goals)-1].ID

		now := date.Now(ctx).UTC()
		var logs []models.PlayerRelink

		for _, g := range goals {
			if g.ScorerID == nil {
				if targetID, ok := lookupUniquePlayer(uniqueMap, g.ScorerName); ok {
					affected, err := tenancy.UpdateWhere[models.Goal](ctx, func(q *tenancy.Filter[models.Goal]) *tenancy.Filter[models.Goal] {
						return q.WhereEq("id", g.ID).WhereNull("scorer_id")
					}, db.Values{"scorer_id": targetID})
					if err != nil {
						return relinkedTotal, err
					}
					if affected > 0 {
						relinkedTotal += int(affected)
						logs = append(logs, models.PlayerRelink{
							TargetTable: "goals",
							RowID:       g.ID,
							ColumnName:  "scorer_id",
							PlayerID:    targetID,
							CreatedAt:   &now,
						})
					}
				}
			}

			if g.AssistID == nil && g.AssistName != nil {
				if targetID, ok := lookupUniquePlayer(uniqueMap, *g.AssistName); ok {
					affected, err := tenancy.UpdateWhere[models.Goal](ctx, func(q *tenancy.Filter[models.Goal]) *tenancy.Filter[models.Goal] {
						return q.WhereEq("id", g.ID).WhereNull("assist_id")
					}, db.Values{"assist_id": targetID})
					if err != nil {
						return relinkedTotal, err
					}
					if affected > 0 {
						relinkedTotal += int(affected)
						logs = append(logs, models.PlayerRelink{
							TargetTable: "goals",
							RowID:       g.ID,
							ColumnName:  "assist_id",
							PlayerID:    targetID,
							CreatedAt:   &now,
						})
					}
				}
			}
		}

		if len(logs) > 0 {
			if _, err := tenancy.InsertPlayerRelinks(ctx, logs); err != nil {
				return relinkedTotal, err
			}
		}
	}

	return relinkedTotal, nil
}

func relinkMatchPlayersForCurrentUser(ctx context.Context, uniqueMap map[string]int64, chunkSize int) (int, error) {
	relinkedTotal := 0
	var lastID int64

	for {
		mps, err := tenancy.Query[models.MatchPlayer](ctx, func(q *tenancy.Filter[models.MatchPlayer]) *tenancy.Filter[models.MatchPlayer] {
			return q.WhereGt("id", lastID).WhereNull("player_id")
		}).
			Select("id", "match_id", "player_id", "player_name").
			OrderBy("id").
			Limit(chunkSize).
			Get(ctx)
		if err != nil {
			return relinkedTotal, err
		}
		if len(mps) == 0 {
			break
		}
		lastID = mps[len(mps)-1].ID

		matchIDs := make([]int64, 0, len(mps))
		seenMatch := make(map[int64]bool, len(mps))
		for _, mp := range mps {
			if !seenMatch[mp.MatchID] {
				seenMatch[mp.MatchID] = true
				matchIDs = append(matchIDs, mp.MatchID)
			}
		}

		existingInMatch := make(map[int64]map[int64]bool, len(matchIDs))
		if len(matchIDs) > 0 {
			existingRows, err := tenancy.Query[models.MatchPlayer](ctx, func(q *tenancy.Filter[models.MatchPlayer]) *tenancy.Filter[models.MatchPlayer] {
				return q.WhereIn("match_id", matchIDs).WhereNotNull("player_id")
			}).
				Select("match_id", "player_id").
				Get(ctx)
			if err != nil {
				return relinkedTotal, err
			}
			for _, ex := range existingRows {
				if ex.PlayerID == nil {
					continue
				}
				if existingInMatch[ex.MatchID] == nil {
					existingInMatch[ex.MatchID] = make(map[int64]bool)
				}
				existingInMatch[ex.MatchID][*ex.PlayerID] = true
			}
		}

		now := date.Now(ctx).UTC()
		var logs []models.PlayerRelink

		for _, mp := range mps {
			targetID, ok := lookupUniquePlayer(uniqueMap, mp.PlayerName)
			if !ok {
				continue
			}
			if existingInMatch[mp.MatchID][targetID] {
				continue
			}

			affected, err := tenancy.UpdateWhere[models.MatchPlayer](ctx, func(q *tenancy.Filter[models.MatchPlayer]) *tenancy.Filter[models.MatchPlayer] {
				return q.WhereEq("id", mp.ID).WhereNull("player_id")
			}, db.Values{"player_id": targetID})
			if err != nil {
				return relinkedTotal, err
			}
			if affected > 0 {
				if existingInMatch[mp.MatchID] == nil {
					existingInMatch[mp.MatchID] = make(map[int64]bool)
				}
				existingInMatch[mp.MatchID][targetID] = true
				relinkedTotal += int(affected)
				logs = append(logs, models.PlayerRelink{
					TargetTable: "match_players",
					RowID:       mp.ID,
					ColumnName:  "player_id",
					PlayerID:    targetID,
					CreatedAt:   &now,
				})
			}
		}

		if len(logs) > 0 {
			if _, err := tenancy.InsertPlayerRelinks(ctx, logs); err != nil {
				return relinkedTotal, err
			}
		}
	}

	return relinkedTotal, nil
}

// RollbackOrphanPlayerStatsRelinkForCurrentUser reverts only the relinks logged for the
// authenticated tenant in player_relinks and removes those log rows.
func RollbackOrphanPlayerStatsRelinkForCurrentUser(ctx context.Context, chunkSize int) (int, error) {
	if models.CurrentUser(ctx) == nil {
		return 0, auth.ErrUnauthenticated
	}
	if chunkSize <= 0 {
		chunkSize = defaultChunkSize
	}

	hasRelinks, err := schema.HasTable(ctx, "player_relinks")
	if err != nil || !hasRelinks {
		return 0, err
	}
	hasGoals, err := schema.HasTable(ctx, "goals")
	if err != nil {
		return 0, err
	}
	hasMatchPlayers, err := schema.HasTable(ctx, "match_players")
	if err != nil {
		return 0, err
	}

	revertedTotal := 0
	var lastID int64

	for {
		logs, err := tenancy.ReadPlayerRelinksForCurrentUser(ctx, lastID, chunkSize)
		if err != nil {
			return revertedTotal, err
		}
		if len(logs) == 0 {
			break
		}
		lastID = logs[len(logs)-1].ID

		processedIDs := make([]int64, 0, len(logs))
		for _, entry := range logs {
			processedIDs = append(processedIDs, entry.ID)
			switch entry.TargetTable {
			case "goals":
				if !hasGoals || (entry.ColumnName != "scorer_id" && entry.ColumnName != "assist_id") {
					continue
				}
				affected, err := tenancy.UpdateWhere[models.Goal](ctx, func(q *tenancy.Filter[models.Goal]) *tenancy.Filter[models.Goal] {
					return q.WhereEq("id", entry.RowID).WhereEq(entry.ColumnName, entry.PlayerID)
				}, db.Values{entry.ColumnName: nil})
				if err != nil {
					return revertedTotal, err
				}
				revertedTotal += int(affected)
			case "match_players":
				if !hasMatchPlayers || entry.ColumnName != "player_id" {
					continue
				}
				affected, err := tenancy.UpdateWhere[models.MatchPlayer](ctx, func(q *tenancy.Filter[models.MatchPlayer]) *tenancy.Filter[models.MatchPlayer] {
					return q.WhereEq("id", entry.RowID).WhereEq("player_id", entry.PlayerID)
				}, db.Values{"player_id": nil})
				if err != nil {
					return revertedTotal, err
				}
				revertedTotal += int(affected)
			}
		}

		if _, err := tenancy.DeletePlayerRelinksForCurrentUser(ctx, processedIDs); err != nil {
			return revertedTotal, err
		}
	}

	return revertedTotal, nil
}

func lookupUniquePlayer(uniqueMap map[string]int64, rawName string) (int64, bool) {
	normalized := playernames.NormalizeName(rawName)
	if normalized == "" {
		return 0, false
	}
	id, ok := uniqueMap[normalized]
	return id, ok
}
