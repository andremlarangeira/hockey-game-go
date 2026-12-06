package seeders

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"

	"go.laravel.com/config"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/event"
	"go.laravel.com/hash"
	"go.laravel.com/model"
	"go.laravel.com/numeric"

	"app/models"
	"app/services"
)

const demoEmail = "demo@naquadra.test"

// ErrDemoSeederDisabledInProduction is returned when the demo seeder runs in
// production without DEMO_SEED_ALLOW=true.
var ErrDemoSeederDisabledInProduction = errors.New("seeders: demo seeder is disabled in production (set DEMO_SEED_ALLOW=true to override)")

type demoOutputKey struct{}

// WithDemoOutput overrides where the demo seeder writes the generated demo
// password when APP_ENV=local.
func WithDemoOutput(ctx context.Context, w io.Writer) context.Context {
	return context.WithValue(ctx, demoOutputKey{}, w)
}

func demoOutputFrom(ctx context.Context) io.Writer {
	if w, ok := ctx.Value(demoOutputKey{}).(io.Writer); ok && w != nil {
		return w
	}
	return os.Stdout
}

// RunDemo runs the demo seeder directly (used by tests that inspect returned errors or output).
func RunDemo(ctx context.Context) error {
	return demo(ctx)
}

type demoPlayerSeed struct {
	name    string
	jersey  int
	level   string
	present bool
}

var demoPlayers = []demoPlayerSeed{
	{name: "André Silva", jersey: 10, level: "5.0", present: true},
	{name: "Bruno Costa", jersey: 7, level: "4.5", present: true},
	{name: "Carlos Rocha", jersey: 23, level: "4.0", present: true},
	{name: "Diego Martins", jersey: 91, level: "4.5", present: true},
	{name: "Eduardo Lima", jersey: 3, level: "3.0", present: true},
	{name: "Fábio Nunes", jersey: 18, level: "3.5", present: true},
	{name: "Gustavo Alves", jersey: 27, level: "4.0", present: true},
	{name: "Henrique Dias", jersey: 88, level: "2.5", present: true},
	{name: "Igor Santos", jersey: 14, level: "3.5", present: true},
	{name: "João Pedro", jersey: 5, level: "2.5", present: true},
	{name: "Kleber Souza", jersey: 44, level: "2.0", present: true},
	{name: "Lucas Ferreira", jersey: 9, level: "4.0", present: true},
	{name: "Marcos Vinícius", jersey: 31, level: "1.5", present: true},
	{name: "Nicolas Barros", jersey: 77, level: "3.0", present: false},
	{name: "Otávio Ribeiro", jersey: 12, level: "2.5", present: true},
	{name: "Paulo César", jersey: 1, level: "3.5", present: false},
}

func randomDemoPassword() (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate demo password: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func demo(ctx context.Context) error {
	cfg := config.From(ctx)
	demoCfg := services.From(ctx).DemoSeed

	if cfg.App.Env == config.Production && !demoCfg.Allow {
		return ErrDemoSeederDisabledInProduction
	}

	password := demoCfg.Password
	generated := false
	if password == "" {
		var err error
		password, err = randomDemoPassword()
		if err != nil {
			return err
		}
		generated = true
	}

	muted := event.Muted(ctx)

	passwordHash, err := hash.Make(muted, password)
	if err != nil {
		return err
	}

	team, created, err := model.FirstOrCreate[models.User](muted,
		db.Values{"email": demoEmail},
		db.Values{
			"name":              "Hockey da Vila",
			"password":          passwordHash,
			"email_verified_at": date.Now(muted),
			"primary_color":     "#166534",
			"secondary_color":   "#f59e0b",
		},
	)
	if err != nil {
		return err
	}

	if created && generated && cfg.App.Env == config.Local {
		fmt.Fprintf(demoOutputFrom(ctx), "Demo user created: email=%s password=%s\n", demoEmail, password)
	}

	for _, p := range demoPlayers {
		exists, err := model.Query[models.Player]().
			WhereEq("user_id", team.ID).
			WhereEq("jersey_number", p.jersey).
			Exists(muted)
		if err != nil {
			return err
		}
		if exists {
			continue
		}

		player := models.NewPlayer(p.name, p.jersey, numeric.MustParse(p.level))
		player.UserID = team.ID
		player.Present = p.present
		if err := model.Create(muted, &player); err != nil {
			return err
		}
	}

	return nil
}
