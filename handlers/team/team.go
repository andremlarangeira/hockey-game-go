package team

import (
	"fmt"
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/storage"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
	"app/rules"
	"app/services"
	"app/tenancy"
)

type UpdateTeamInput struct {
	Name           string      `json:"name"`
	Email          string      `json:"email" transform:"lowercase"`
	PrimaryColor   string      `json:"primary_color"`
	SecondaryColor string      `json:"secondary_color"`
	Logo           *web.Upload `json:"logo"`
	RemoveLogo     bool        `json:"remove_logo"`
}

func (f *UpdateTeamInput) Rules(r *web.Request) (validation.Rules, error) {
	user := models.CurrentUser(r)

	return validation.For(f,
		rule.Field(&f.Name, rules.Required(), rules.Max(80)).Label("nome do time"),
		rule.Field(&f.Email, rules.Required(), rules.Email(), rules.Max(255), rules.Unique[models.User]().Ignore(user)).
			Label("e-mail"),
		rule.Field(&f.PrimaryColor, rules.Required(), rules.HexColor()).Label("cor principal"),
		rule.Field(&f.SecondaryColor, rules.Required(), rules.HexColor()).Label("cor secundária"),
		rule.Field(&f.Logo, rules.Image(), rules.Mimes("jpg", "jpeg", "png", "webp"), rules.FileMaxKB(4096)).
			Label("escudo"),
	), nil
}

func Edit(r *web.Request) *web.Response {
	return inertia.Render("settings/Team", inertia.Props{
		"team": models.PresentUser(r, models.CurrentUser(r)),
	})
}

func Update(r *web.Request) *web.Response {
	form, err := r.Validate[UpdateTeamInput]()
	if err != nil {
		if web.StatusOf(err) == http.StatusRequestEntityTooLarge {
			return web.Invalid("logo", rules.FileTooLargeMessage("escudo", 4))
		}
		return web.Fail(err)
	}

	user := models.CurrentUser(r)
	disk := storage.Use(services.MediaDiskName(r))

	values := db.Values{
		"name":            form.Name,
		"email":           form.Email,
		"primary_color":   form.PrimaryColor,
		"secondary_color": form.SecondaryColor,
	}

	var newPath string
	var oldPathToDelete string

	if form.Logo != nil {
		path, err := form.Logo.Store(r, disk, fmt.Sprintf("logos/%d", user.ID))
		if err != nil {
			return web.Fail(err)
		}
		newPath = path
		values["logo_path"] = newPath
		if user.LogoPath != nil && *user.LogoPath != "" {
			oldPathToDelete = *user.LogoPath
		}
	} else if form.RemoveLogo {
		values["logo_path"] = nil
		if user.LogoPath != nil && *user.LogoPath != "" {
			oldPathToDelete = *user.LogoPath
		}
	}

	if err := tenancy.UpdateCurrentUser(r, values); err != nil {
		if newPath != "" {
			_ = disk.Delete(r, newPath)
		}
		if db.IsUniqueViolation(err) {
			return web.Invalid("email", "Este e-mail já está em uso.")
		}
		return web.Fail(err)
	}

	if oldPathToDelete != "" {
		_ = disk.Delete(r, oldPathToDelete)
	}

	return web.Back().With("success", rules.TeamUpdatedMessage)
}
