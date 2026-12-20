package bootstrap

import (
	"errors"
	"fmt"
	"mime"
	"net/http"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/postgres"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/inertia"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/validation"
	"go.laravel.com/web"

	"app/championships"
	"app/commands"
	"app/database/migrations"
	"app/database/schema"
	"app/database/seeders"
	"app/jobs"
	"app/listeners"
	"app/models"
	"app/resources"
	"app/routes"
	"app/rules"
	"app/services"
	"app/shareimage"
	"app/support"
)

type publicDiskRootGuard struct{}
type productionAppURLGuard struct{}
type shareImageWarmup struct{}

func init() {
	_ = mime.AddExtensionType(".wav", "audio/wav")
}

func (publicDiskRootGuard) Register(app *laravel.Registrar) error {
	if app.Config().App.Env == config.Production &&
		strings.TrimSpace(app.Env().String("PUBLIC_DISK_ROOT", "")) != "" {
		return errors.New("bootstrap: PUBLIC_DISK_ROOT is not allowed when APP_ENV=production")
	}
	return nil
}

func (productionAppURLGuard) Register(app *laravel.Registrar) error {
	if app.Config().App.Env == config.Production {
		raw := strings.TrimSpace(app.Env().String("APP_URL", ""))
		if _, err := support.ValidateAppURL(raw, true); err != nil {
			return errors.New("bootstrap: APP_URL must be set to a valid http(s) URL with a non-loopback host when APP_ENV=production")
		}
	}
	return nil
}

func (shareImageWarmup) Register(*laravel.Registrar) error {
	return shareimage.Warmup()
}

func Options() laravel.Options {
	var registrationEnabled bool

	return laravel.Options{
		Packages: []laravel.Package{publicDiskRootGuard{}, productionAppURLGuard{}, shareImageWarmup{}},
		Configure: func(cfg *config.Config, env *config.Env) {
			registrationEnabled = env.Bool("REGISTRATION_ENABLED", false)
			if cfg.App.Env != config.Production {
				if root := strings.TrimSpace(env.String("PUBLIC_DISK_ROOT", "")); root != "" {
					if cfg.Filesystems.Disks == nil {
						cfg.Filesystems.Disks = map[string]config.Disk{}
					}
					cfg.Filesystems.Disks["public"] = config.LocalDisk{
						Root:   root,
						Mount:  "/storage",
						Public: true,
					}
				}
			}
		},
		Routes: laravel.Routes{
			Web: func(route *routing.Router, cfg *config.Config) {
				routes.Web(route, cfg, registrationEnabled)
			},
			API:      routes.API,
			Bare:     routes.PublicImages,
			Channels: routes.Channels,
			Health:   "/up",
		},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			m.Replace(middleware.EncryptCookies{Except: []string{"appearance"}})
			m.Web.Append(auth.Session[models.User]{})

			m.Web.Append(inertia.Middleware{
				Share:     share,
				ErrorPage: "Error",
			})
			m.Web.Append(web.MiddlewareFunc(attachRootViewData))
		},
		Errors: web.Errors{
			Ignore:  ignoreError,
			Render:  renderError,
			Respond: finishError,
		},
		Views: resources.Views,

		Drivers:    []db.Driver{postgres.Driver, sqlite.Driver},
		Migrations: migrations.All,
		Schema:     schema.Dumps,
		Seeders:    seeders.All,

		Commands:  commands.All,
		Schedule:  commands.Schedule,
		Listeners: listeners.All,
		Jobs:      jobs.All,

		Services: laravel.BuildServices(services.New),
	}
}

func attachRootViewData(r *web.Request, next web.Next) *web.Response {
	appearance := "system"
	if c, err := r.Cookie("appearance"); err == nil {
		switch c.Value {
		case "light", "dark", "system":
			appearance = c.Value
		}
	}
	inertia.ViewData(r, "appearance", appearance)

	theme := support.ResolveTeamTheme(models.CurrentUser(r))
	inertia.ViewData(r, "teamPrimary", theme.PrimaryCSS)
	inertia.ViewData(r, "teamPrimaryText", theme.PrimaryTextCSS)
	inertia.ViewData(r, "teamSecondary", theme.SecondaryCSS)

	return next(r)
}

func ignoreError(err error) bool {
	_, isChampErr := errors.AsType[*championships.Error](err)
	return isChampErr
}

func renderError(r *web.Request, err error) *web.Response {
	if champErr, ok := errors.AsType[*championships.Error](err); ok {
		if r.ExpectsJSON() && r.Header.Get("X-Inertia") == "" {
			res := web.JSON(map[string]any{
				"message": champErr.Message,
				"errors": map[string][]string{
					"championship": {champErr.Message},
				},
			})
			res.Status = http.StatusUnprocessableEntity
			return res
		}
		if r.HasSession() {
			r.Session().FlashErrors(r.Header.Get("X-Inertia-Error-Bag"), validation.Errors{
				{Field: "championship", Messages: []string{champErr.Message}},
			})
			return web.Back()
		}
		return nil
	}

	if r.ExpectsJSON() {
		if web.StatusOf(err) == http.StatusBadRequest {
			var webErr *web.Error
			if errors.As(err, &webErr) {
				switch webErr.Message {
				case "The request body is not valid JSON.", "The request body must be valid JSON.", "The request body could not be read.":
					res := web.JSON(map[string]any{
						"message": rules.InvalidJSONBodyMessage,
					})
					res.Status = http.StatusBadRequest
					return res
				}
			}
		}

		if invalid, ok := errors.AsType[*web.InputError](err); ok && web.StatusOf(err) == http.StatusUnprocessableEntity {
			res := web.JSON(map[string]any{
				"message": formatInputErrorPtBR(invalid.Fields),
				"errors":  invalid.Fields,
			})
			res.Status = http.StatusUnprocessableEntity
			return res
		}
	}

	if web.StatusOf(err) != http.StatusRequestEntityTooLarge {
		return nil
	}

	var field, label string
	switch {
	case r.RouteIs("players.store", "players.update"):
		field, label = "photo", "foto"
	case r.RouteIs("team.update", "championships.teams.store", "championships.teams.update", "championships.times.store", "championships.times.update"):
		field, label = "logo", "escudo"
	default:
		return nil
	}

	msg := rules.FileTooLargeMessage(label, 4)
	if r.ExpectsJSON() {
		res := web.JSON(map[string]any{
			"message": msg,
			"errors": map[string][]string{
				field: {msg},
			},
		})
		res.Status = http.StatusUnprocessableEntity
		return res
	}
	if r.HasSession() {
		r.Session().FlashErrors(r.Header.Get("X-Inertia-Error-Bag"), validation.Errors{
			{Field: field, Messages: []string{msg}},
		})
		return web.Back()
	}

	return nil
}

func formatInputErrorPtBR(fields validation.Errors) string {
	var messages []string
	for _, field := range fields {
		messages = append(messages, field.Messages...)
	}

	switch len(messages) {
	case 0:
		return rules.InvalidDataMessage
	case 1:
		return messages[0]
	case 2:
		return messages[0] + " (e mais 1 erro)"
	default:
		return fmt.Sprintf("%s (e mais %d erros)", messages[0], len(messages)-1)
	}
}

func finishError(r *web.Request, res *web.Response, err error) *web.Response {
	if errors.Is(err, middleware.ErrCSRFTokenMismatch) && r.Header.Get("X-Inertia") != "" {
		return web.Back().
			WithStatus(http.StatusSeeOther).
			With("status", rules.SessionExpiredMessage)
	}

	return res
}

func share(r *web.Request) (inertia.Props, error) {
	user := models.CurrentUser(r)
	theme := support.ResolveTeamTheme(user)

	var flashSuccess any
	if msg, ok := r.Session().Value[string]("success"); ok && msg != "" {
		flashSuccess = msg
	}

	var team any
	if user != nil {
		team = map[string]any{
			"id":              user.ID,
			"name":            user.Name,
			"logo_url":        user.LogoURL(r),
			"primary_color":   theme.Primary,
			"secondary_color": theme.Secondary,
			"primary_text":    theme.PrimaryText,
		}
	}

	return inertia.Props{
		"name":        config.From(r).App.Name,
		"canRegister": services.From(r).RegistrationEnabled,
		"auth": map[string]any{
			"user": models.PresentUser(r, user),
		},
		"flash": map[string]any{
			"success": flashSuccess,
		},
		"team":   team,
		"status": r.Session().Get("status"),
	}, nil
}
