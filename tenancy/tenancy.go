package tenancy

import (
	"context"
	"maps"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
)

// OwnedResource is implemented by tenant-scoped models whose user_id must always
// be enforced by the authenticated user rather than request input.
type OwnedResource interface {
	SetUserID(userID int64)
}

// Owned restricts a model query to records belonging to userID.
func Owned[T any](userID int64) func(*model.Builder[T]) *model.Builder[T] {
	return func(q *model.Builder[T]) *model.Builder[T] {
		return q.WhereEq("user_id", userID)
	}
}

// currentUser returns the authenticated user or nil without panicking when ctx has no auth guard.
func currentUser(ctx context.Context) *models.User {
	if auth.ID(ctx) == "" {
		return nil
	}
	return models.CurrentUser(ctx)
}

// Query returns a model query scoped to the authenticated user in ctx.
// Caller-supplied conditions in build are wrapped in WhereGroup before
// applying the user_id filter with AND, so Or* predicates cannot widen the
// query to other tenants. When no user is authenticated, it forces an
// impossible user_id filter (user_id = 0) so zero rows can ever leak.
func Query[T any](ctx context.Context, build func(*model.Builder[T]) *model.Builder[T]) *model.Builder[T] {
	var userID int64
	if user := currentUser(ctx); user != nil {
		userID = user.ID
	}

	q := model.Query[T]()
	if build != nil {
		q = q.WhereGroup(func(sub *model.Builder[T]) *model.Builder[T] {
			if built := build(sub); built != nil {
				return built
			}
			return sub
		})
	}

	return q.WhereEq("user_id", userID)
}

// Find resolves a route-bound model belonging to the authenticated user,
// returning *db.NotFoundError (HTTP 404) when the record belongs to another user.
func Find[T any](r *web.Request, param string) (T, error) {
	user := currentUser(r)
	if user == nil {
		var zero T
		return zero, auth.ErrUnauthenticated
	}

	return model.Query[T]().Scope(Owned[T](user.ID)).FromRoute(r, param)
}

// FindByID resolves a model by ID scoped to the authenticated user, returning
// *db.NotFoundError (HTTP 404) when the record belongs to another user.
func FindByID[T any](ctx context.Context, id int64) (T, error) {
	user := currentUser(ctx)
	if user == nil {
		var zero T
		return zero, auth.ErrUnauthenticated
	}

	return model.Query[T]().Scope(Owned[T](user.ID)).Find(ctx, id)
}

// Create stamps user_id from the authenticated user and inserts the record.
func Create[T any, PT interface {
	*T
	OwnedResource
}](ctx context.Context, record PT) error {
	user := currentUser(ctx)
	if user == nil {
		return auth.ErrUnauthenticated
	}

	record.SetUserID(user.ID)
	return model.Create(ctx, record)
}

// Update updates a record by id within the authenticated user's scope,
// stripping any user_id override from values.
func Update[T any](ctx context.Context, id int64, values db.Values) (int64, error) {
	user := currentUser(ctx)
	if user == nil {
		return 0, auth.ErrUnauthenticated
	}

	safe := maps.Clone(values)
	delete(safe, "user_id")

	return model.Query[T]().Scope(Owned[T](user.ID)).WhereEq("id", id).Update(ctx, safe)
}

// Delete deletes a record by id within the authenticated user's scope.
func Delete[T any](ctx context.Context, id int64) (int64, error) {
	user := currentUser(ctx)
	if user == nil {
		return 0, auth.ErrUnauthenticated
	}

	return model.Query[T]().Scope(Owned[T](user.ID)).WhereEq("id", id).Delete(ctx)
}
