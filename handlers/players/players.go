package players

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/numeric"
	"go.laravel.com/storage"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
	"app/rules"
	"app/services"
	"app/tenancy"
)

type PlayerInput struct {
	Name         string          `json:"name"`
	JerseyNumber int             `json:"jersey_number"`
	Level        numeric.Decimal `json:"level"`
	Present      bool            `json:"present"`
	Photo        *web.Upload     `json:"photo"`
	RemovePhoto  bool            `json:"remove_photo"`

	ignorePlayer *models.Player
}

func (f *PlayerInput) Rules(r *web.Request) (validation.Rules, error) {
	user := models.CurrentUser(r)
	uniqueJersey := rules.Unique[models.Player]("jersey_number").
		Where("user_id", user.ID).
		Message(rules.PlayerJerseyUniqueMessage)
	if f.ignorePlayer != nil {
		uniqueJersey = uniqueJersey.Ignore(f.ignorePlayer)
	}

	return validation.For(f,
		rule.Field(&f.Name, rules.Required(), rules.Max(100)).Label("nome"),
		rule.Field(&f.JerseyNumber, rules.Required(), rules.BetweenInt(0, 999), uniqueJersey).
			Label("número da camisa").
			Invalid("Informe um número inteiro válido para a camisa."),
		rule.Field(&f.Level, rules.Required(), rules.BetweenNum(1, 5), rules.MultipleOf(0.5)).
			Label("nível").
			Invalid("Informe um nível numérico válido."),
		rule.Field(&f.Present, rules.Required()).
			Label("presença").
			Invalid("O campo presença deve ser verdadeiro ou falso."),
		rule.Field(&f.Photo, rules.Image(), rules.Mimes("jpg", "jpeg", "png", "webp"), rules.FileMaxKB(4096)).
			Label("foto"),
	), nil
}

type PresenceInput struct {
	Present bool `json:"present"`
}

func (f *PresenceInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Present, rules.Required()).
			Label("presença").
			Invalid("O campo presença deve ser verdadeiro ou falso."),
	)
}

type SyncPresenceChange struct {
	PlayerID  int64     `json:"player_id"`
	Present   bool      `json:"present"`
	ChangedAt time.Time `json:"changed_at"`
}

func (c *SyncPresenceChange) Rules() validation.Rules {
	return validation.For(c,
		rule.Field(&c.PlayerID, rules.Required()).Label("jogador"),
		rule.Field(&c.Present, rules.Required()).Label("presença"),
		rule.Field(&c.ChangedAt, rules.Required()).Label("data da alteração"),
	)
}

type SyncPresenceInput struct {
	Changes []SyncPresenceChange `json:"changes"`
}

func (f *SyncPresenceInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Changes, rules.Required(), rules.MaxItems(500)).Label("alterações"),
	)
}

func Index(r *web.Request) *web.Response {
	active, err := tenancy.Query[models.Player](r, tenancy.ActivePlayers).OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	archived, err := tenancy.Query[models.Player](r, tenancy.ArchivedPlayers).OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	presentCount := 0
	for _, p := range active {
		if p.Present {
			presentCount++
		}
	}

	return inertia.Render("players/Index", inertia.Props{
		"players":         models.PresentPlayers(r, active),
		"archivedPlayers": models.PresentPlayers(r, archived),
		"presentCount":    presentCount,
	})
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[PlayerInput]()
	if err != nil {
		if web.StatusOf(err) == http.StatusRequestEntityTooLarge {
			return web.Invalid("photo", rules.FileTooLargeMessage("foto", 4))
		}
		return web.Fail(err)
	}

	user := models.CurrentUser(r)
	disk := storage.Use(services.MediaDiskName(r))

	player := models.NewPlayer(form.Name, form.JerseyNumber, form.Level)
	player.Present = form.Present

	var storedPath string
	if form.Photo != nil {
		path, err := form.Photo.Store(r, disk, fmt.Sprintf("jogadores/%d", user.ID))
		if err != nil {
			return web.Fail(err)
		}
		storedPath = path
		player.PhotoPath = &storedPath
	}

	if err := tenancy.Create(r, &player); err != nil {
		if storedPath != "" {
			_ = disk.Delete(r, storedPath)
		}
		if db.IsUniqueViolation(err) {
			return web.Invalid("jersey_number", rules.PlayerJerseyUniqueMessage)
		}
		return web.Fail(err)
	}

	return web.Back().With("success", rules.PlayerCreatedMessage)
}

func Update(r *web.Request) *web.Response {
	player, err := tenancy.Find[models.Player](r, "player")
	if err != nil {
		return web.Fail(err)
	}

	form := PlayerInput{ignorePlayer: &player}
	if err := r.ValidateInto(&form); err != nil {
		if web.StatusOf(err) == http.StatusRequestEntityTooLarge {
			return web.Invalid("photo", rules.FileTooLargeMessage("foto", 4))
		}
		return web.Fail(err)
	}

	user := models.CurrentUser(r)
	disk := storage.Use(services.MediaDiskName(r))

	values := db.Values{
		"name":          form.Name,
		"jersey_number": form.JerseyNumber,
		"level":         form.Level,
		"present":       form.Present,
	}

	var newPath string
	var oldPathToDelete string

	if form.Photo != nil {
		path, err := form.Photo.Store(r, disk, fmt.Sprintf("jogadores/%d", user.ID))
		if err != nil {
			return web.Fail(err)
		}
		newPath = path
		values["photo_path"] = newPath
		if player.PhotoPath != nil && *player.PhotoPath != "" {
			oldPathToDelete = *player.PhotoPath
		}
	} else if form.RemovePhoto {
		values["photo_path"] = nil
		if player.PhotoPath != nil && *player.PhotoPath != "" {
			oldPathToDelete = *player.PhotoPath
		}
	}

	if _, err := tenancy.Update[models.Player](r, player.ID, values); err != nil {
		if newPath != "" {
			_ = disk.Delete(r, newPath)
		}
		if db.IsUniqueViolation(err) {
			return web.Invalid("jersey_number", rules.PlayerJerseyUniqueMessage)
		}
		return web.Fail(err)
	}

	if oldPathToDelete != "" {
		_ = disk.Delete(r, oldPathToDelete)
	}

	return web.Back().With("success", rules.PlayerUpdatedMessage)
}

func Destroy(r *web.Request) *web.Response {
	player, err := tenancy.Find[models.Player](r, "player")
	if err != nil {
		return web.Fail(err)
	}

	now := date.Now(r)
	if _, err := tenancy.Update[models.Player](r, player.ID, db.Values{
		"archived_at":         now,
		"present":             false,
		"presence_changed_at": now,
	}); err != nil {
		return web.Fail(err)
	}

	return web.Back().With("success", rules.PlayerArchivedMessage)
}

func Restore(r *web.Request) *web.Response {
	player, err := tenancy.Find[models.Player](r, "player")
	if err != nil {
		return web.Fail(err)
	}

	if _, err := tenancy.Update[models.Player](r, player.ID, db.Values{
		"archived_at":         nil,
		"presence_changed_at": date.Now(r),
	}); err != nil {
		return web.Fail(err)
	}

	return web.Back().With("success", rules.PlayerRestoredMessage)
}

func Presence(r *web.Request) *web.Response {
	player, err := tenancy.Find[models.Player](r, "player")
	if err != nil {
		return web.Fail(err)
	}

	if player.IsArchived() {
		return web.Back()
	}

	form, err := r.Validate[PresenceInput]()
	if err != nil {
		return web.Fail(err)
	}

	if _, err := tenancy.Update[models.Player](r, player.ID, db.Values{
		"present":             form.Present,
		"presence_changed_at": date.Now(r),
	}); err != nil {
		return web.Fail(err)
	}

	return web.Back()
}

func PresenceAll(r *web.Request) *web.Response {
	form, err := r.Validate[PresenceInput]()
	if err != nil {
		return web.Fail(err)
	}

	if _, err := tenancy.UpdateWhere[models.Player](r, tenancy.ActivePlayers, db.Values{
		"present":             form.Present,
		"presence_changed_at": date.Now(r),
	}); err != nil {
		return web.Fail(err)
	}

	return web.Back()
}

func SyncPresence(r *web.Request) *web.Response {
	form, err := r.Validate[SyncPresenceInput]()
	if err != nil {
		return web.Fail(err)
	}

	applied, processed, err := syncPresence(r, form.Changes, tenancy.Update[models.Player])
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{
		"applied":   applied,
		"processed": processed,
	})
}

func syncPresence(
	ctx context.Context,
	changes []SyncPresenceChange,
	applyUpdate func(context.Context, int64, db.Values) (int64, error),
) ([]int64, []int64, error) {
	ids := make([]int64, 0, len(changes))
	seen := make(map[int64]struct{}, len(changes))
	for _, change := range changes {
		if _, ok := seen[change.PlayerID]; !ok {
			seen[change.PlayerID] = struct{}{}
			ids = append(ids, change.PlayerID)
		}
	}

	applied := make([]int64, 0, len(changes))
	processed := make([]int64, 0, len(changes))

	err := db.Transaction(ctx, func(txCtx context.Context) error {
		byID := make(map[int64]*models.Player, len(ids))
		if len(ids) > 0 {
			loaded, err := tenancy.Query[models.Player](txCtx, func(q *tenancy.Filter[models.Player]) *tenancy.Filter[models.Player] {
				return tenancy.ActivePlayers(q).WhereIn("id", ids)
			}).Get(txCtx)
			if err != nil {
				return err
			}
			for i := range loaded {
				p := loaded[i]
				byID[p.ID] = &p
			}
		}

		for _, change := range changes {
			player, ok := byID[change.PlayerID]
			if !ok {
				continue
			}
			processed = append(processed, player.ID)

			changedAt := change.ChangedAt.UTC()
			if player.PresenceChangedAt != nil && !changedAt.After(player.PresenceChangedAt.UTC()) {
				continue
			}

			if _, err := applyUpdate(txCtx, player.ID, db.Values{
				"present":             change.Present,
				"presence_changed_at": changedAt,
			}); err != nil {
				return err
			}

			player.Present = change.Present
			player.PresenceChangedAt = &changedAt
			if !slices.Contains(applied, player.ID) {
				applied = append(applied, player.ID)
			}
		}

		return nil
	})
	if err != nil {
		return nil, nil, err
	}

	return applied, processed, nil
}
