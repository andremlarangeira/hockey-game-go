package championships

import (
	"context"
	"fmt"
	"strings"

	"go.laravel.com/db"

	domain "app/championships"
	"app/models"
	"app/support/teamcolors"
	"app/tenancy"
)

// CreateChampionship creates a new draft championship owned by the authenticated user.
func (e *Engine) CreateChampionship(ctx context.Context, in CreateChampionshipInput) (models.Championship, error) {
	trimmedName := strings.TrimSpace(in.Name)
	if trimmedName == "" {
		return models.Championship{}, domain.NewError(domain.KindInvalidInput, "Informe o nome do campeonato.")
	}

	trimmedCity := strings.TrimSpace(in.City)
	if trimmedCity == "" {
		return models.Championship{}, domain.NewError(domain.KindInvalidInput, "Informe a cidade do campeonato.")
	}

	if in.StartsOn != nil && in.EndsOn != nil && in.EndsOn.Before(*in.StartsOn) {
		return models.Championship{}, domain.NewError(domain.KindInvalidInput, "A data de encerramento não pode ser anterior à data de início.")
	}

	rules := domain.DefaultRules()
	if in.Rules != nil {
		rules = *in.Rules
	}
	if err := rules.Validate(); err != nil {
		return models.Championship{}, err
	}

	trimmedVenue := trimOptionalString(in.Venue)
	emptyResolutions := db.NewJSON(domain.ManualTieResolutions{})

	return db.TransactionValue(ctx, func(txCtx context.Context) (models.Championship, error) {
		champ := models.Championship{
			Name:                 trimmedName,
			City:                 trimmedCity,
			Venue:                trimmedVenue,
			StartsOn:             in.StartsOn,
			EndsOn:               in.EndsOn,
			Status:               domain.ChampionshipStatusDraft,
			Rules:                db.NewJSON(rules),
			ManualTieResolutions: &emptyResolutions,
		}
		if err := tenancy.Create(txCtx, &champ); err != nil {
			return models.Championship{}, err
		}
		return tenancy.LockChampionship(txCtx, champ.ID)
	})
}

// UpdateDetails updates mutable metadata of an existing championship.
func (e *Engine) UpdateDetails(ctx context.Context, championshipID int64, in UpdateDetailsInput) (models.Championship, error) {
	return db.TransactionValue(ctx, func(txCtx context.Context) (models.Championship, error) {
		locked, err := tenancy.LockChampionship(txCtx, championshipID)
		if err != nil {
			return models.Championship{}, err
		}
		if _, err := domain.ParseChampionshipStatus(string(locked.Status)); err != nil {
			return models.Championship{}, err
		}

		trimmedName := strings.TrimSpace(in.Name)
		if trimmedName == "" {
			return models.Championship{}, domain.NewError(domain.KindInvalidInput, "Informe o nome do campeonato.")
		}

		trimmedCity := strings.TrimSpace(in.City)
		if trimmedCity == "" {
			return models.Championship{}, domain.NewError(domain.KindInvalidInput, "Informe a cidade do campeonato.")
		}

		startsOn := locked.StartsOn
		if in.StartsOn != nil {
			startsOn = in.StartsOn
		}
		endsOn := locked.EndsOn
		if in.EndsOn != nil {
			endsOn = in.EndsOn
		}
		if startsOn != nil && endsOn != nil && endsOn.Before(*startsOn) {
			return models.Championship{}, domain.NewError(domain.KindInvalidInput, "A data de encerramento não pode ser anterior à data de início.")
		}

		if _, err := tenancy.Update[models.Championship](txCtx, locked.ID, db.Values{
			"name":      trimmedName,
			"city":      trimmedCity,
			"venue":     trimOptionalString(in.Venue),
			"starts_on": startsOn,
			"ends_on":   endsOn,
		}); err != nil {
			return models.Championship{}, err
		}

		return tenancy.FindByID[models.Championship](txCtx, locked.ID)
	})
}

// UpdateRules updates championship rules while the championship is still in draft.
func (e *Engine) UpdateRules(ctx context.Context, championshipID int64, rules domain.Rules) (models.Championship, error) {
	return db.TransactionValue(ctx, func(txCtx context.Context) (models.Championship, error) {
		locked, err := tenancy.LockChampionship(txCtx, championshipID)
		if err != nil {
			return models.Championship{}, err
		}

		status, err := domain.ParseChampionshipStatus(string(locked.Status))
		if err != nil {
			return models.Championship{}, err
		}
		if status != domain.ChampionshipStatusDraft {
			return models.Championship{}, domain.NewError(domain.KindDomainRule, "As regras do campeonato estão travadas e só podem ser editadas antes do sorteio dos grupos.")
		}

		if err := rules.Validate(); err != nil {
			return models.Championship{}, err
		}

		if _, err := tenancy.Update[models.Championship](txCtx, locked.ID, db.Values{
			"rules": db.NewJSON(rules),
		}); err != nil {
			return models.Championship{}, err
		}

		return tenancy.FindByID[models.Championship](txCtx, locked.ID)
	})
}

// EnrollTeam enrolls a new team in a draft championship, storing its optional raster logo.
func (e *Engine) EnrollTeam(ctx context.Context, championshipID int64, in EnrollTeamInput) (models.ChampionshipTeam, error) {
	var storedLogoPath string

	team, err := db.TransactionValue(ctx, func(txCtx context.Context) (models.ChampionshipTeam, error) {
		locked, err := tenancy.LockChampionship(txCtx, championshipID)
		if err != nil {
			return models.ChampionshipTeam{}, err
		}

		status, err := domain.ParseChampionshipStatus(string(locked.Status))
		if err != nil {
			return models.ChampionshipTeam{}, err
		}
		if status != domain.ChampionshipStatusDraft {
			return models.ChampionshipTeam{}, domain.NewError(domain.KindDomainRule, "Não é possível inscrever novas equipes após o sorteio dos grupos.")
		}

		teamCount, err := tenancy.Query[models.ChampionshipTeam](txCtx, func(q *tenancy.Filter[models.ChampionshipTeam]) *tenancy.Filter[models.ChampionshipTeam] {
			return q.WhereEq("championship_id", locked.ID)
		}).Count(txCtx)
		if err != nil {
			return models.ChampionshipTeam{}, err
		}
		if teamCount >= MaxTeamsPerChampionship {
			return models.ChampionshipTeam{}, domain.NewError(domain.KindLimitExceeded, fmt.Sprintf("O campeonato suporta no máximo %d equipes.", MaxTeamsPerChampionship))
		}

		trimmedName := strings.TrimSpace(in.Name)
		if trimmedName == "" {
			return models.ChampionshipTeam{}, domain.NewError(domain.KindInvalidInput, "Informe o nome da equipe.")
		}

		primaryColor := in.PrimaryColor
		if primaryColor == "" {
			primaryColor = "#2563eb"
		}
		secondaryColor := in.SecondaryColor
		if secondaryColor == "" {
			secondaryColor = "#ffffff"
		}
		if !teamcolors.IsValidHex(primaryColor) {
			return models.ChampionshipTeam{}, domain.NewError(domain.KindInvalidInput, "Cor primária inválida. Use o formato hexadecimal #RRGGBB.")
		}
		if !teamcolors.IsValidHex(secondaryColor) {
			return models.ChampionshipTeam{}, domain.NewError(domain.KindInvalidInput, "Cor secundária inválida. Use o formato hexadecimal #RRGGBB.")
		}

		if in.SeedPot != nil && *in.SeedPot < 1 {
			return models.ChampionshipTeam{}, domain.NewError(domain.KindInvalidInput, "O pote de sorteio deve ser um número inteiro positivo.")
		}

		duplicateExists, err := tenancy.Query[models.ChampionshipTeam](txCtx, func(q *tenancy.Filter[models.ChampionshipTeam]) *tenancy.Filter[models.ChampionshipTeam] {
			return q.WhereEq("championship_id", locked.ID).WhereEq("name", trimmedName)
		}).Exists(txCtx)
		if err != nil {
			return models.ChampionshipTeam{}, err
		}
		if duplicateExists {
			return models.ChampionshipTeam{}, domain.NewError(domain.KindDomainRule, fmt.Sprintf("Já existe uma equipe inscrita com o nome \"%s\" neste campeonato.", trimmedName))
		}

		var logoPtr *string
		if in.Logo != nil {
			path, err := storeRasterLogo(txCtx, locked.UserID, in.Logo)
			if err != nil {
				return models.ChampionshipTeam{}, err
			}
			storedLogoPath = path
			logoPtr = &path
		}

		created := models.ChampionshipTeam{
			ChampionshipID: locked.ID,
			Name:           trimmedName,
			ShortName:      trimOptionalString(in.ShortName),
			PrimaryColor:   primaryColor,
			SecondaryColor: secondaryColor,
			LogoPath:       logoPtr,
			SeedPot:        in.SeedPot,
		}
		if err := tenancy.Create(txCtx, &created); err != nil {
			return models.ChampionshipTeam{}, err
		}
		return created, nil
	})
	if err != nil {
		deleteMediaPath(ctx, storedLogoPath)
		return models.ChampionshipTeam{}, err
	}

	return team, nil
}

// UpdateTeam updates an enrolled team and manages raster logo replacement/removal.
func (e *Engine) UpdateTeam(ctx context.Context, championshipID, teamID int64, in UpdateTeamInput) (models.ChampionshipTeam, error) {
	var newLogoPath string
	var oldLogoToDelete string

	team, err := db.TransactionValue(ctx, func(txCtx context.Context) (models.ChampionshipTeam, error) {
		locked, err := tenancy.LockChampionship(txCtx, championshipID)
		if err != nil {
			return models.ChampionshipTeam{}, err
		}

		status, err := domain.ParseChampionshipStatus(string(locked.Status))
		if err != nil {
			return models.ChampionshipTeam{}, err
		}

		lockedTeam, err := tenancy.LockChampionshipTeam(txCtx, locked.ID, teamID)
		if err != nil {
			return models.ChampionshipTeam{}, err
		}

		resolvedName := lockedTeam.Name
		if in.Name != nil {
			resolvedName = *in.Name
		}
		trimmedName := strings.TrimSpace(resolvedName)
		if trimmedName == "" {
			return models.ChampionshipTeam{}, domain.NewError(domain.KindInvalidInput, "Informe o nome da equipe.")
		}

		resolvedShortName := lockedTeam.ShortName
		if in.ShortName != nil {
			resolvedShortName = in.ShortName
		}
		trimmedShortName := trimOptionalString(resolvedShortName)

		resolvedPrimary := lockedTeam.PrimaryColor
		if in.PrimaryColor != nil {
			resolvedPrimary = *in.PrimaryColor
		}
		resolvedSecondary := lockedTeam.SecondaryColor
		if in.SecondaryColor != nil {
			resolvedSecondary = *in.SecondaryColor
		}
		if !teamcolors.IsValidHex(resolvedPrimary) {
			return models.ChampionshipTeam{}, domain.NewError(domain.KindInvalidInput, "Cor primária inválida. Use o formato hexadecimal #RRGGBB.")
		}
		if !teamcolors.IsValidHex(resolvedSecondary) {
			return models.ChampionshipTeam{}, domain.NewError(domain.KindInvalidInput, "Cor secundária inválida. Use o formato hexadecimal #RRGGBB.")
		}

		if in.SeedPot != nil && *in.SeedPot < 1 {
			return models.ChampionshipTeam{}, domain.NewError(domain.KindInvalidInput, "O pote de sorteio deve ser um número inteiro positivo.")
		}

		duplicateExists, err := tenancy.Query[models.ChampionshipTeam](txCtx, func(q *tenancy.Filter[models.ChampionshipTeam]) *tenancy.Filter[models.ChampionshipTeam] {
			return q.WhereEq("championship_id", locked.ID).
				WhereEq("name", trimmedName).
				WhereNe("id", lockedTeam.ID)
		}).Exists(txCtx)
		if err != nil {
			return models.ChampionshipTeam{}, err
		}
		if duplicateExists {
			return models.ChampionshipTeam{}, domain.NewError(domain.KindDomainRule, fmt.Sprintf("Já existe outra equipe inscrita com o nome \"%s\" neste campeonato.", trimmedName))
		}

		resolvedLogo := lockedTeam.LogoPath
		if in.Logo != nil {
			path, err := storeRasterLogo(txCtx, locked.UserID, in.Logo)
			if err != nil {
				return models.ChampionshipTeam{}, err
			}
			newLogoPath = path
			resolvedLogo = &newLogoPath
			if lockedTeam.LogoPath != nil && *lockedTeam.LogoPath != "" {
				oldLogoToDelete = *lockedTeam.LogoPath
			}
		} else if in.RemoveLogo && lockedTeam.LogoPath != nil && *lockedTeam.LogoPath != "" {
			oldLogoToDelete = *lockedTeam.LogoPath
			resolvedLogo = nil
		}

		updates := db.Values{
			"name":            trimmedName,
			"short_name":      trimmedShortName,
			"primary_color":   resolvedPrimary,
			"secondary_color": resolvedSecondary,
			"logo_path":       resolvedLogo,
		}
		if status == domain.ChampionshipStatusDraft {
			if in.ClearSeedPot {
				updates["seed_pot"] = nil
			} else if in.SeedPot != nil {
				updates["seed_pot"] = *in.SeedPot
			}
		}

		if _, err := tenancy.Update[models.ChampionshipTeam](txCtx, lockedTeam.ID, updates); err != nil {
			return models.ChampionshipTeam{}, err
		}

		return tenancy.FindByID[models.ChampionshipTeam](txCtx, lockedTeam.ID)
	})
	if err != nil {
		deleteMediaPath(ctx, newLogoPath)
		return models.ChampionshipTeam{}, err
	}

	deleteMediaPath(ctx, oldLogoToDelete)
	return team, nil
}

// RemoveTeam removes a team and its roster from a draft championship without recorded games/events.
func (e *Engine) RemoveTeam(ctx context.Context, championshipID, teamID int64) error {
	var logoToDelete string

	err := db.Transaction(ctx, func(txCtx context.Context) error {
		locked, err := tenancy.LockChampionship(txCtx, championshipID)
		if err != nil {
			return err
		}

		status, err := domain.ParseChampionshipStatus(string(locked.Status))
		if err != nil {
			return err
		}
		if status != domain.ChampionshipStatusDraft {
			return domain.NewError(domain.KindDomainRule, "Equipes não podem ser removidas após o sorteio dos grupos.")
		}

		lockedTeam, err := tenancy.LockChampionshipTeam(txCtx, locked.ID, teamID)
		if err != nil {
			return err
		}

		hasGames, err := tenancy.Query[models.ChampionshipGame](txCtx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
			return q.WhereEq("championship_id", locked.ID).
				WhereGroup(func(sub *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
					return sub.WhereEq("home_team_id", lockedTeam.ID).
						OrWhereEq("away_team_id", lockedTeam.ID).
						OrWhereEq("winner_team_id", lockedTeam.ID)
				})
		}).Exists(txCtx)
		if err != nil {
			return err
		}

		hasEvents, err := tenancy.QueryWithTrashed[models.ChampionshipGameEvent](txCtx, func(q *tenancy.Filter[models.ChampionshipGameEvent]) *tenancy.Filter[models.ChampionshipGameEvent] {
			return q.WhereEq("championship_id", locked.ID).WhereEq("team_id", lockedTeam.ID)
		}).Exists(txCtx)
		if err != nil {
			return err
		}
		if hasGames || hasEvents {
			return domain.NewError(domain.KindDomainRule, "Não é possível remover uma equipe que já possui jogos ou eventos registrados.")
		}

		if lockedTeam.LogoPath != nil && *lockedTeam.LogoPath != "" {
			logoToDelete = *lockedTeam.LogoPath
		}

		if _, err := tenancy.DeleteWhere[models.ChampionshipPlayer](txCtx, func(q *tenancy.Filter[models.ChampionshipPlayer]) *tenancy.Filter[models.ChampionshipPlayer] {
			return q.WhereEq("championship_team_id", lockedTeam.ID)
		}); err != nil {
			return err
		}

		_, err = tenancy.Delete[models.ChampionshipTeam](txCtx, lockedTeam.ID)
		return err
	})
	if err != nil {
		return err
	}

	deleteMediaPath(ctx, logoToDelete)
	return nil
}

// AddPlayer adds a player to an enrolled team while enforcing roster limits and unique jersey numbers.
func (e *Engine) AddPlayer(ctx context.Context, championshipID, teamID int64, in AddPlayerInput) (models.ChampionshipPlayer, error) {
	return db.TransactionValue(ctx, func(txCtx context.Context) (models.ChampionshipPlayer, error) {
		locked, err := tenancy.LockChampionship(txCtx, championshipID)
		if err != nil {
			return models.ChampionshipPlayer{}, err
		}

		status, err := domain.ParseChampionshipStatus(string(locked.Status))
		if err != nil {
			return models.ChampionshipPlayer{}, err
		}
		if status == domain.ChampionshipStatusCompleted {
			return models.ChampionshipPlayer{}, domain.NewError(domain.KindDomainRule, "Não é possível inscrever jogadores em um campeonato já encerrado.")
		}

		lockedTeam, err := tenancy.LockChampionshipTeam(txCtx, locked.ID, teamID)
		if err != nil {
			return models.ChampionshipPlayer{}, err
		}

		trimmedName := strings.TrimSpace(in.Name)
		if trimmedName == "" {
			return models.ChampionshipPlayer{}, domain.NewError(domain.KindInvalidInput, "Informe o nome do jogador.")
		}

		if in.JerseyNumber < 0 || in.JerseyNumber > 999 {
			return models.ChampionshipPlayer{}, domain.NewError(domain.KindInvalidInput, "O número da camisa deve estar entre 0 e 999.")
		}

		pos := in.Position
		if pos == "" {
			pos = domain.PlayerPositionUniversal
		}
		pos, err = domain.ParsePlayerPosition(string(pos))
		if err != nil {
			return models.ChampionshipPlayer{}, err
		}

		teamCount, err := tenancy.Query[models.ChampionshipPlayer](txCtx, func(q *tenancy.Filter[models.ChampionshipPlayer]) *tenancy.Filter[models.ChampionshipPlayer] {
			return q.WhereEq("championship_team_id", lockedTeam.ID)
		}).Count(txCtx)
		if err != nil {
			return models.ChampionshipPlayer{}, err
		}
		if teamCount >= MaxPlayersPerTeam {
			return models.ChampionshipPlayer{}, domain.NewError(domain.KindLimitExceeded, fmt.Sprintf("A equipe atingiu o limite máximo de %d jogadores.", MaxPlayersPerTeam))
		}

		champCount, err := tenancy.Query[models.ChampionshipPlayer](txCtx, func(q *tenancy.Filter[models.ChampionshipPlayer]) *tenancy.Filter[models.ChampionshipPlayer] {
			return q.WhereEq("championship_id", locked.ID)
		}).Count(txCtx)
		if err != nil {
			return models.ChampionshipPlayer{}, err
		}
		if champCount >= MaxPlayersPerChampionship {
			return models.ChampionshipPlayer{}, domain.NewError(domain.KindLimitExceeded, fmt.Sprintf("O campeonato atingiu o limite máximo de %d jogadores.", MaxPlayersPerChampionship))
		}

		jerseyInUse, err := tenancy.Query[models.ChampionshipPlayer](txCtx, func(q *tenancy.Filter[models.ChampionshipPlayer]) *tenancy.Filter[models.ChampionshipPlayer] {
			return q.WhereEq("championship_team_id", lockedTeam.ID).WhereEq("jersey_number", in.JerseyNumber)
		}).Exists(txCtx)
		if err != nil {
			return models.ChampionshipPlayer{}, err
		}
		if jerseyInUse {
			return models.ChampionshipPlayer{}, domain.NewError(domain.KindDomainRule, fmt.Sprintf("A camisa #%d já está em uso nesta equipe.", in.JerseyNumber))
		}

		created := models.ChampionshipPlayer{
			ChampionshipID:     locked.ID,
			ChampionshipTeamID: lockedTeam.ID,
			Name:               trimmedName,
			JerseyNumber:       in.JerseyNumber,
			Position:           pos,
			IsGoalkeeper:       in.IsGoalkeeper || pos == domain.PlayerPositionGoalkeeper,
		}
		if err := tenancy.Create(txCtx, &created); err != nil {
			return models.ChampionshipPlayer{}, err
		}
		return created, nil
	})
}

// UpdatePlayer updates an enrolled championship player.
func (e *Engine) UpdatePlayer(ctx context.Context, championshipID, teamID, playerID int64, in UpdatePlayerInput) (models.ChampionshipPlayer, error) {
	return db.TransactionValue(ctx, func(txCtx context.Context) (models.ChampionshipPlayer, error) {
		locked, err := tenancy.LockChampionship(txCtx, championshipID)
		if err != nil {
			return models.ChampionshipPlayer{}, err
		}

		lockedPlayer, err := tenancy.LockChampionshipPlayer(txCtx, locked.ID, playerID)
		if err != nil {
			return models.ChampionshipPlayer{}, err
		}
		if teamID > 0 && lockedPlayer.ChampionshipTeamID != teamID {
			return models.ChampionshipPlayer{}, domain.NewError(domain.KindDomainRule, "O jogador informado não pertence a esta equipe.")
		}

		resolvedPos, err := domain.ParsePlayerPosition(string(lockedPlayer.Position))
		if err != nil {
			return models.ChampionshipPlayer{}, err
		}
		if in.Position != nil {
			resolvedPos, err = domain.ParsePlayerPosition(string(*in.Position))
			if err != nil {
				return models.ChampionshipPlayer{}, err
			}
		}

		resolvedName := lockedPlayer.Name
		if in.Name != nil {
			resolvedName = *in.Name
		}
		trimmedName := strings.TrimSpace(resolvedName)
		if trimmedName == "" {
			return models.ChampionshipPlayer{}, domain.NewError(domain.KindInvalidInput, "Informe o nome do jogador.")
		}

		resolvedJersey := lockedPlayer.JerseyNumber
		if in.JerseyNumber != nil {
			resolvedJersey = *in.JerseyNumber
		}
		if resolvedJersey < 0 || resolvedJersey > 999 {
			return models.ChampionshipPlayer{}, domain.NewError(domain.KindInvalidInput, "O número da camisa deve estar entre 0 e 999.")
		}

		resolvedGoalkeeper := lockedPlayer.IsGoalkeeper
		if in.IsGoalkeeper != nil {
			resolvedGoalkeeper = *in.IsGoalkeeper
		} else if resolvedPos == domain.PlayerPositionGoalkeeper {
			resolvedGoalkeeper = true
		}

		jerseyInUse, err := tenancy.Query[models.ChampionshipPlayer](txCtx, func(q *tenancy.Filter[models.ChampionshipPlayer]) *tenancy.Filter[models.ChampionshipPlayer] {
			return q.WhereEq("championship_team_id", lockedPlayer.ChampionshipTeamID).
				WhereEq("jersey_number", resolvedJersey).
				WhereNe("id", lockedPlayer.ID)
		}).Exists(txCtx)
		if err != nil {
			return models.ChampionshipPlayer{}, err
		}
		if jerseyInUse {
			return models.ChampionshipPlayer{}, domain.NewError(domain.KindDomainRule, fmt.Sprintf("A camisa #%d já está em uso nesta equipe.", resolvedJersey))
		}

		if _, err := tenancy.Update[models.ChampionshipPlayer](txCtx, lockedPlayer.ID, db.Values{
			"name":          trimmedName,
			"jersey_number": resolvedJersey,
			"position":      resolvedPos,
			"is_goalkeeper": resolvedGoalkeeper,
		}); err != nil {
			return models.ChampionshipPlayer{}, err
		}

		return tenancy.FindByID[models.ChampionshipPlayer](txCtx, lockedPlayer.ID)
	})
}

// RemovePlayer deletes a championship player when they have no non-deleted game events.
func (e *Engine) RemovePlayer(ctx context.Context, championshipID, teamID, playerID int64) error {
	return db.Transaction(ctx, func(txCtx context.Context) error {
		locked, err := tenancy.LockChampionship(txCtx, championshipID)
		if err != nil {
			return err
		}

		lockedPlayer, err := tenancy.LockChampionshipPlayer(txCtx, locked.ID, playerID)
		if err != nil {
			return err
		}
		if teamID > 0 && lockedPlayer.ChampionshipTeamID != teamID {
			return domain.NewError(domain.KindDomainRule, "O jogador informado não pertence a esta equipe.")
		}

		hasActiveEvents, err := tenancy.Query[models.ChampionshipGameEvent](txCtx, func(q *tenancy.Filter[models.ChampionshipGameEvent]) *tenancy.Filter[models.ChampionshipGameEvent] {
			return q.WhereEq("championship_id", locked.ID).
				WhereGroup(func(sub *tenancy.Filter[models.ChampionshipGameEvent]) *tenancy.Filter[models.ChampionshipGameEvent] {
					return sub.WhereEq("primary_player_id", lockedPlayer.ID).
						OrWhereEq("first_assist_player_id", lockedPlayer.ID).
						OrWhereEq("second_assist_player_id", lockedPlayer.ID)
				})
		}).Exists(txCtx)
		if err != nil {
			return err
		}
		if hasActiveEvents {
			return domain.NewError(domain.KindDomainRule, "Não é possível remover um jogador que possui gols, assistências ou cobranças registrados em partidas.")
		}

		_, err = tenancy.Delete[models.ChampionshipPlayer](txCtx, lockedPlayer.ID)
		return err
	})
}
