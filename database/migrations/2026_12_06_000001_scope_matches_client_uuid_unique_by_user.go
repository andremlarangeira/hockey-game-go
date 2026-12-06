package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func scopeMatchesClientUUIDUniqueByUser(ctx context.Context) error {
	return schema.Alter(ctx, "matches", func(table *schema.Blueprint) {
		table.DropUnique("matches_client_uuid_unique")
		table.Unique("user_id", "client_uuid").Name("matches_user_id_client_uuid_unique")
	})
}
