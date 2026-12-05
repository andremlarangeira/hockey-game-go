package shell

import (
	"go.laravel.com/inertia"
	"go.laravel.com/web"
)

func Home(r *web.Request) *web.Response {
	return renderLoginShell()
}

func Login(r *web.Request) *web.Response {
	return renderLoginShell()
}

func renderLoginShell() *web.Response {
	return inertia.Render("auth/Login", inertia.Props{
		"status":           "",
		"canResetPassword": false,
		"canRegister":      false,
	})
}
