package championships

import (
	"context"
	"slices"
	"strings"

	"go.laravel.com/db"

	domain "app/championships"
	"app/models"
	"app/tenancy"
)

// DrawGroups assigns teams to groups (randomly with seed pots or explicitly) and generates
// round-robin group games with deterministic slot keys.
func (e *Engine) DrawGroups(ctx context.Context, championshipID int64, in DrawGroupsInput) (models.Championship, error) {
	return db.TransactionValue(ctx, func(txCtx context.Context) (models.Championship, error) {
		locked, err := tenancy.LockChampionship(txCtx, championshipID)
		if err != nil {
			return models.Championship{}, err
		}

		status, err := domain.ParseChampionshipStatus(string(locked.Status))
		if err != nil {
			return models.Championship{}, err
		}

		if in.ExplicitGroups != nil {
			var explicitIDs []int64
			for _, ids := range in.ExplicitGroups {
				explicitIDs = append(explicitIDs, ids...)
			}
			hasForeign, err := tenancy.HasForeignIDs[models.ChampionshipTeam](txCtx, explicitIDs)
			if err != nil {
				return models.Championship{}, err
			}
			if hasForeign {
				return models.Championship{}, tenancy.ErrCrossTenantReference
			}
		}

		teams, err := tenancy.LockChampionshipTeams(txCtx, locked.ID)
		if err != nil {
			return models.Championship{}, err
		}
		existingGames, err := tenancy.LockChampionshipGames(txCtx, locked.ID, nil)
		if err != nil {
			return models.Championship{}, err
		}

		hasRecordedEvents, err := tenancy.QueryWithTrashed[models.ChampionshipGameEvent](txCtx, func(q *tenancy.Filter[models.ChampionshipGameEvent]) *tenancy.Filter[models.ChampionshipGameEvent] {
			return q.WhereEq("championship_id", locked.ID)
		}).Exists(txCtx)
		if err != nil {
			return models.Championship{}, err
		}

		domainTeams := toDomainTeams(txCtx, teams)
		domainGames, err := toDomainGames(existingGames)
		if err != nil {
			return models.Championship{}, err
		}

		plan, err := (domain.GroupDrawPlanner{}).PlanGroupDraw(
			locked.Rules.V,
			domainTeams,
			domain.DrawState{
				Status:            status,
				BracketGenerated:  locked.BracketGeneratedAt != nil,
				ExistingGames:     domainGames,
				HasRecordedEvents: hasRecordedEvents,
			},
			domain.DrawOptions{
				Redraw:         in.Redraw,
				Reason:         in.Reason,
				ExplicitGroups: in.ExplicitGroups,
			},
			e.rnd,
		)
		if err != nil {
			return models.Championship{}, err
		}

		if plan.NoOp {
			return locked, nil
		}

		beforeGroups := (domain.GroupDrawPlanner{}).CurrentGroupMap(domainTeams)

		if plan.ShouldResetOld {
			if _, err := tenancy.DeleteWhere[models.ChampionshipGame](txCtx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
				return q.WhereEq("championship_id", locked.ID).WhereEq("phase", domain.GamePhaseGroup)
			}); err != nil {
				return models.Championship{}, err
			}

			if _, err := tenancy.UpdateWhere[models.ChampionshipTeam](txCtx, func(q *tenancy.Filter[models.ChampionshipTeam]) *tenancy.Filter[models.ChampionshipTeam] {
				return q.WhereEq("championship_id", locked.ID)
			}, db.Values{
				"group_code":       nil,
				"group_draw_order": nil,
			}); err != nil {
				return models.Championship{}, err
			}
		}

		afterGroups := make(map[string][]int64, len(plan.GroupOrder))
		for _, code := range plan.GroupOrder {
			afterGroups[code] = []int64{}
		}
		for _, assign := range plan.Assignments {
			if _, err := tenancy.Update[models.ChampionshipTeam](txCtx, assign.TeamID, db.Values{
				"group_code":       assign.GroupCode,
				"group_draw_order": assign.GroupDrawOrder,
			}); err != nil {
				return models.Championship{}, err
			}
			afterGroups[assign.GroupCode] = append(afterGroups[assign.GroupCode], assign.TeamID)
		}

		createdGamesCount := 0
		for _, code := range plan.GroupOrder {
			codeCopy := code
			for _, fix := range plan.FixturesByGroup[code] {
				homeID := fix.HomeTeamID
				awayID := fix.AwayTeamID
				game := models.ChampionshipGame{
					ChampionshipID: locked.ID,
					Phase:          domain.GamePhaseGroup,
					GroupCode:      &codeCopy,
					RoundNumber:    fix.RoundNumber,
					LegNumber:      fix.LegNumber,
					SlotKey:        fix.SlotKey,
					HomeSource:     fix.HomeSource,
					AwaySource:     fix.AwaySource,
					HomeTeamID:     &homeID,
					AwayTeamID:     &awayID,
					Venue:          locked.Venue,
					Status:         domain.GameStatusScheduled,
					IsBye:          false,
				}
				if err := tenancy.Create(txCtx, &game); err != nil {
					return models.Championship{}, err
				}
				createdGamesCount++
			}
		}

		now := nowUTC(txCtx)
		champUpdates := db.Values{
			"status":   domain.ChampionshipStatusGroupStage,
			"drawn_at": now,
		}
		if plan.ShouldResetOld {
			emptyRes := db.NewJSON(domain.ManualTieResolutions{})
			champUpdates["manual_tie_resolutions"] = &emptyRes
		}
		if _, err := tenancy.Update[models.Championship](txCtx, locked.ID, champUpdates); err != nil {
			return models.Championship{}, err
		}

		action := "groups_drawn"
		var beforeSnap models.AuditSnapshot
		if plan.ShouldResetOld {
			action = "groups_redrawn"
			beforeSnap = models.AuditSnapshot{"groups": beforeGroups}
		}
		afterSnap := models.AuditSnapshot{
			"status":        string(domain.ChampionshipStatusGroupStage),
			"groups":        afterGroups,
			"games_created": createdGamesCount,
		}
		if err := writeAuditLog(txCtx, locked.ID, nil, action, trimOptionalString(&in.Reason), beforeSnap, afterSnap, now); err != nil {
			return models.Championship{}, err
		}

		return tenancy.FindByID[models.Championship](txCtx, locked.ID)
	})
}

// ResolveTie records an audited manual tie-break resolution for a group.
func (e *Engine) ResolveTie(ctx context.Context, championshipID int64, in ResolveTieInput) (models.Championship, error) {
	return db.TransactionValue(ctx, func(txCtx context.Context) (models.Championship, error) {
		locked, err := tenancy.LockChampionship(txCtx, championshipID)
		if err != nil {
			return models.Championship{}, err
		}
		if _, err := domain.ParseChampionshipStatus(string(locked.Status)); err != nil {
			return models.Championship{}, err
		}

		hasForeign, err := tenancy.HasForeignIDs[models.ChampionshipTeam](txCtx, in.OrderedTeamIDs)
		if err != nil {
			return models.Championship{}, err
		}
		if hasForeign {
			return models.Championship{}, tenancy.ErrCrossTenantReference
		}

		teams, err := tenancy.Query[models.ChampionshipTeam](txCtx, func(q *tenancy.Filter[models.ChampionshipTeam]) *tenancy.Filter[models.ChampionshipTeam] {
			return q.WhereEq("championship_id", locked.ID)
		}).OrderBy("id").Get(txCtx)
		if err != nil {
			return models.Championship{}, err
		}

		existing := domain.ManualTieResolutions{}
		if locked.ManualTieResolutions != nil && locked.ManualTieResolutions.V != nil {
			existing = locked.ManualTieResolutions.V
		}

		updated, err := domain.ValidateAndMergeTieResolution(
			in.Group,
			in.OrderedTeamIDs,
			in.Reason,
			toDomainTeams(txCtx, teams),
			existing,
		)
		if err != nil {
			return models.Championship{}, err
		}

		updatedJSON := db.NewJSON(updated)
		if _, err := tenancy.Update[models.Championship](txCtx, locked.ID, db.Values{
			"manual_tie_resolutions": &updatedJSON,
		}); err != nil {
			return models.Championship{}, err
		}

		resolvedGroup := strings.TrimSpace(in.Group)
		trimmedReason := strings.TrimSpace(in.Reason)
		beforeSnap := models.AuditSnapshot{
			"group_code":             resolvedGroup,
			"manual_tie_resolutions": formatTieSnapshot(existing[resolvedGroup]),
		}
		afterSnap := models.AuditSnapshot{
			"group_code":             resolvedGroup,
			"manual_tie_resolutions": formatTieSnapshot(updated[resolvedGroup]),
		}
		if err := writeAuditLog(txCtx, locked.ID, nil, "tie_break_resolved", &trimmedReason, beforeSnap, afterSnap, nowUTC(txCtx)); err != nil {
			return models.Championship{}, err
		}

		return tenancy.FindByID[models.Championship](txCtx, locked.ID)
	})
}

func formatTieSnapshot(buckets [][]int64) any {
	switch len(buckets) {
	case 0:
		return nil
	case 1:
		return slices.Clone(buckets[0])
	default:
		out := make([][]int64, len(buckets))
		for i, b := range buckets {
			out[i] = slices.Clone(b)
		}
		return out
	}
}

// GenerateBracket validates group-stage completion, upserts knockout slots by slot_key,
// removes obsolete slots, and advances first-round byes.
func (e *Engine) GenerateBracket(ctx context.Context, championshipID int64) (models.Championship, error) {
	return db.TransactionValue(ctx, func(txCtx context.Context) (models.Championship, error) {
		locked, err := tenancy.LockChampionship(txCtx, championshipID)
		if err != nil {
			return models.Championship{}, err
		}

		status, err := domain.ParseChampionshipStatus(string(locked.Status))
		if err != nil {
			return models.Championship{}, err
		}
		if status == domain.ChampionshipStatusDraft {
			return models.Championship{}, domain.NewError(domain.KindBracket, "Realize o sorteio dos grupos e conclua a fase de grupos antes de gerar o mata-mata.")
		}

		existingKnockout, err := tenancy.LockChampionshipGames(txCtx, locked.ID, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
			return q.WhereNe("phase", domain.GamePhaseGroup)
		})
		if err != nil {
			return models.Championship{}, err
		}

		knockoutIDs := make([]int64, len(existingKnockout))
		existingBySlotKey := make(map[string]models.ChampionshipGame, len(existingKnockout))
		for i, kg := range existingKnockout {
			knockoutIDs[i] = kg.ID
			existingBySlotKey[kg.SlotKey] = kg
		}

		hasKnockoutEvents := false
		if len(knockoutIDs) > 0 {
			hasKnockoutEvents, err = tenancy.QueryWithTrashed[models.ChampionshipGameEvent](txCtx, func(q *tenancy.Filter[models.ChampionshipGameEvent]) *tenancy.Filter[models.ChampionshipGameEvent] {
				return q.WhereIn("championship_game_id", knockoutIDs)
			}).Exists(txCtx)
			if err != nil {
				return models.Championship{}, err
			}
		}

		domainKnockout, err := toDomainGames(existingKnockout)
		if err != nil {
			return models.Championship{}, err
		}

		standings, _, err := e.standingsForChampionship(txCtx, locked)
		if err != nil {
			return models.Championship{}, err
		}

		if err := domain.ValidateBracketPreconditions(status, locked.Rules.V, standings, domainKnockout, hasKnockoutEvents); err != nil {
			return models.Championship{}, err
		}

		slots, err := (domain.BracketPlanner{}).BuildKnockoutSlots(locked.Rules.V, standings)
		if err != nil {
			return models.Championship{}, err
		}

		resolvedSlots, err := domain.ResolveByes(slots)
		if err != nil {
			return models.Championship{}, err
		}

		expectedSlotKeys := make([]string, len(resolvedSlots))
		for i, s := range resolvedSlots {
			expectedSlotKeys[i] = s.SlotKey
		}

		if _, err := tenancy.DeleteWhere[models.ChampionshipGame](txCtx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
			return q.WhereEq("championship_id", locked.ID).
				WhereNe("phase", domain.GamePhaseGroup).
				WhereNotIn("slot_key", expectedSlotKeys)
		}); err != nil {
			return models.Championship{}, err
		}

		now := nowUTC(txCtx)
		auditSlots := make([]map[string]any, 0, len(resolvedSlots))

		for idx, spec := range resolvedSlots {
			rawSpec := slots[idx]
			existingSlot, exists := existingBySlotKey[spec.SlotKey]

			venue := locked.Venue
			var scheduledAt any = nil
			if exists {
				venue = existingSlot.Venue
				if existingSlot.ScheduledAt != nil {
					scheduledAt = *existingSlot.ScheduledAt
				}
			}

			slotStatus := domain.GameStatusScheduled
			var winnerID *int64
			var startedAt any = nil
			var finishedAt any = nil
			if spec.IsBye {
				slotStatus = domain.GameStatusFinished
				winnerID = spec.HomeTeamID
				startedAt = now
				finishedAt = now
			}

			bp := spec.BracketPosition
			if exists {
				if _, err := tenancy.Update[models.ChampionshipGame](txCtx, existingSlot.ID, db.Values{
					"phase":               spec.Phase,
					"group_code":          nil,
					"round_number":        spec.RoundNumber,
					"leg_number":          1,
					"slot_key":            spec.SlotKey,
					"bracket_position":    &bp,
					"home_source":         spec.HomeSource,
					"away_source":         spec.AwaySource,
					"home_team_id":        spec.HomeTeamID,
					"away_team_id":        spec.AwayTeamID,
					"venue":               venue,
					"scheduled_at":        scheduledAt,
					"status":              slotStatus,
					"is_bye":              spec.IsBye,
					"home_regular_score":  0,
					"away_regular_score":  0,
					"went_to_overtime":    false,
					"went_to_shootout":    false,
					"home_shootout_score": 0,
					"away_shootout_score": 0,
					"winner_team_id":      winnerID,
					"started_at":          startedAt,
					"finished_at":         finishedAt,
				}); err != nil {
					return models.Championship{}, err
				}
			} else {
				newGame := models.ChampionshipGame{
					ChampionshipID:  locked.ID,
					Phase:           spec.Phase,
					RoundNumber:     spec.RoundNumber,
					LegNumber:       1,
					SlotKey:         spec.SlotKey,
					BracketPosition: &bp,
					HomeSource:      spec.HomeSource,
					AwaySource:      spec.AwaySource,
					HomeTeamID:      spec.HomeTeamID,
					AwayTeamID:      spec.AwayTeamID,
					Venue:           venue,
					Status:          slotStatus,
					IsBye:           spec.IsBye,
					WinnerTeamID:    winnerID,
				}
				if spec.IsBye {
					t := now
					newGame.StartedAt = &t
					newGame.FinishedAt = &t
				}
				if err := tenancy.Create(txCtx, &newGame); err != nil {
					return models.Championship{}, err
				}
			}

			auditSlots = append(auditSlots, map[string]any{
				"slot_key":     rawSpec.SlotKey,
				"phase":        string(rawSpec.Phase),
				"home_source":  rawSpec.HomeSource,
				"away_source":  rawSpec.AwaySource,
				"home_team_id": rawSpec.HomeTeamID,
				"away_team_id": rawSpec.AwayTeamID,
				"is_bye":       rawSpec.IsBye,
			})
		}

		if _, err := tenancy.Update[models.Championship](txCtx, locked.ID, db.Values{
			"status":               domain.ChampionshipStatusKnockoutStage,
			"bracket_generated_at": now,
			"completed_at":         nil,
		}); err != nil {
			return models.Championship{}, err
		}

		afterSnap := models.AuditSnapshot{
			"status":      string(domain.ChampionshipStatusKnockoutStage),
			"slots_count": len(auditSlots),
			"slots":       auditSlots,
		}
		if err := writeAuditLog(txCtx, locked.ID, nil, "bracket_generated", nil, nil, afterSnap, now); err != nil {
			return models.Championship{}, err
		}

		return tenancy.FindByID[models.Championship](txCtx, locked.ID)
	})
}

// Standings computes the current group standings for a championship owned by the authenticated user.
func (e *Engine) Standings(ctx context.Context, championshipID int64) (map[string]domain.GroupStandings, []string, error) {
	champ, err := tenancy.FindByID[models.Championship](ctx, championshipID)
	if err != nil {
		return nil, nil, err
	}
	if _, err := domain.ParseChampionshipStatus(string(champ.Status)); err != nil {
		return nil, nil, err
	}
	return e.standingsForChampionship(ctx, champ)
}

// Summary computes full standings, podium, totals, and player leaders for a championship.
func (e *Engine) Summary(ctx context.Context, championshipID int64) (domain.Summary, error) {
	champ, err := tenancy.FindByID[models.Championship](ctx, championshipID)
	if err != nil {
		return domain.Summary{}, err
	}
	if _, err := domain.ParseChampionshipStatus(string(champ.Status)); err != nil {
		return domain.Summary{}, err
	}

	teams, err := tenancy.Query[models.ChampionshipTeam](ctx, func(q *tenancy.Filter[models.ChampionshipTeam]) *tenancy.Filter[models.ChampionshipTeam] {
		return q.WhereEq("championship_id", champ.ID)
	}).OrderBy("id").Get(ctx)
	if err != nil {
		return domain.Summary{}, err
	}

	players, err := tenancy.Query[models.ChampionshipPlayer](ctx, func(q *tenancy.Filter[models.ChampionshipPlayer]) *tenancy.Filter[models.ChampionshipPlayer] {
		return q.WhereEq("championship_id", champ.ID)
	}).OrderBy("name").OrderBy("id").Get(ctx)
	if err != nil {
		return domain.Summary{}, err
	}

	games, err := tenancy.Query[models.ChampionshipGame](ctx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champ.ID)
	}).OrderBy("id").Get(ctx)
	if err != nil {
		return domain.Summary{}, err
	}

	return e.SummaryFromLoaded(ctx, champ, teams, players, games)
}

// SummaryFromLoaded computes full standings, podium, totals, and player leaders using
// already-loaded teams, players, and games, querying only the championship's active events.
func (e *Engine) SummaryFromLoaded(
	ctx context.Context,
	champ models.Championship,
	teams []models.ChampionshipTeam,
	players []models.ChampionshipPlayer,
	games []models.ChampionshipGame,
) (domain.Summary, error) {
	if _, err := domain.ParseChampionshipStatus(string(champ.Status)); err != nil {
		return domain.Summary{}, err
	}

	events, err := tenancy.Query[models.ChampionshipGameEvent](ctx, func(q *tenancy.Filter[models.ChampionshipGameEvent]) *tenancy.Filter[models.ChampionshipGameEvent] {
		return q.WhereEq("championship_id", champ.ID)
	}).OrderBy("id").Get(ctx)
	if err != nil {
		return domain.Summary{}, err
	}

	return SummaryFromModels(ctx, champ, teams, players, games, events)
}

// SummaryFromModels builds a domain.Summary purely from already-loaded models, applying all border enum checks.
func SummaryFromModels(
	ctx context.Context,
	champ models.Championship,
	teams []models.ChampionshipTeam,
	players []models.ChampionshipPlayer,
	games []models.ChampionshipGame,
	events []models.ChampionshipGameEvent,
) (domain.Summary, error) {
	if _, err := domain.ParseChampionshipStatus(string(champ.Status)); err != nil {
		return domain.Summary{}, err
	}

	domainPlayers, err := toDomainPlayers(players)
	if err != nil {
		return domain.Summary{}, err
	}
	domainGames, err := toDomainGames(games)
	if err != nil {
		return domain.Summary{}, err
	}
	domainEvents, err := toDomainEvents(events)
	if err != nil {
		return domain.Summary{}, err
	}

	manualRes := domain.ManualTieResolutions{}
	if champ.ManualTieResolutions != nil && champ.ManualTieResolutions.V != nil {
		manualRes = champ.ManualTieResolutions.V
	}

	return domain.BuildSummary(
		champ.Rules.V,
		toDomainTeams(ctx, teams),
		domainPlayers,
		domainGames,
		domainEvents,
		manualRes,
	)
}

func (e *Engine) standingsForChampionship(ctx context.Context, champ models.Championship) (map[string]domain.GroupStandings, []string, error) {
	teams, err := tenancy.Query[models.ChampionshipTeam](ctx, func(q *tenancy.Filter[models.ChampionshipTeam]) *tenancy.Filter[models.ChampionshipTeam] {
		return q.WhereEq("championship_id", champ.ID).WhereNotNull("group_code")
	}).OrderBy("id").Get(ctx)
	if err != nil {
		return nil, nil, err
	}

	games, err := tenancy.Query[models.ChampionshipGame](ctx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champ.ID).WhereEq("phase", domain.GamePhaseGroup)
	}).OrderBy("id").Get(ctx)
	if err != nil {
		return nil, nil, err
	}

	domainGames, err := toDomainGames(games)
	if err != nil {
		return nil, nil, err
	}

	manualRes := domain.ManualTieResolutions{}
	if champ.ManualTieResolutions != nil && champ.ManualTieResolutions.V != nil {
		manualRes = champ.ManualTieResolutions.V
	}

	return (domain.StandingsCalculator{}).Calculate(
		champ.Rules.V,
		toDomainTeams(ctx, teams),
		domainGames,
		manualRes,
	)
}

func knockoutSlotsFromGames(games []domain.Game) []domain.KnockoutSlot {
	slots := make([]domain.KnockoutSlot, 0, len(games))
	for _, g := range games {
		bp := 0
		if g.BracketPosition != nil {
			bp = *g.BracketPosition
		}
		slots = append(slots, domain.KnockoutSlot{
			Phase:           g.Phase,
			RoundNumber:     g.RoundNumber,
			SlotKey:         g.SlotKey,
			BracketPosition: bp,
			HomeSource:      g.HomeSource,
			AwaySource:      g.AwaySource,
			HomeTeamID:      g.HomeTeamID,
			AwayTeamID:      g.AwayTeamID,
			IsBye:           g.IsBye,
		})
	}
	return slots
}
