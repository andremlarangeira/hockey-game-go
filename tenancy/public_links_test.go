package tenancy

import (
	"context"
	"errors"
	"testing"

	"go.laravel.com/auth"
	"go.laravel.com/db"

	"app/models"
)

func TestUpdatePublicLinkColumnsRejectsUnauthenticatedAndDisallowedKeys(t *testing.T) {
	if _, err := updatePublicLinkColumns[models.Player](context.Background(), 1, db.Values{
		"public_enabled_at": nil,
	}); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("unauthenticated updatePublicLinkColumns err = %v, want auth.ErrUnauthenticated", err)
	}

	authCtx := auth.WithUser(context.Background(), &models.User{ID: 1})
	badPayloads := []db.Values{
		{"name": "Hack"},
		{"user_id": int64(2)},
		{"id": int64(99)},
		{"public_token_hash": "abc", "level": "5.0"},
	}
	for i, vals := range badPayloads {
		if _, err := updatePublicLinkColumns[models.Player](authCtx, 1, vals); !errors.Is(err, ErrColumnNotAllowed) {
			t.Fatalf("case %d: updatePublicLinkColumns err = %v, want ErrColumnNotAllowed", i, err)
		}
	}
}
