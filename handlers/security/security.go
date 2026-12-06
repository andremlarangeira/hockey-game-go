package security

import (
	"slices"

	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/rules"
)

type UpdatePassword struct {
	CurrentPassword string `json:"current_password"`
	Password        string `json:"password"`
}

func (f *UpdatePassword) Rules() validation.Rules {
	passwordRules := slices.Concat(
		[]validation.Rule{rules.Required()},
		rules.PasswordRules(),
		[]validation.Rule{rules.Confirmed()},
	)

	return validation.For(f,
		rule.Field(&f.CurrentPassword, rules.Required(), rules.CurrentPassword()).Label("senha atual"),
		rule.Field(&f.Password, passwordRules...).Label("nova senha"),
	)
}

func Edit(r *web.Request) *web.Response {
	return inertia.Render("settings/Security")
}

func Update(r *web.Request) *web.Response {
	form, err := r.Validate[UpdatePassword]()
	if err != nil {
		return web.Fail(err)
	}

	if err := auth.UpdatePassword(r, form.Password); err != nil {
		return web.Fail(err)
	}

	return web.Back().With("success", rules.PasswordUpdatedMessage)
}
