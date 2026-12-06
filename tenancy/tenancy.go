package tenancy

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"

	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
)

// ErrColumnNotAllowed is returned by Update when values includes a column outside
// the model's UpdatableColumns allowlist (such as id, created_at, or unknown columns).
var ErrColumnNotAllowed = errors.New("tenancy: column is not allowed in update")

// ErrCrossTenantReference is returned by Create and Update when a foreign key column
// declared in TenantRefs points to a missing, soft-deleted, or other-tenant record.
var ErrCrossTenantReference = errors.New("tenancy: foreign key references missing or cross-tenant record")

// OwnedResource is implemented by tenant-scoped models whose user_id must always
// be enforced by the authenticated user rather than request input.
type OwnedResource interface {
	SetUserID(userID int64)
}

// Updatable is implemented by tenant-scoped models to declare the mutable columns
// that tenancy.Update may write. It must never include id, created_at, user_id,
// updated_at, soft-delete columns, public token fields, or actor_user_id.
type Updatable interface {
	UpdatableColumns() []string
}

// SoftDeletes is implemented by tenant-scoped models whose records are soft-deleted
// instead of physically removed. Hard delete for SoftDeletes models is intentionally
// not exposed by tenancy; any future administrative purge must go through a dedicated,
// audited path.
type SoftDeletes interface {
	SoftDeleteColumn() string
}

// TenantRefs is implemented by tenant-owned models that reference other tenant-owned
// tables via foreign key columns (mapping column_name -> referenced_table_name).
type TenantRefs interface {
	TenantRefs() map[string]string
}

// ActorStamped is implemented by models whose actor_user_id must always be forced
// to the authenticated user during tenancy.Create.
type ActorStamped interface {
	SetActorUserID(userID int64)
}

// softDeleteTables maps soft-deletable table names to their soft-delete column.
// Referencing a soft-deleted row in one of these tables is rejected with ErrCrossTenantReference.
var softDeleteTables = map[string]string{
	"championship_game_events": "deleted_at",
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

func softDeleteColumn[T any]() (string, bool) {
	var zero T
	if sd, ok := any(zero).(SoftDeletes); ok {
		if col := sd.SoftDeleteColumn(); col != "" {
			return col, true
		}
	}
	if sd, ok := any(&zero).(SoftDeletes); ok {
		if col := sd.SoftDeleteColumn(); col != "" {
			return col, true
		}
	}
	return "", false
}

func applySoftDeleteScope[T any](q *model.Builder[T]) *model.Builder[T] {
	if col, ok := softDeleteColumn[T](); ok {
		return q.WhereNull(col)
	}
	return q
}

func tenantRefsFor[T any]() map[string]string {
	var zero T
	if tr, ok := any(zero).(TenantRefs); ok {
		return tr.TenantRefs()
	}
	if tr, ok := any(&zero).(TenantRefs); ok {
		return tr.TenantRefs()
	}
	return nil
}

// Query returns a model query scoped to the authenticated user in ctx and, when T
// implements SoftDeletes, automatically excludes soft-deleted rows.
// Caller-supplied conditions in build are wrapped in WhereGroup before applying
// user_id and soft-delete filters with AND at the outer level, so Or* predicates
// cannot leak other tenants or deleted rows.
func Query[T any](ctx context.Context, build func(*model.Builder[T]) *model.Builder[T]) *model.Builder[T] {
	return applySoftDeleteScope[T](QueryWithTrashed[T](ctx, build))
}

// QueryWithTrashed returns a model query scoped to the authenticated user in ctx
// including soft-deleted rows. Caller-supplied conditions in build are wrapped in
// WhereGroup before applying user_id with AND.
func QueryWithTrashed[T any](ctx context.Context, build func(*model.Builder[T]) *model.Builder[T]) *model.Builder[T] {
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

// Find resolves a route-bound model belonging to the authenticated user (and not
// soft-deleted if T implements SoftDeletes), returning *db.NotFoundError (HTTP 404)
// when the record is missing, soft-deleted, or belongs to another user.
func Find[T any](r *web.Request, param string) (T, error) {
	user := currentUser(r)
	if user == nil {
		var zero T
		return zero, auth.ErrUnauthenticated
	}

	return applySoftDeleteScope[T](model.Query[T]().Scope(Owned[T](user.ID))).FromRoute(r, param)
}

// FindByID resolves a model by ID scoped to the authenticated user (and not
// soft-deleted if T implements SoftDeletes), returning *db.NotFoundError (HTTP 404)
// when the record is missing, soft-deleted, or belongs to another user.
func FindByID[T any](ctx context.Context, id int64) (T, error) {
	user := currentUser(ctx)
	if user == nil {
		var zero T
		return zero, auth.ErrUnauthenticated
	}

	return applySoftDeleteScope[T](model.Query[T]().Scope(Owned[T](user.ID))).Find(ctx, id)
}

// Create stamps user_id (and actor_user_id when ActorStamped) from the authenticated
// user, verifies any TenantRefs foreign keys belong to the same tenant (and are not
// soft-deleted), and inserts the record.
func Create[T any, PT interface {
	*T
	OwnedResource
}](ctx context.Context, record PT) error {
	user := currentUser(ctx)
	if user == nil {
		return auth.ErrUnauthenticated
	}

	record.SetUserID(user.ID)
	if stamped, ok := any(record).(ActorStamped); ok {
		stamped.SetActorUserID(user.ID)
	}

	refs := tenantRefsFor[T]()
	if len(refs) == 0 {
		return model.Create(ctx, record)
	}

	return db.Transaction(ctx, func(txCtx context.Context) error {
		if err := verifyStructTenantRefs[T](txCtx, user.ID, (*T)(record), refs); err != nil {
			return err
		}
		return model.Create(txCtx, record)
	})
}

// Update updates a record by id within the authenticated user's scope,
// enforcing the model's UpdatableColumns allowlist and verifying any TenantRefs
// foreign keys in values belong to the same tenant (and are not soft-deleted).
// Any user_id override is silently discarded; id, created_at, updated_at,
// soft-delete columns, and unlisted columns return ErrColumnNotAllowed.
// For SoftDeletes models, soft-deleted rows are ignored (0 rows affected).
func Update[T Updatable](ctx context.Context, id int64, values db.Values) (int64, error) {
	user := currentUser(ctx)
	if user == nil {
		return 0, auth.ErrUnauthenticated
	}

	sdCol, hasSD := softDeleteColumn[T]()

	var zero T
	allowed := make(map[string]struct{}, len(zero.UpdatableColumns()))
	for _, col := range zero.UpdatableColumns() {
		switch col {
		case "id", "created_at", "user_id", "updated_at":
			continue
		default:
			if hasSD && col == sdCol {
				continue
			}
			allowed[col] = struct{}{}
		}
	}

	safe := make(db.Values, len(values))
	for col, val := range values {
		if col == "user_id" {
			continue
		}
		if _, ok := allowed[col]; !ok {
			return 0, fmt.Errorf("%w: %s", ErrColumnNotAllowed, col)
		}
		safe[col] = val
	}

	if len(safe) == 0 {
		return 0, nil
	}

	runUpdate := func(runCtx context.Context) (int64, error) {
		q := applySoftDeleteScope[T](model.Query[T]().Scope(Owned[T](user.ID)).WhereEq("id", id))
		return q.Update(runCtx, safe)
	}

	refs := tenantRefsFor[T]()
	if !hasMatchingRefKey(safe, refs) {
		return runUpdate(ctx)
	}

	return db.TransactionValue(ctx, func(txCtx context.Context) (int64, error) {
		if err := verifyValuesTenantRefs(txCtx, user.ID, safe, refs); err != nil {
			return 0, err
		}
		return runUpdate(txCtx)
	})
}

// Delete deletes a record by id within the authenticated user's scope.
// When T implements SoftDeletes, Delete sets the soft-delete column to date.Now(ctx)
// only if it is currently NULL (already deleted rows affect 0 rows). Hard delete for
// SoftDeletes models is not exposed by tenancy.
func Delete[T any](ctx context.Context, id int64) (int64, error) {
	user := currentUser(ctx)
	if user == nil {
		return 0, auth.ErrUnauthenticated
	}

	if col, ok := softDeleteColumn[T](); ok {
		return model.Query[T]().
			Scope(Owned[T](user.ID)).
			WhereEq("id", id).
			WhereNull(col).
			Update(ctx, db.Values{col: date.Now(ctx)})
	}

	return model.Query[T]().Scope(Owned[T](user.ID)).WhereEq("id", id).Delete(ctx)
}

// SoftDelete is an explicit alias for Delete on models implementing SoftDeletes.
func SoftDelete[T SoftDeletes](ctx context.Context, id int64) (int64, error) {
	return Delete[T](ctx, id)
}

// Restore clears the soft-delete column for a soft-deleted record owned by the
// authenticated user. Returns 0 if the record does not exist, belongs to another
// tenant, or is not currently soft-deleted.
func Restore[T SoftDeletes](ctx context.Context, id int64) (int64, error) {
	user := currentUser(ctx)
	if user == nil {
		return 0, auth.ErrUnauthenticated
	}

	var zero T
	col := zero.SoftDeleteColumn()
	if col == "" {
		return 0, fmt.Errorf("tenancy: empty SoftDeleteColumn on %T", zero)
	}

	return model.Query[T]().
		Scope(Owned[T](user.ID)).
		WhereEq("id", id).
		WhereNotNull(col).
		Update(ctx, db.Values{col: nil})
}

func hasMatchingRefKey(values db.Values, refs map[string]string) bool {
	if len(refs) == 0 {
		return false
	}
	for col := range refs {
		if _, ok := values[col]; ok {
			return true
		}
	}
	return false
}

func verifyStructTenantRefs[T any](ctx context.Context, userID int64, record *T, refs map[string]string) error {
	fields := db.Fields(reflect.TypeFor[T]())
	colIndex := make(map[string][]int, len(fields))
	for _, f := range fields {
		colIndex[f.Column] = f.Index
	}

	rv := reflect.ValueOf(record).Elem()
	for _, col := range slices.Sorted(maps.Keys(refs)) {
		idx, ok := colIndex[col]
		if !ok {
			return fmt.Errorf("%w: column %q not mapped on %T", ErrCrossTenantReference, col, *record)
		}
		rawVal := rv.FieldByIndex(idx).Interface()
		refID, present, err := extractRefID(rawVal)
		if err != nil {
			return err
		}
		if !present {
			continue
		}
		if err := verifyTenantRef(ctx, userID, col, refs[col], refID); err != nil {
			return err
		}
	}

	return nil
}

func verifyValuesTenantRefs(ctx context.Context, userID int64, values db.Values, refs map[string]string) error {
	for _, col := range slices.Sorted(maps.Keys(refs)) {
		rawVal, ok := values[col]
		if !ok {
			continue
		}
		refID, present, err := extractRefID(rawVal)
		if err != nil {
			return err
		}
		if !present {
			continue
		}
		if err := verifyTenantRef(ctx, userID, col, refs[col], refID); err != nil {
			return err
		}
	}

	return nil
}

func verifyTenantRef(ctx context.Context, userID int64, column, targetTable string, refID int64) error {
	if refID <= 0 {
		return fmt.Errorf("%w: %s -> %s(%d)", ErrCrossTenantReference, column, targetTable, refID)
	}

	q := db.Table(targetTable).
		WhereEq("id", refID).
		WhereEq("user_id", userID)
	if sdCol, ok := softDeleteTables[targetTable]; ok {
		q = q.WhereNull(sdCol)
	}

	exists, err := q.Exists(ctx)
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("%w: %s -> %s(%d)", ErrCrossTenantReference, column, targetTable, refID)
	}

	return nil
}

func extractRefID(val any) (int64, bool, error) {
	if val == nil {
		return 0, false, nil
	}

	if opt, ok := val.(interface{ OptionalValue() (any, bool) }); ok {
		rv := reflect.ValueOf(val)
		if rv.Kind() == reflect.Pointer && rv.IsNil() {
			return 0, false, nil
		}
		inner, present := opt.OptionalValue()
		if !present {
			return 0, false, nil
		}
		return extractRefID(inner)
	}

	rv := reflect.ValueOf(val)
	for rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return 0, false, nil
		}
		rv = rv.Elem()
	}

	switch rv.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return rv.Int(), true, nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		u := rv.Uint()
		if u > math.MaxInt64 {
			return 0, true, fmt.Errorf("%w: reference id overflows int64", ErrCrossTenantReference)
		}
		return int64(u), true, nil
	default:
		return 0, true, fmt.Errorf("%w: invalid reference type %T", ErrCrossTenantReference, val)
	}
}
