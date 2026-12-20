package feature_test

import (
	"net/http"
	"net/url"
	"regexp"
	"testing"

	"go.laravel.com/middleware"

	"app/database/factories"
	"app/rules"
	"app/tests"
)

var csrfMetaRe = regexp.MustCompile(`<meta name="csrf-token" content="([^"]+)"`)

func TestCSRFRejectsPOSTWithoutOriginOrToken(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	// Override default Sec-Fetch-Site: same-origin from webtest.New.
	client.WithHeader("Sec-Fetch-Site", "").
		WithoutRedirects().
		Post("/login", url.Values{
			"email":    {user.Email},
			"password": {"password"},
		}).
		AssertStatus(http.StatusForbidden).
		AssertHeader("X-CSRF-Error", "token-mismatch").
		AssertError(middleware.ErrCSRFTokenMismatch).
		AssertGuest()
}

func TestCSRFRejectsCrossSitePOSTWithoutToken(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	client.WithHeader("Sec-Fetch-Site", "cross-site").
		WithoutRedirects().
		Post("/login", url.Values{
			"email":    {user.Email},
			"password": {"password"},
		}).
		AssertStatus(http.StatusForbidden).
		AssertHeader("X-CSRF-Error", "token-mismatch").
		AssertError(middleware.ErrCSRFTokenMismatch).
		AssertGuest()
}

func TestCSRFAcceptsPOSTWithMetaTokenWithoutSecFetchSite(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	loginHTML := client.Get("/login").AssertOK().Body
	matches := csrfMetaRe.FindStringSubmatch(loginHTML)
	if len(matches) != 2 || matches[1] == "" {
		t.Fatal("expected <meta name=\"csrf-token\"> in /login HTML")
	}

	client.WithHeader("Sec-Fetch-Site", "").
		WithHeader("X-CSRF-TOKEN", matches[1]).
		WithoutRedirects().
		Post("/login", url.Values{
			"email":    {user.Email},
			"password": {"password"},
		}).
		AssertFound().
		AssertRedirect("/dashboard").
		AssertAuthenticatedAs(&user)
}

func TestCSRFAcceptsSameOriginHeaderWithoutToken(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	client.WithHeader("Sec-Fetch-Site", "same-origin").
		WithoutRedirects().
		Post("/login", url.Values{
			"email":    {user.Email},
			"password": {"password"},
		}).
		AssertFound().
		AssertRedirect("/dashboard").
		AssertAuthenticatedAs(&user)
}

func TestCSRFExpiredInertiaVisitRedirectsBackWith303AndStatus(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	client.From("/login").
		WithHeader("Sec-Fetch-Site", "").
		WithHeader("X-Inertia", "true").
		WithoutRedirects().
		Post("/login", url.Values{
			"email":    {user.Email},
			"password": {"password"},
		}).
		AssertStatus(http.StatusSeeOther).
		AssertRedirect("/login").
		AssertSessionHas("status", rules.SessionExpiredMessage)
}
