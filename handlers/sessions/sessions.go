package sessions

import (
	"errors"
	"maps"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/inertia"
	"go.laravel.com/rate"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
	"app/rules"
	"app/services"
)

type Login struct {
	Email    string `json:"email" transform:"lowercase"`
	Password string `json:"password"`
	Remember bool   `json:"remember"`
}

func (f *Login) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Email, rules.Required(), rules.Email()).Label("e-mail"),
		rule.Field(&f.Password, rules.Required()).Label("senha"),
	)
}

func demoAccountProp(r *web.Request) any {
	if config.From(r).App.Env != config.Local {
		return nil
	}

	demo := map[string]any{
		"email": "demo@naquadra.test",
	}
	if pw := services.From(r).DemoSeed.Password; pw != "" {
		demo["password"] = pw
	}
	return demo
}

func Create(r *web.Request) *web.Response {
	status, _ := r.Session().Value[string]("status")

	return inertia.Render("auth/Login", inertia.Props{
		"status":           status,
		"canResetPassword": false,
		"canRegister":      services.From(r).RegistrationEnabled,
		"demoAccount":      demoAccountProp(r),
	})
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[Login]()
	if err != nil {
		return web.Fail(err)
	}

	limit := rate.PerMinute(5)
	key := "login:" + form.Email + "|" + r.IP()

	if _, err := rate.Check(r, key, limit); err != nil {
		if tooMany, ok := errors.AsType[*rate.TooManyAttemptsError](err); ok {
			return tooManyLoginAttempts(r, tooMany)
		}
		return web.Fail(err)
	}

	user, err := auth.Validate[models.User](r, form.Email, form.Password)
	if err != nil {
		return web.Fail(err)
	}
	if user == nil {
		if hitErr := rate.Hit(r, key, limit); hitErr != nil {
			if tooMany, ok := errors.AsType[*rate.TooManyAttemptsError](hitErr); ok {
				return tooManyLoginAttempts(r, tooMany)
			}
			return web.Fail(hitErr)
		}

		return web.Invalid("email", rules.InvalidCredentialsMessage)
	}

	if err := auth.Login(r, user, form.Remember); err != nil {
		return web.Fail(err)
	}

	_ = rate.Clear(r, key)

	return auth.RedirectIntendedRoute("dashboard")
}

func tooManyLoginAttempts(r *web.Request, tooMany *rate.TooManyAttemptsError) *web.Response {
	seconds := max(int64((tooMany.RetryAfter+time.Second-1)/time.Second), 1)
	message := strings.ReplaceAll(rules.TooManyLoginAttempts, ":seconds", strconv.FormatInt(seconds, 10))

	var res *web.Response
	if r.ExpectsJSON() && r.Header.Get("X-Inertia") == "" {
		res = web.JSON(map[string]any{
			"message": message,
			"errors": map[string][]string{
				"email": {message},
			},
		})
	} else {
		var status string
		if r.HasSession() {
			status, _ = r.Session().Value[string]("status")
		}
		errorsProp := map[string]any{"email": message}
		if bag := r.Header.Get("X-Inertia-Error-Bag"); bag != "" {
			errorsProp = map[string]any{bag: errorsProp}
		}

		res = inertia.Render("auth/Login", inertia.Props{
			"status":           status,
			"canResetPassword": false,
			"canRegister":      services.From(r).RegistrationEnabled,
			"demoAccount":      demoAccountProp(r),
			"errors":           errorsProp,
		})
	}

	res.Status = http.StatusTooManyRequests
	maps.Copy(res.Header, tooMany.Header())
	return res
}

func Destroy(r *web.Request) *web.Response {
	if err := auth.Logout(r); err != nil {
		return web.Fail(err)
	}

	inertia.ClearHistory(r)

	return web.RedirectRoute("home")
}
