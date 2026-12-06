package registrations

import (
	"slices"

	"go.laravel.com/auth"
	"go.laravel.com/hash"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
	"app/rules"
	"app/support"
)

type Register struct {
	Name     string `json:"name"`
	Email    string `json:"email" transform:"lowercase"`
	Password string `json:"password"`
}

func (f *Register) Rules() validation.Rules {
	passwordRules := slices.Concat(
		[]validation.Rule{rules.Required()},
		rules.PasswordRules(),
		[]validation.Rule{rules.Confirmed()},
	)

	return validation.For(f,
		rule.Field(&f.Name, rules.Required(), rules.Max(255)).Label("nome do time"),
		rule.Field(&f.Email, rule.Bail, rules.Required(), rules.Email(), rules.Max(255), rules.Unique[models.User]()).Label("e-mail"),
		rule.Field(&f.Password, passwordRules...).Label("senha"),
	)
}

func Create(r *web.Request) *web.Response {
	return inertia.Render("auth/Register")
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[Register]()
	if err != nil {
		return web.Fail(err)
	}

	hashed, err := hash.Make(r, form.Password)
	if err != nil {
		return web.Fail(err)
	}

	user := models.User{
		Name:           form.Name,
		Email:          form.Email,
		Password:       hashed,
		PrimaryColor:   support.DefaultPrimary,
		SecondaryColor: support.DefaultSecondary,
	}
	if err := model.Create(r, &user); err != nil {
		return web.Fail(err)
	}

	if err := auth.Login(r, &user, false); err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("dashboard")
}
