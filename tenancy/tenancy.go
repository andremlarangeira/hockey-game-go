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
	"go.laravel.com/pagination"
	"go.laravel.com/web"

	"app/models"
)

// ErrColumnNotAllowed is returned by Update when values includes a column outside
// the model's UpdatableColumns allowlist (such as id, created_at, or unknown columns).
var ErrColumnNotAllowed = errors.New("tenancy: column is not allowed in update")

// ErrCrossTenantReference is returned by Create and Update when a foreign key column
// declared in TenantRefs points to a missing, soft-deleted, or other-tenant record.
var ErrCrossTenantReference = errors.New("tenancy: foreign key references missing or cross-tenant record")

// ErrImmutableModel is returned when attempting to update or delete an insert-only model.
var ErrImmutableModel = errors.New("tenancy: model is insert-only and cannot be modified or deleted")

// InsertOnly is implemented by append-only models (such as championship_audit_logs)
// that must never be updated or deleted through tenancy.
type InsertOnly interface {
	IsInsertOnly() bool
}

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

// Filter is a read-only predicate builder passed to Query, QueryWithTrashed, and
// UpdateWhere callbacks. It exposes only Where*/OrWhere* predicate methods and
// intentionally omits all mutation, raw SQL, and execution methods (as well as any
// access to the underlying *model.Builder). Nested WhereGroup and OrWhereGroup
// callbacks also receive *Filter[T].
type Filter[T any] struct {
	b *model.Builder[T]
}

func (f *Filter[T]) Where(column, operator string, value any) *Filter[T] {
	return &Filter[T]{b: f.b.Where(column, operator, value)}
}

func (f *Filter[T]) WhereEq(column string, value any) *Filter[T] {
	return &Filter[T]{b: f.b.WhereEq(column, value)}
}

func (f *Filter[T]) WhereNe(column string, value any) *Filter[T] {
	return &Filter[T]{b: f.b.WhereNe(column, value)}
}

func (f *Filter[T]) WhereGt(column string, value any) *Filter[T] {
	return &Filter[T]{b: f.b.WhereGt(column, value)}
}

func (f *Filter[T]) WhereGe(column string, value any) *Filter[T] {
	return &Filter[T]{b: f.b.WhereGe(column, value)}
}

func (f *Filter[T]) WhereLt(column string, value any) *Filter[T] {
	return &Filter[T]{b: f.b.WhereLt(column, value)}
}

func (f *Filter[T]) WhereLe(column string, value any) *Filter[T] {
	return &Filter[T]{b: f.b.WhereLe(column, value)}
}

func (f *Filter[T]) WhereIn(column string, values any) *Filter[T] {
	return &Filter[T]{b: f.b.WhereIn(column, values)}
}

func (f *Filter[T]) WhereNotIn(column string, values any) *Filter[T] {
	return &Filter[T]{b: f.b.WhereNotIn(column, values)}
}

func (f *Filter[T]) WhereNull(column string) *Filter[T] {
	return &Filter[T]{b: f.b.WhereNull(column)}
}

func (f *Filter[T]) WhereNotNull(column string) *Filter[T] {
	return &Filter[T]{b: f.b.WhereNotNull(column)}
}

func (f *Filter[T]) WhereBetween(column string, low, high any) *Filter[T] {
	return &Filter[T]{b: f.b.WhereBetween(column, low, high)}
}

func (f *Filter[T]) WhereLike(column, pattern string, caseSensitive bool) *Filter[T] {
	return &Filter[T]{b: f.b.WhereLike(column, pattern, caseSensitive)}
}

func (f *Filter[T]) WhereNotLike(column, pattern string, caseSensitive bool) *Filter[T] {
	return &Filter[T]{b: f.b.WhereNotLike(column, pattern, caseSensitive)}
}

func (f *Filter[T]) WhereGroup(group func(*Filter[T]) *Filter[T]) *Filter[T] {
	if group == nil {
		return f
	}
	return &Filter[T]{b: f.b.WhereGroup(func(sub *model.Builder[T]) *model.Builder[T] {
		if built := group(&Filter[T]{b: sub}); built != nil && built.b != nil {
			return built.b
		}
		return sub
	})}
}

func (f *Filter[T]) OrWhere(column, operator string, value any) *Filter[T] {
	return &Filter[T]{b: f.b.OrWhere(column, operator, value)}
}

func (f *Filter[T]) OrWhereEq(column string, value any) *Filter[T] {
	return &Filter[T]{b: f.b.OrWhereEq(column, value)}
}

func (f *Filter[T]) OrWhereNe(column string, value any) *Filter[T] {
	return &Filter[T]{b: f.b.OrWhereNe(column, value)}
}

func (f *Filter[T]) OrWhereGt(column string, value any) *Filter[T] {
	return &Filter[T]{b: f.b.OrWhereGt(column, value)}
}

func (f *Filter[T]) OrWhereGe(column string, value any) *Filter[T] {
	return &Filter[T]{b: f.b.OrWhereGe(column, value)}
}

func (f *Filter[T]) OrWhereLt(column string, value any) *Filter[T] {
	return &Filter[T]{b: f.b.OrWhereLt(column, value)}
}

func (f *Filter[T]) OrWhereLe(column string, value any) *Filter[T] {
	return &Filter[T]{b: f.b.OrWhereLe(column, value)}
}

func (f *Filter[T]) OrWhereLike(column, pattern string, caseSensitive bool) *Filter[T] {
	return &Filter[T]{b: f.b.OrWhereLike(column, pattern, caseSensitive)}
}

func (f *Filter[T]) OrWhereNotLike(column, pattern string, caseSensitive bool) *Filter[T] {
	return &Filter[T]{b: f.b.OrWhereNotLike(column, pattern, caseSensitive)}
}

func (f *Filter[T]) OrWhereGroup(group func(*Filter[T]) *Filter[T]) *Filter[T] {
	if group == nil {
		return f
	}
	return &Filter[T]{b: f.b.OrWhereGroup(func(sub *model.Builder[T]) *model.Builder[T] {
		if built := group(&Filter[T]{b: sub}); built != nil && built.b != nil {
			return built.b
		}
		return sub
	})}
}

// Reader is a read-only tenant-scoped query wrapper returned by Query and
// QueryWithTrashed. It intentionally omits all mutation methods (Update, Delete,
// Upsert, Increment, Decrement) and post-scope filter methods (Where*, OrWhere*,
// Raw*) so additional filters can only enter via the build callback inside WhereGroup.
type Reader[T any] struct {
	b    *model.Builder[T]
	cols []string
}

// Select restricts the columns loaded by Get, First, or Paginate.
func (r *Reader[T]) Select(columns ...string) *Reader[T] {
	return &Reader[T]{b: r.b, cols: slices.Clone(columns)}
}

// OrderBy orders matching records ascending by column.
func (r *Reader[T]) OrderBy(column string) *Reader[T] {
	return &Reader[T]{b: r.b.OrderBy(column), cols: slices.Clone(r.cols)}
}

// OrderByDesc orders matching records descending by column.
func (r *Reader[T]) OrderByDesc(column string) *Reader[T] {
	return &Reader[T]{b: r.b.OrderByDesc(column), cols: slices.Clone(r.cols)}
}

// Limit caps the maximum number of returned records.
func (r *Reader[T]) Limit(n int) *Reader[T] {
	return &Reader[T]{b: r.b.Limit(n), cols: slices.Clone(r.cols)}
}

// Offset skips the first n matching records.
func (r *Reader[T]) Offset(n int) *Reader[T] {
	return &Reader[T]{b: r.b.Offset(n), cols: slices.Clone(r.cols)}
}

// With eager-loads the named relationships.
func (r *Reader[T]) With(relations ...string) *Reader[T] {
	return &Reader[T]{b: r.b.With(relations...), cols: slices.Clone(r.cols)}
}

// WithCount attaches relationship counts without loading related rows.
func (r *Reader[T]) WithCount(relations ...string) *Reader[T] {
	return &Reader[T]{b: r.b.WithCount(relations...), cols: slices.Clone(r.cols)}
}

// Get executes the read-only query and returns all matching records.
func (r *Reader[T]) Get(ctx context.Context) ([]T, error) {
	if len(r.cols) > 0 {
		return r.b.Select(r.cols...).Get[T](ctx)
	}
	return r.b.Get(ctx)
}

// First executes the read-only query and returns the first matching record.
func (r *Reader[T]) First(ctx context.Context) (T, error) {
	if len(r.cols) > 0 {
		return r.b.Select(r.cols...).First[T](ctx)
	}
	return r.b.First(ctx)
}

// Count returns the number of matching tenant records.
func (r *Reader[T]) Count(ctx context.Context) (int, error) {
	return r.b.Count(ctx)
}

// Exists reports whether at least one matching tenant record exists.
func (r *Reader[T]) Exists(ctx context.Context) (bool, error) {
	return r.b.Exists(ctx)
}

// Paginate executes a paginated read-only query returning at most page.Size rows.
func (r *Reader[T]) Paginate(ctx context.Context, page pagination.Page) (*pagination.Paginator[T], error) {
	if len(r.cols) > 0 {
		return r.b.Select(r.cols...).Paginate[T](ctx, page)
	}
	return r.b.Paginate(ctx, page)
}

// Owned restricts a Filter predicate to records belonging to userID.
func Owned[T any](userID int64) func(*Filter[T]) *Filter[T] {
	return func(q *Filter[T]) *Filter[T] {
		return q.WhereEq("user_id", userID)
	}
}

func ownedBuilder[T any](userID int64) func(*model.Builder[T]) *model.Builder[T] {
	return func(q *model.Builder[T]) *model.Builder[T] {
		return q.WhereEq("user_id", userID)
	}
}

// ActivePlayers filters out archived players for tenancy.Query / tenancy.UpdateWhere.
func ActivePlayers(q *Filter[models.Player]) *Filter[models.Player] {
	return q.WhereNull("archived_at")
}

// ArchivedPlayers selects archived players for tenancy.Query / tenancy.UpdateWhere.
func ArchivedPlayers(q *Filter[models.Player]) *Filter[models.Player] {
	return q.WhereNotNull("archived_at")
}

// currentUser returns the authenticated user or nil without panicking when ctx has no auth guard.
func currentUser(ctx context.Context) *models.User {
	if auth.ID(ctx) == "" {
		return nil
	}
	return models.CurrentUser(ctx)
}

func isInsertOnly[T any]() bool {
	var zero T
	if io, ok := any(zero).(InsertOnly); ok && io.IsInsertOnly() {
		return true
	}
	if io, ok := any(&zero).(InsertOnly); ok && io.IsInsertOnly() {
		return true
	}
	return false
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

// Query returns a read-only model query scoped to the authenticated user in ctx
// and, when T implements SoftDeletes, automatically excludes soft-deleted rows.
// Caller-supplied conditions in build are wrapped in WhereGroup before applying
// user_id and soft-delete filters with AND at the outer level, so Or* predicates
// cannot leak other tenants or deleted rows.
func Query[T any](ctx context.Context, build func(*Filter[T]) *Filter[T]) *Reader[T] {
	return &Reader[T]{b: applySoftDeleteScope[T](queryBuilderWithTrashed[T](ctx, build))}
}

// QueryWithTrashed returns a read-only model query scoped to the authenticated user
// in ctx including soft-deleted rows. Caller-supplied conditions in build are wrapped
// in WhereGroup before applying user_id with AND.
func QueryWithTrashed[T any](ctx context.Context, build func(*Filter[T]) *Filter[T]) *Reader[T] {
	return &Reader[T]{b: queryBuilderWithTrashed[T](ctx, build)}
}

func queryBuilderWithTrashed[T any](ctx context.Context, build func(*Filter[T]) *Filter[T]) *model.Builder[T] {
	var userID int64
	if user := currentUser(ctx); user != nil {
		userID = user.ID
	}

	q := model.Query[T]()
	if build != nil {
		q = q.WhereGroup(func(sub *model.Builder[T]) *model.Builder[T] {
			if built := build(&Filter[T]{b: sub}); built != nil && built.b != nil {
				return built.b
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

	return applySoftDeleteScope[T](model.Query[T]().Scope(ownedBuilder[T](user.ID))).FromRoute(r, param)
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

	return applySoftDeleteScope[T](model.Query[T]().Scope(ownedBuilder[T](user.ID))).Find(ctx, id)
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
	return UpdateWhere[T](ctx, func(q *Filter[T]) *Filter[T] {
		return q.WhereEq("id", id)
	}, values)
}

// UpdateWhere updates records matching build within the authenticated user's scope,
// wrapping build in WhereGroup before applying user_id and soft-delete filters at
// the outer level, enforcing UpdatableColumns and TenantRefs.
func UpdateWhere[T Updatable](ctx context.Context, build func(*Filter[T]) *Filter[T], values db.Values) (int64, error) {
	user := currentUser(ctx)
	if user == nil {
		return 0, auth.ErrUnauthenticated
	}

	safe, err := filterUpdatableValues[T](values)
	if err != nil {
		return 0, err
	}
	if len(safe) == 0 {
		return 0, nil
	}

	runUpdate := func(runCtx context.Context) (int64, error) {
		q := model.Query[T]()
		if build != nil {
			q = q.WhereGroup(func(sub *model.Builder[T]) *model.Builder[T] {
				if built := build(&Filter[T]{b: sub}); built != nil && built.b != nil {
					return built.b
				}
				return sub
			})
		}
		q = applySoftDeleteScope[T](q.WhereEq("user_id", user.ID))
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

func filterUpdatableValues[T Updatable](values db.Values) (db.Values, error) {
	if isInsertOnly[T]() {
		return nil, ErrImmutableModel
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
			return nil, fmt.Errorf("%w: %s", ErrColumnNotAllowed, col)
		}
		safe[col] = val
	}

	return safe, nil
}

// UpdateCurrentUser updates only the allowed team-profile columns of the
// authenticated user in ctx, rejecting sensitive columns with ErrColumnNotAllowed.
func UpdateCurrentUser(ctx context.Context, values db.Values) error {
	user := currentUser(ctx)
	if user == nil {
		return auth.ErrUnauthenticated
	}

	safe := make(db.Values, len(values))
	for col, val := range values {
		switch col {
		case "name", "email", "primary_color", "secondary_color", "logo_path":
			safe[col] = val
		default:
			return fmt.Errorf("%w: %s", ErrColumnNotAllowed, col)
		}
	}
	if len(safe) == 0 {
		return nil
	}

	_, err := model.Query[models.User]().WhereEq("id", user.ID).Update(ctx, safe)
	return err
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
	if isInsertOnly[T]() {
		return 0, ErrImmutableModel
	}

	if col, ok := softDeleteColumn[T](); ok {
		return model.Query[T]().
			Scope(ownedBuilder[T](user.ID)).
			WhereEq("id", id).
			WhereNull(col).
			Update(ctx, db.Values{col: date.Now(ctx)})
	}

	return model.Query[T]().Scope(ownedBuilder[T](user.ID)).WhereEq("id", id).Delete(ctx)
}

// SoftDelete is an explicit alias for Delete on models implementing SoftDeletes.
func SoftDelete[T SoftDeletes](ctx context.Context, id int64) (int64, error) {
	return Delete[T](ctx, id)
}

// DeleteWhere deletes records matching build within the authenticated user's scope,
// wrapping build in WhereGroup before applying user_id at the outer level.
// When T implements SoftDeletes, DeleteWhere sets the soft-delete column to
// date.Now(ctx) only on non-deleted rows (never hard-deleting SoftDeletes models).
func DeleteWhere[T any](ctx context.Context, build func(*Filter[T]) *Filter[T]) (int64, error) {
	user := currentUser(ctx)
	if user == nil {
		return 0, auth.ErrUnauthenticated
	}
	if isInsertOnly[T]() {
		return 0, ErrImmutableModel
	}

	q := model.Query[T]()
	if build != nil {
		q = q.WhereGroup(func(sub *model.Builder[T]) *model.Builder[T] {
			if built := build(&Filter[T]{b: sub}); built != nil && built.b != nil {
				return built.b
			}
			return sub
		})
	}
	q = q.WhereEq("user_id", user.ID)

	if col, ok := softDeleteColumn[T](); ok {
		return q.WhereNull(col).Update(ctx, db.Values{col: date.Now(ctx)})
	}

	return q.Delete(ctx)
}

// HasForeignIDs reports whether any id in ids exists in T's table belonging to
// a different tenant (user_id != authenticated user). Archived/soft-deleted records
// owned by another tenant are intentionally still flagged as foreign.
func HasForeignIDs[T any](ctx context.Context, ids []int64) (bool, error) {
	user := currentUser(ctx)
	if user == nil {
		return false, auth.ErrUnauthenticated
	}
	if len(ids) == 0 {
		return false, nil
	}

	seen := make(map[int64]struct{}, len(ids))
	unique := make([]int64, 0, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	if len(unique) == 0 {
		return false, nil
	}

	return model.Query[T]().
		WhereIn("id", unique).
		WhereNe("user_id", user.ID).
		Exists(ctx)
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
		Scope(ownedBuilder[T](user.ID)).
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
