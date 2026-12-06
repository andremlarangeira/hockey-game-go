package maintenance

import (
	"context"
	"fmt"
	"strings"

	"go.laravel.com/auth"
	"go.laravel.com/model"
	"go.laravel.com/schema"

	"app/models"
	"app/tenancy"
)

const backfillRemovedPlayerLabel = "Jogador removido"

// BackfillMatchPlayers populates missing match_players rows from matches.roster across all
// tenant accounts, matching PHP's MatchPlayersBackfill::run. Enumerating user IDs is the sole
// cross-tenant read; each tenant is processed with an isolated tenant context.
func BackfillMatchPlayers(ctx context.Context, chunkSize int) (int, error) {
	if chunkSize <= 0 {
		chunkSize = defaultChunkSize
	}
	hasMatches, err := schema.HasTable(ctx, "matches")
	if err != nil || !hasMatches {
		return 0, err
	}
	hasMP, err := schema.HasTable(ctx, "match_players")
	if err != nil || !hasMP {
		return 0, err
	}

	users, err := model.Query[models.User]().Select("id").OrderBy("id").Get[models.User](ctx) // tenancy:public — manutenção multi-tenant enumera apenas IDs dos usuários
	if err != nil {
		return 0, err
	}

	total := 0
	for i := range users {
		tenantCtx := auth.WithUser(ctx, &users[i])
		n, err := BackfillMatchPlayersForCurrentUser(tenantCtx, chunkSize)
		if err != nil {
			return total, err
		}
		total += n
	}
	return total, nil
}

// BackfillMatchPlayersForCurrentUser populates missing match_players rows from matches.roster
// for the authenticated tenant, preserving active, archived, and removed players idempotently.
func BackfillMatchPlayersForCurrentUser(ctx context.Context, chunkSize int) (int, error) {
	if models.CurrentUser(ctx) == nil {
		return 0, auth.ErrUnauthenticated
	}
	if chunkSize <= 0 {
		chunkSize = defaultChunkSize
	}

	hasMatches, err := schema.HasTable(ctx, "matches")
	if err != nil || !hasMatches {
		return 0, err
	}
	hasMP, err := schema.HasTable(ctx, "match_players")
	if err != nil || !hasMP {
		return 0, err
	}

	insertedTotal := 0
	var lastID int64

	for {
		matches, err := tenancy.Query[models.HockeyMatch](ctx, func(q *tenancy.Filter[models.HockeyMatch]) *tenancy.Filter[models.HockeyMatch] {
			return q.WhereGt("id", lastID)
		}).
			Select("id", "roster", "created_at", "updated_at").
			OrderBy("id").
			Limit(chunkSize).
			Get(ctx)
		if err != nil {
			return insertedTotal, err
		}
		if len(matches) == 0 {
			break
		}
		lastID = matches[len(matches)-1].ID

		n, err := backfillMatchesChunk(ctx, matches)
		if err != nil {
			return insertedTotal, err
		}
		insertedTotal += n
	}

	return insertedTotal, nil
}

func backfillMatchesChunk(ctx context.Context, matches []models.HockeyMatch) (int, error) {
	matchIDs := make([]int64, len(matches))
	candidateIDs := make([]int64, 0)
	seenCandidates := make(map[int64]bool)

	for i, m := range matches {
		matchIDs[i] = m.ID
		for _, players := range [][]models.RosterPlayer{m.Roster.V.Home.Players, m.Roster.V.Away.Players} {
			for _, p := range players {
				if p.ID > 0 && !seenCandidates[p.ID] {
					seenCandidates[p.ID] = true
					candidateIDs = append(candidateIDs, p.ID)
				}
			}
		}
	}

	validPlayers := make(map[int64]bool, len(candidateIDs))
	if len(candidateIDs) > 0 {
		players, err := tenancy.Query[models.Player](ctx, func(q *tenancy.Filter[models.Player]) *tenancy.Filter[models.Player] {
			return q.WhereIn("id", candidateIDs)
		}).
			Select("id").
			Get(ctx)
		if err != nil {
			return 0, err
		}
		for _, p := range players {
			validPlayers[p.ID] = true
		}
	}

	existingRows, err := tenancy.Query[models.MatchPlayer](ctx, func(q *tenancy.Filter[models.MatchPlayer]) *tenancy.Filter[models.MatchPlayer] {
		return q.WhereIn("match_id", matchIDs)
	}).
		Select("match_id", "player_id", "team", "player_name").
		Get(ctx)
	if err != nil {
		return 0, err
	}

	existingKeysByMatch := make(map[int64]map[string]bool, len(matches))
	for _, ex := range existingRows {
		if existingKeysByMatch[ex.MatchID] == nil {
			existingKeysByMatch[ex.MatchID] = make(map[string]bool)
		}
		existingKeysByMatch[ex.MatchID][backfillDedupKey(ex.PlayerID, ex.Team, ex.PlayerName)] = true
	}

	var rowsToInsert []models.MatchPlayer
	for _, m := range matches {
		if existingKeysByMatch[m.ID] == nil {
			existingKeysByMatch[m.ID] = make(map[string]bool)
		}
		sides := []struct {
			side    string
			players []models.RosterPlayer
		}{
			{side: string(models.TeamSideHome), players: m.Roster.V.Home.Players},
			{side: string(models.TeamSideAway), players: m.Roster.V.Away.Players},
		}

		for _, s := range sides {
			for _, p := range s.players {
				var playerID *int64
				if p.ID > 0 && validPlayers[p.ID] {
					idCopy := p.ID
					playerID = &idCopy
				}

				playerName := strings.TrimSpace(p.Name)
				if playerName == "" {
					playerName = backfillRemovedPlayerLabel
				}

				key := backfillDedupKey(playerID, s.side, playerName)
				if existingKeysByMatch[m.ID][key] {
					continue
				}
				existingKeysByMatch[m.ID][key] = true

				mp := models.NewMatchPlayer(m.ID, playerName, s.side)
				mp.PlayerID = playerID
				if p.Present != nil {
					mp.Present = *p.Present
				}
				mp.CreatedAt = m.CreatedAt
				mp.UpdatedAt = m.UpdatedAt
				if mp.UpdatedAt.IsZero() {
					mp.UpdatedAt = mp.CreatedAt
				}
				rowsToInsert = append(rowsToInsert, mp)
			}
		}
	}

	if len(rowsToInsert) == 0 {
		return 0, nil
	}

	inserted, err := tenancy.InsertMatchPlayersOrIgnore(ctx, rowsToInsert)
	return int(inserted), err
}

func backfillDedupKey(playerID *int64, side, playerName string) string {
	if playerID != nil {
		return fmt.Sprintf("id:%d", *playerID)
	}
	return fmt.Sprintf("null:%s:%s", side, strings.ToLower(strings.TrimSpace(playerName)))
}
