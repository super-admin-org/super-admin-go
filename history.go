package admin

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"math/big"
	"path"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	laravel "go.laravel.com"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/model"
	"go.laravel.com/storage"
)

// ChangeRecord is one change that an admin made in the panel, in
// admin_change_history: a row that was created, changed or deleted, the links
// of a row, or an upload that was deleted.
type ChangeRecord struct {
	ID int64 `json:"id"`
	// Batch is the same for the changes of one request.
	Batch    string  `json:"batch"`
	UserID   *int64  `json:"user_id"`
	UserName *string `json:"user_name"`
	IP       *string `json:"ip" db:"ip"`
	// Path is the request's method and path.
	Path *string `json:"path"`
	// Action is "created", "updated", "deleted", "relation" or "file".
	Action string `json:"action"`
	// SubjectType is the row's table, or the disk of a file.
	SubjectType string  `json:"subject_type"`
	SubjectID   *string `json:"subject_id"`
	// Relation is the relationship whose links changed.
	Relation *string `json:"relation"`
	// OldValues and NewValues are JSON, without secrets.
	OldValues *string `json:"old_values"`
	NewValues *string `json:"new_values"`
	// RollbackOf is the change that this one undid.
	RollbackOf   *int64     `json:"rollback_of"`
	RolledBackAt *time.Time `json:"rolled_back_at"`
	CreatedAt    *time.Time `json:"created_at"`
}

// TableName keeps the table name the PHP edition uses.
func (ChangeRecord) TableName() string { return "admin_change_history" }

const (
	changeCreated  = "created"
	changeUpdated  = "updated"
	changeDeleted  = "deleted"
	changeRelation = "relation"
	changeFile     = "file"
)

// Tracked is a model whose changes the change history keeps. Make it with
// TrackModel.
type Tracked interface {
	table() string
	listeners() []laravel.Listener
	// secret reports whether the model keeps a column out of its JSON.
	secret(column string) bool
	// current returns a row's columns as the history writes them, or nil
	// when the row is gone.
	current(ctx context.Context, id string) (map[string]json.RawMessage, error)
	change(ctx context.Context, id string, values map[string]json.RawMessage) error
	restore(ctx context.Context, values map[string]json.RawMessage) error
	remove(ctx context.Context, id string) error
	links(ctx context.Context, id, relation string) ([]string, error)
	link(ctx context.Context, id, relation string, keys []string) error
}

// Track keeps the changes of models that have no resource, when a request of
// the panel changes them with the model package:
//
//	admin.New(posts()).Track(admin.TrackModel[models.Invoice]())
//
// The models of the resources, and of the rows inside their forms, are kept
// without it.
func (a *Admin) Track(models ...Tracked) *Admin {
	a.extraTracked = append(a.extraTracked, models...)

	return a
}

// Untracked leaves the resource's changes out of the change history, such as
// for a table that changes all the time.
func (res *ResourceOf[T]) Untracked() *ResourceOf[T] {
	res.untracked = true

	return res
}

// trackedModel is the history of model T.
type trackedModel[T any] struct {
	// clean runs before a rollback deletes a row, and check after one changed
	// it.
	clean, check func(ctx context.Context, item *T) error
}

// TrackModel returns the model for Admin.Track.
func TrackModel[T any]() Tracked { return trackedModel[T]{} }

func (trackedModel[T]) table() string { return tableNameOf(reflect.TypeFor[T]()) }

// neverKept are the columns that change without anyone changing the row.
var neverKept = []string{"updated_at", "remember_token"}

// listeners record what the model package writes, in the same transaction. A
// change that can't be recorded isn't saved.
func (t trackedModel[T]) listeners() []laravel.Listener {
	return []laravel.Listener{
		laravel.ListenAtDispatch(func(ctx context.Context, e model.Created[T]) error {
			return record(ctx, t, changeCreated, idText(e.Model), nil, t.columns(e.Model))
		}),
		laravel.ListenAtDispatch(func(ctx context.Context, e model.Updated[T]) error {
			before, after := map[string]json.RawMessage{}, map[string]json.RawMessage{}
			for _, change := range e.Changes {
				if slices.Contains(neverKept, change.Column) {
					continue
				}
				before[change.Column], after[change.Column] = columnJSON(change.Old), columnJSON(change.New)
			}
			if len(after) == 0 {
				return nil
			}

			// The whole row, before and after: its name may say that its value is
			// a secret.
			now := t.columns(e.Model)
			old := maps.Clone(now)
			maps.Copy(old, before)

			return record(ctx, t, changeUpdated, idText(e.Model), before, after, old, now)
		}),
		laravel.ListenAtDispatch(func(ctx context.Context, e model.Deleted[T]) error {
			return record(ctx, t, changeDeleted, idText(e.Model), t.columns(e.Model), nil)
		}),
	}
}

func idText(item any) string { return valueText(reflect.ValueOf(item).FieldByName("ID")) }

func (t trackedModel[T]) secret(column string) bool {
	for _, f := range db.Fields(reflect.TypeFor[T]()) {
		if f.Column == column {
			return reflect.TypeFor[T]().FieldByIndex(f.Index).Tag.Get("json") == "-"
		}
	}

	return false
}

// columns returns every column of a row.
func (t trackedModel[T]) columns(item T) map[string]json.RawMessage {
	values := map[string]json.RawMessage{}
	for _, f := range db.Fields(reflect.TypeFor[T]()) {
		values[f.Column] = columnJSON(f.Value(reflect.ValueOf(item)).Interface())
	}

	return values
}

// columnJSON is a column's value as the history writes it. A value that
// refuses to be JSON, such as an encrypted one, is a secret.
func columnJSON(value any) json.RawMessage {
	switch v := value.(type) {
	case Hidden:
		// The column says the opposite.
		value = !bool(v)
	case time.Time:
		value = v.UTC()
	case *time.Time:
		if v != nil {
			value = v.UTC()
		}
	}
	text, err := encodeJSON(value)
	if err != nil {
		text = strconv.Quote(filteredOut)
	}

	return json.RawMessage(text)
}

// fill sets a field from what columnJSON wrote.
func fill(target reflect.Value, value json.RawMessage) error {
	if target.Type() == reflect.TypeFor[Hidden]() {
		var visible bool
		err := json.Unmarshal(value, &visible)
		target.SetBool(!visible)

		return err
	}

	return json.Unmarshal(value, target.Addr().Interface())
}

// find loads a row, and returns nil when it is gone.
func (t trackedModel[T]) find(ctx context.Context, id string) (*T, error) {
	var item T
	key := reflect.ValueOf(&item).Elem().FieldByName("ID")
	if json.Unmarshal([]byte(id), key.Addr().Interface()) != nil {
		if err := json.Unmarshal([]byte(strconv.Quote(id)), key.Addr().Interface()); err != nil {
			return nil, err
		}
	}
	item, err := model.Find[T](ctx, key.Interface())
	if db.IsNotFound(err) {
		return nil, nil
	}

	return &item, err
}

// must loads a row that a rollback changes.
func (t trackedModel[T]) must(ctx context.Context, id string) (*T, error) {
	item, err := t.find(ctx, id)
	if err == nil && item == nil {
		err = Refuse(recordLabel(ctx, t.table(), id) + " no longer exists.")
	}

	return item, err
}

func (t trackedModel[T]) current(ctx context.Context, id string) (map[string]json.RawMessage, error) {
	item, err := t.find(ctx, id)
	if item == nil || err != nil {
		return nil, err
	}

	return t.columns(*item), nil
}

// typed returns the values as the model's fields hold them. A column that the
// model no longer has is left out.
func (t trackedModel[T]) typed(values map[string]json.RawMessage, item *T) (db.Values, error) {
	typed := db.Values{}
	v := reflect.ValueOf(item).Elem()
	for _, f := range db.Fields(reflect.TypeFor[T]()) {
		value, ok := values[f.Column]
		if !ok {
			continue
		}
		target := reflect.New(f.Value(v).Type()).Elem()
		if err := fill(target, value); err != nil {
			return nil, Refuse(fmt.Sprintf("The old value of %q no longer fits its column.", f.Column))
		}
		typed[f.Column] = target.Interface()
	}

	return typed, nil
}

func (t trackedModel[T]) change(ctx context.Context, id string, values map[string]json.RawMessage) error {
	item, err := t.must(ctx, id)
	if err != nil {
		return err
	}
	typed, err := t.typed(values, item)
	if err != nil || len(typed) == 0 {
		return err
	}
	if err := model.Update(ctx, item, typed); err != nil || t.check == nil {
		return err
	}

	return t.check(ctx, item)
}

// restore inserts a deleted row again, with its ID.
func (t trackedModel[T]) restore(ctx context.Context, values map[string]json.RawMessage) error {
	var item T
	typed, err := t.typed(values, &item)
	if err != nil {
		return err
	}
	v := reflect.ValueOf(&item).Elem()
	for _, f := range db.Fields(reflect.TypeFor[T]()) {
		if value, ok := typed[f.Column]; ok {
			f.Value(v).Set(reflect.ValueOf(value))
		}
	}
	if err := model.Create(ctx, &item); err != nil {
		return err
	}

	// The insert leaves zero values to the database's defaults.
	if err := model.Update(ctx, &item, typed); err != nil || t.check == nil {
		return err
	}

	return t.check(ctx, &item)
}

func (t trackedModel[T]) remove(ctx context.Context, id string) error {
	item, err := t.must(ctx, id)
	if err != nil {
		return err
	}
	if t.clean != nil {
		if err := t.clean(ctx, item); err != nil {
			return err
		}
	}

	return model.Delete(ctx, item)
}

// relationKeys returns the keys that item links to, and the kind of the key.
func relationKeys(item any, relation string) ([]string, fieldKind, bool) {
	v := reflect.ValueOf(item).Elem()
	for _, sf := range reflect.VisibleFields(v.Type()) {
		if sf.Tag.Get("model") == "" || db.ColumnName(sf.Name) != relation || sf.Type.Kind() != reflect.Slice {
			continue
		}
		id, ok := sf.Type.Elem().FieldByName("ID")
		if !ok {
			break
		}
		kind, ok := kindOf(id.Type)
		var keys []string
		rows := v.FieldByIndex(sf.Index)
		for i := range rows.Len() {
			keys = append(keys, valueText(rows.Index(i).FieldByIndex(id.Index)))
		}

		return sortedKeys(keys), kind, ok
	}

	return nil, 0, false
}

// sortedKeys sorts numbers by their value.
func sortedKeys(keys []string) []string {
	slices.SortFunc(keys, func(a, b string) int {
		if n := len(a) - len(b); n != 0 {
			return n
		}

		return strings.Compare(a, b)
	})

	return slices.Compact(keys)
}

func (t trackedModel[T]) links(ctx context.Context, id, relation string) ([]string, error) {
	if table, column, ok := strings.Cut(relation, "."); ok {
		return joinKeys(ctx, table, column, id)
	}
	item, err := t.must(ctx, id)
	if err != nil {
		return nil, err
	}
	if _, _, ok := relationKeys(item, relation); !ok {
		return nil, unknownRelation(relation)
	}
	err = model.Load(ctx, item, relation)
	keys, _, _ := relationKeys(item, relation)

	return keys, err
}

func unknownRelation(relation string) error {
	return Refuse(fmt.Sprintf("The model no longer has the relationship %q.", relation))
}

func (t trackedModel[T]) link(ctx context.Context, id, relation string, keys []string) error {
	if table, column, ok := strings.Cut(relation, "."); ok {
		if _, err := t.must(ctx, id); err != nil {
			return err
		}

		return relinkJoin(ctx, t, table, column, id, keys)
	}
	item, err := t.must(ctx, id)
	if err != nil {
		return err
	}
	_, kind, ok := relationKeys(item, relation)
	if !ok {
		return unknownRelation(relation)
	}

	keys, err = existingKeys(ctx, item, relation, keys)
	if err != nil {
		return err
	}

	return syncTexts(ctx, item, relation, kind, keys)
}

// existingKeys leaves out the keys of related rows that are gone.
func existingKeys(ctx context.Context, item any, relation string, keys []string) ([]string, error) {
	var related reflect.Type
	for _, sf := range reflect.VisibleFields(reflect.TypeOf(item).Elem()) {
		if sf.Tag.Get("model") != "" && db.ColumnName(sf.Name) == relation && sf.Type.Kind() == reflect.Slice {
			related = sf.Type.Elem()
		}
	}
	id, _ := related.FieldByName("ID")
	var kept []string
	for _, key := range keys {
		value := reflect.New(id.Type)
		if json.Unmarshal([]byte(key), value.Interface()) != nil {
			if err := json.Unmarshal([]byte(strconv.Quote(key)), value.Interface()); err != nil {
				return nil, err
			}
		}
		exists, err := db.Table(tableNameOf(related)).Where("id", "=", value.Elem().Interface()).Exists(ctx)
		if err != nil {
			return nil, err
		}
		if exists {
			kept = append(kept, key)
		}
	}

	return kept, nil
}

// panelJoins are the columns of the panel's join tables. A deleted row loses
// its links in them, from either side.
//
// The IDs in a join table aren't foreign keys, so a rollback leaves out those
// of rows that are gone.
var panelJoins = map[string][2]string{
	"admin_role_users":       {"role_id", "user_id"},
	"admin_role_permissions": {"role_id", "permission_id"},
	"admin_user_permissions": {"user_id", "permission_id"},
	"admin_role_menu":        {"role_id", "menu_id"},
}

var joinedTables = map[string]string{
	"role_id": "admin_roles", "user_id": "admin_users", "permission_id": "admin_permissions", "menu_id": "admin_menu",
}

// joinSide returns the column that holds the other row's ID.
func joinSide(table, column string) (string, error) {
	switch columns := panelJoins[table]; column {
	case "":
	case columns[0]:
		return columns[1], nil
	case columns[1]:
		return columns[0], nil
	}

	return "", unknownRelation(table)
}

func joinKeys(ctx context.Context, table, column, id string) ([]string, error) {
	other, err := joinSide(table, column)
	if err != nil {
		return nil, err
	}
	number, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return nil, err
	}
	ids, err := db.Table(table).Where(column, "=", number).Pluck[int64](ctx, other)
	keys := make([]string, len(ids))
	for i, id := range ids {
		keys[i] = strconv.FormatInt(id, 10)
	}

	return sortedKeys(keys), err
}

// relinkJoin gives a row exactly these links in one of the panel's join
// tables.
func relinkJoin(ctx context.Context, t Tracked, table, column, id string, keys []string) error {
	before, err := joinKeys(ctx, table, column, id)
	if err != nil {
		return err
	}
	other, err := joinSide(table, column)
	if err != nil {
		return err
	}
	number, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return err
	}
	if _, err := db.Table(table).Where(column, "=", number).Delete(ctx); err != nil {
		return err
	}
	now := date.Now(ctx)
	var kept []string
	for _, key := range keys {
		linked, err := strconv.ParseInt(key, 10, 64)
		if err != nil {
			return err
		}
		exists, err := db.Table(joinedTables[other]).Where("id", "=", linked).Exists(ctx)
		if err != nil {
			return err
		}
		if !exists {
			continue
		}
		kept = append(kept, key)
		if err := db.Table(table).Insert(ctx, db.Values{column: number, other: linked, "created_at": now, "updated_at": now}); err != nil {
			return err
		}
	}

	return recordLinks(ctx, t.table(), id, table+"."+column, before, kept)
}

// syncIDs links item to exactly the rows with the IDs, and records it.
func syncIDs[T, K any](ctx context.Context, item *T, relation string, ids []K) error {
	changes, err := model.Sync(ctx, item, relation, ids)
	if err != nil || len(changes.Attached)+len(changes.Detached) == 0 {
		return err
	}
	texts := func(ids []K) []string {
		keys := make([]string, len(ids))
		for i, id := range ids {
			keys[i] = valueText(reflect.ValueOf(id))
		}

		return keys
	}
	after, attached := texts(ids), texts(changes.Attached)
	before := slices.DeleteFunc(slices.Clone(after), func(key string) bool { return slices.Contains(attached, key) })

	return recordLinks(ctx, tableNameOf(reflect.TypeFor[T]()), idText(*item), relation, append(before, texts(changes.Detached)...), after)
}

// rollbackKey is the context key of the change that a rollback undoes.
type rollbackKey struct{}

// record writes a change of a row to the history, when a request of the panel
// makes it. rows are the whole rows when before and after hold only what
// changed.
func record(ctx context.Context, t Tracked, action, id string, before, after map[string]json.RawMessage, rows ...map[string]json.RawMessage) error {
	p := recording(ctx)
	if p == nil || p.admin.tracked[t.table()] == nil {
		return nil
	}

	named := slices.ContainsFunc(append(rows, before, after), p.admin.namesSecret)

	return write(ctx, p, ChangeRecord{
		Action: action, SubjectType: t.table(), SubjectID: ptr(shorten(id, 190)),
		OldValues: p.admin.keptValues(t, before, named), NewValues: p.admin.keptValues(t, after, named),
	})
}

// recordLinks writes a change of a row's links to the history.
func recordLinks(ctx context.Context, table, id, relation string, before, after []string) error {
	p := recording(ctx)
	before, after = sortedKeys(slices.Clone(before)), sortedKeys(slices.Clone(after))
	if p == nil || p.admin.tracked[table] == nil || slices.Equal(before, after) {
		return nil
	}
	list := func(keys []string) *string {
		text, _ := encodeJSON(append([]string{}, keys...))

		return &text
	}

	return write(ctx, p, ChangeRecord{
		Action: changeRelation, SubjectType: table, SubjectID: ptr(shorten(id, 190)), Relation: ptr(shorten(relation, 100)),
		OldValues: list(before), NewValues: list(after),
	})
}

// recording returns the panel of the request, or nil when its changes aren't
// kept: outside the panel, or when the history is off.
func recording(ctx context.Context) *panel {
	p, ok := ctx.Value(panelKey{}).(*panel)
	if !ok || !p.admin.cfg.History {
		return nil
	}

	return p
}

func write(ctx context.Context, p *panel, change ChangeRecord) error {
	change.Batch = p.batch()
	change.IP, change.Path = ptr(shorten(p.ip, 45)), ptr(shorten(storable(p.request), 250))
	if user := CurrentUser(ctx); user != nil {
		change.UserID, change.UserName = &user.ID, ptr(shorten(user.Name, 255))
	}
	if id, ok := ctx.Value(rollbackKey{}).(int64); ok {
		change.RollbackOf = &id
	}

	return model.Create(ctx, &change)
}

// namesSecret reports whether a row is a pair whose name says that its value is
// a secret, such as the name mail.password.
func (a *Admin) namesSecret(row map[string]json.RawMessage) bool {
	for _, column := range []string{"name", "key", "slug"} {
		var named string
		if json.Unmarshal(row[column], &named) == nil && a.secretInput(named) {
			return true
		}
	}

	return false
}

// keptValues are the values as the history keeps them, without secrets. named
// is whether the row's name says that its value is one.
func (a *Admin) keptValues(t Tracked, values map[string]json.RawMessage, named bool) *string {
	if values == nil {
		return nil
	}
	kept := make(map[string]any, len(values))
	for column, raw := range values {
		value, err := decodeJSON(string(raw))
		if err != nil {
			value = filteredOut
		}
		if (t.secret(column) || named && column == "value") && value != nil && value != "" {
			value = filteredOut
		}
		kept[column] = a.redact(column, value, false)
	}
	text, err := encodeJSON(kept)
	if err != nil {
		return nil
	}

	return &text
}

// trackAll collects the models whose changes the history keeps.
func (a *Admin) trackAll() []laravel.Listener {
	a.tracked = map[string]Tracked{}
	var listeners []laravel.Listener
	add := func(t Tracked) {
		if a.tracked[t.table()] == nil {
			a.tracked[t.table()] = t
			listeners = append(listeners, t.listeners()...)
		}
	}
	add(trackedModel[User]{clean: a.cleanUser, check: a.checkTree})
	add(trackedModel[Role]{clean: cleanRole})
	add(trackedModel[Permission]{clean: cleanPermission})
	add(trackedModel[Menu]{clean: cleanMenu})
	add(TrackModel[Setting]())
	for _, res := range a.allResources() {
		if res, ok := res.(interface{ tracks() []Tracked }); ok {
			for _, t := range res.tracks() {
				add(t)
			}
		}
	}
	for _, t := range a.extraTracked {
		add(t)
	}

	return listeners
}

func (res *ResourceOf[T]) tracks() []Tracked {
	if res.untracked {
		return nil
	}
	tracked := []Tracked{TrackModel[T]()}
	for _, ff := range res.form.fields {
		if ff.nest != nil {
			tracked = append(tracked, ff.nest.tracks()...)
		}
	}

	return tracked
}

// tracks returns the model of the rows of a HasMany.
func (n *nestedForm[C]) tracks() []Tracked {
	if n.mode != "hasmany" {
		return nil
	}

	return []Tracked{TrackModel[C]()}
}

var panelTables = map[string]string{
	"admin_users": "User", "admin_roles": "Role", "admin_permissions": "Permission", "admin_menu": "Menu item", "admin_settings": "Panel setting",
}

// recordLabel names a changed row, such as "Posts #3".
func recordLabel(ctx context.Context, table, id string) string {
	c := ChangeRecord{SubjectType: table, SubjectID: &id}
	if p, ok := ctx.Value(panelKey{}).(*panel); ok {
		return p.admin.recordTitle(c)
	}

	return table + " #" + id
}

// tableTitle returns the title of the resource with the table's rows, or "".
func (a *Admin) tableTitle(table string) string {
	for _, res := range a.allResources() {
		if res, ok := res.(modelResource); ok && tableNameOf(res.model()) == table {
			return res.Title()
		}
	}

	return ""
}

// trashedFile is what the history keeps about an upload that was deleted. The
// names are the PHP edition's.
type trashedFile struct {
	Path      string `json:"path"`
	TrashDisk string `json:"trash_disk"`
	TrashPath string `json:"trash_path"`
}

func (c ChangeRecord) trashed() trashedFile {
	var file trashedFile
	_ = json.Unmarshal([]byte(deref(c.OldValues)), &file)

	return file
}

func rawValues(text *string) map[string]json.RawMessage {
	var values map[string]json.RawMessage
	_ = json.Unmarshal([]byte(deref(text)), &values)

	return values
}

func rawLinks(text *string) []string {
	var keys []string
	if json.Unmarshal([]byte(deref(text)), &keys) == nil {
		return sortedKeys(keys)
	}
	// The PHP edition keeps the join rows' values by key.
	var rows map[string]json.RawMessage
	_ = json.Unmarshal([]byte(deref(text)), &rows)

	return sortedKeys(slices.Collect(maps.Keys(rows)))
}

// masked reports whether a value is, or holds, a secret that was left out.
func masked(value json.RawMessage) bool { return strings.Contains(string(value), filteredOut) }

// trashFile moves a deleted upload to the private trash, so that a rollback
// can put it back. It reports false when the panel has no trash.
func trashFile(ctx context.Context, disk, stored string) bool {
	p := recording(ctx)
	if p == nil || p.admin.cfg.TrashDisk == "" {
		return false
	}
	ctx = context.WithoutCancel(ctx)
	file := trashedFile{
		Path: stored, TrashDisk: p.admin.cfg.TrashDisk,
		TrashPath: path.Join(trashDirectory, uuid.New().String(), path.Base(stored)),
	}
	if err := storage.Use(disk).CopyToDisk(ctx, stored, storage.Use(file.TrashDisk), file.TrashPath); err != nil {
		// Without a copy nothing could bring the file back, so it stays.
		slog.WarnContext(ctx, "super admin: a file wasn't moved to the trash", "path", stored, "error", err)

		return true
	}
	values, _ := encodeJSON(file)
	err := write(ctx, p, ChangeRecord{Action: changeFile, SubjectType: shorten(disk, 190), SubjectID: ptr(shorten(stored, 190)), OldValues: &values})
	if err != nil {
		slog.WarnContext(ctx, "super admin: a deleted file isn't in the history", "path", stored, "error", err)
	}
	if err := storage.Use(disk).Delete(ctx, stored); err != nil {
		slog.WarnContext(ctx, "super admin: a file wasn't deleted", "path", stored, "error", err)
	}

	return true
}

// restoreFile copies a file from the trash to where it was.
func restoreFile(ctx context.Context, c ChangeRecord) error {
	file := c.trashed()
	exists, err := storage.Use(c.SubjectType).Exists(ctx, file.Path)
	if err != nil {
		return err
	}
	if exists {
		return Refuse("Another file is now at " + file.Path + ".")
	}
	if kept, err := storage.Use(file.TrashDisk).Exists(ctx, file.TrashPath); err != nil {
		return err
	} else if !kept {
		return Refuse("The deleted file " + file.Path + " is no longer in the trash.")
	}

	return storage.Use(file.TrashDisk).CopyToDisk(ctx, file.TrashPath, storage.Use(c.SubjectType), file.Path)
}

// batchOf returns the changes of the same request, oldest first.
func batchOf(ctx context.Context, c ChangeRecord) ([]ChangeRecord, error) {
	return model.Query[ChangeRecord]().WhereEq("batch", c.Batch).OrderBy("id").Get(ctx)
}

// withFiles adds the uploads that the same request deleted and that the change
// names, so rolling back one change brings its files back too.
func withFiles(c ChangeRecord, batch []ChangeRecord) []ChangeRecord {
	changes := []ChangeRecord{c}
	if c.Action != changeUpdated && c.Action != changeDeleted {
		return changes
	}
	for _, other := range batch {
		quoted, _ := encodeJSON(other.trashed().Path)
		if other.Action == changeFile && other.RolledBackAt == nil && strings.Contains(deref(c.OldValues), strings.Trim(quoted, `"`)) {
			changes = append(changes, other)
		}
	}

	return changes
}

func (a *Admin) trackedOf(c ChangeRecord) (Tracked, error) {
	if t := a.tracked[c.SubjectType]; t != nil {
		return t, nil
	}

	return nil, Refuse(fmt.Sprintf("The panel doesn't have the model of %q.", c.SubjectType))
}

func newestFirst(changes []ChangeRecord) []ChangeRecord {
	return slices.SortedFunc(slices.Values(changes), func(a, b ChangeRecord) int { return int(b.ID - a.ID) })
}

// conflicts returns what changed again after the changes, which a rollback
// would overwrite.
func (a *Admin) conflicts(ctx context.Context, changes []ChangeRecord) ([]string, error) {
	var conflicts []string
	// seen are the rows, columns and links that a newer change of the same
	// rollback puts back first.
	seen := map[string]bool{}
	for _, c := range newestFirst(changes) {
		if c.Action == changeFile {
			continue
		}
		row, label := c.SubjectType+"#"+deref(c.SubjectID), a.recordTitle(c)
		if c.Action == changeDeleted {
			seen[row] = true
		}
		if seen[row] {
			continue
		}
		t, err := a.trackedOf(c)
		if err != nil {
			return nil, err
		}
		if c.Action == changeRelation {
			key := row + "." + deref(c.Relation)
			// The links of a deleted row are compared without the row.
			now, err := t.links(ctx, deref(c.SubjectID), deref(c.Relation))
			if err != nil {
				return nil, err
			}
			if !seen[key] && !slices.Equal(now, rawLinks(c.NewValues)) {
				conflicts = append(conflicts, label+": "+relationLabel(deref(c.Relation)))
			}
			seen[key] = true

			continue
		}
		now, err := t.current(ctx, deref(c.SubjectID))
		if err != nil {
			return nil, err
		}
		if now == nil {
			conflicts = append(conflicts, label+" no longer exists.")
			seen[row] = true

			continue
		}
		values := rawValues(c.NewValues)
		for _, column := range slices.Sorted(maps.Keys(values)) {
			key := row + ":" + column
			current, has := now[column]
			if has && !seen[key] && !slices.Contains(neverKept, column) && !masked(values[column]) && !t.secret(column) && !sameJSON(current, values[column]) {
				conflicts = append(conflicts, label+": "+column)
			}
			seen[key] = true
		}
	}

	return conflicts, nil
}

// sameJSON compares a column as it is now with what the history kept. A
// database may keep a time without its fraction of a second, and a decimal with
// more zeros.
func sameJSON(a, b json.RawMessage) bool {
	left, errLeft := decodeJSON(string(a))
	right, errRight := decodeJSON(string(b))
	if errLeft != nil || errRight != nil {
		return false
	}
	if reflect.DeepEqual(left, right) {
		return true
	}
	now, then := scalarText(left), scalarText(right)
	timeNow, errNow := time.Parse(time.RFC3339Nano, now)
	timeThen, errThen := time.Parse(time.RFC3339Nano, then)
	if errNow == nil && errThen == nil {
		return timeNow.Sub(timeThen).Abs() < time.Second
	}
	if !strings.Contains(now+then, ".") {
		return false
	}
	numberNow, okNow := new(big.Rat).SetString(now)
	numberThen, okThen := new(big.Rat).SetString(then)

	return okNow && okThen && numberNow.Cmp(numberThen) == 0
}

// scalarText returns a text or a number of JSON as text.
func scalarText(value any) string {
	switch value := value.(type) {
	case string:
		return value
	case json.Number:
		return value.String()
	}

	return ""
}

// relationLabel names links, such as "Users" for the accounts of a role.
func relationLabel(relation string) string {
	if table, column, ok := strings.Cut(relation, "."); ok {
		if other, err := joinSide(table, column); err == nil {
			return map[string]string{"role_id": "roles", "user_id": "users", "permission_id": "permissions", "menu_id": "menu items"}[other]
		}
	}

	return strings.ReplaceAll(relation, "_", " ")
}

// rollBack puts the old values of the changes back, the newest first: all of
// them, or none. It returns what couldn't be put back, such as a password.
func (a *Admin) rollBack(ctx context.Context, changes []ChangeRecord) (notes []string, err error) {
	var restored []ChangeRecord
	err = db.Transaction(ctx, func(ctx context.Context) error {
		for _, c := range newestFirst(changes) {
			// Two rollbacks at once can't both undo a change.
			marked, err := model.Query[ChangeRecord]().WhereEq("id", c.ID).WhereNull("rolled_back_at").Update(ctx, db.Values{"rolled_back_at": date.Now(ctx)})
			if err != nil {
				return err
			}
			if marked == 0 {
				return Refuse("This was already rolled back.")
			}
			ctx := context.WithValue(ctx, rollbackKey{}, c.ID)
			if c.Action == changeFile {
				if err := restoreFile(ctx, c); err != nil {
					return err
				}
				restored = append(restored, c)

				continue
			}
			more, err := a.rollBackRow(ctx, c)
			if err != nil {
				return err
			}
			notes = append(notes, more...)
		}

		return nil
	})
	if err != nil {
		for _, c := range restored {
			discardFile(ctx, c.SubjectType, c.trashed().Path)
		}

		return nil, err
	}

	return notes, nil
}

func (a *Admin) rollBackRow(ctx context.Context, c ChangeRecord) ([]string, error) {
	t, err := a.trackedOf(c)
	if err != nil {
		return nil, err
	}
	id, label := deref(c.SubjectID), a.recordTitle(c)
	before, after := rawValues(c.OldValues), rawValues(c.NewValues)
	var notes []string
	switch c.Action {
	case changeRelation:
		return nil, t.link(ctx, id, deref(c.Relation), rawLinks(c.OldValues))
	case changeCreated:
		if user := CurrentUser(ctx); c.SubjectType == "admin_users" && user != nil && id == strconv.FormatInt(user.ID, 10) {
			return nil, Refuse("You cannot roll back the creation of your own account.")
		}

		return nil, t.remove(ctx, id)
	case changeUpdated:
		for _, column := range slices.Sorted(maps.Keys(before)) {
			if masked(before[column]) || masked(after[column]) {
				delete(before, column)
				notes = append(notes, fmt.Sprintf("%s: %q is a secret and was never stored, so it keeps its current value.", label, column))
			}
		}

		return notes, t.change(ctx, id, before)
	case changeDeleted:
		now, err := t.current(ctx, id)
		if err != nil {
			return nil, err
		}
		if now != nil {
			return nil, Refuse(label + " already exists again.")
		}
		for _, column := range slices.Sorted(maps.Keys(before)) {
			if !masked(before[column]) {
				continue
			}
			delete(before, column)
			if column != "password" {
				notes = append(notes, fmt.Sprintf("%s: %q is a secret and was never stored, so it is empty now.", label, column))

				continue
			}
			hashed, err := hash.Make(ctx, rand.Text()+rand.Text())
			if err != nil {
				return nil, err
			}
			before[column] = columnJSON(hashed)
			notes = append(notes, label+" has a random password now. Set a new one before the user logs in.")
		}

		return notes, t.restore(ctx, before)
	}

	return nil, Refuse(fmt.Sprintf("The panel can't roll back a change of the kind %q.", c.Action))
}

// pruneHistory deletes the changes before a time, with their files in the
// trash.
func pruneHistory(ctx context.Context, before time.Time) (int, error) {
	deleted := 0
	for {
		changes, err := model.Query[ChangeRecord]().WhereLt("created_at", before).OrderBy("id").Limit(500).Get(ctx)
		if err != nil || len(changes) == 0 {
			return deleted, err
		}
		ids := make([]int64, len(changes))
		for i, c := range changes {
			ids[i] = c.ID
			if file := c.trashed(); c.Action == changeFile && file.TrashPath != "" {
				if err := storage.Use(file.TrashDisk).DeleteDirectory(ctx, path.Dir(file.TrashPath)); err != nil {
					slog.WarnContext(ctx, "super admin: a file stays in the trash", "path", file.TrashPath, "error", err)
				}
			}
		}
		if _, err := model.Query[ChangeRecord]().WhereIn("id", ids).Delete(ctx); err != nil {
			return deleted, err
		}
		deleted += len(ids)
	}
}
