package admin

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/model"
	"go.laravel.com/routing"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

var (
	changeLabels = map[string]string{
		changeCreated: "Created", changeUpdated: "Changed", changeDeleted: "Deleted",
		changeRelation: "Links changed", changeFile: "File deleted",
	}
	changeColors = map[string]string{
		changeCreated: "success", changeUpdated: "info", changeDeleted: "danger", changeRelation: "primary", changeFile: "warning",
	}
)

// changeHistory is the list of the change history. Its detail page is its own.
func (a *Admin) changeHistory() *ResourceOf[ChangeRecord] {
	// The date doesn't break over lines.
	const when = "2\u00a0Jan\u00a02006 15:04:05"
	actions := make([]Option, 0, len(changeLabels))
	for _, action := range []string{changeCreated, changeUpdated, changeDeleted, changeRelation, changeFile} {
		actions = append(actions, Choice(action, changeLabels[action]))
	}

	res := NewResource[ChangeRecord]("history", "Change history").
		Grid(func(g *Grid[ChangeRecord]) {
			g.Column("ID").Sortable()
			g.Column("CreatedAt", "When").Sortable().DateTime(when)
			g.Column("UserName", "Who").Searchable()
			g.Column("Change").Display(func(c ChangeRecord) any { return changeLabels[c.Action] }).Label(labelColors())
			g.Column("Record").Display(func(c ChangeRecord) any { return a.recordTitle(c) })
			g.Column("Changed fields", "Fields").Display(func(c ChangeRecord) any {
				// A new or deleted row has every column.
				if c.Action == changeCreated || c.Action == changeDeleted {
					return ""
				}

				return strings.Join(c.fields(), ", ")
			}).Limit(60)
			g.Column("IP").Searchable()
			g.Column("State").Display(func(c ChangeRecord) any {
				switch {
				case c.RolledBackAt != nil:
					return "Rolled back"
				case c.RollbackOf != nil:
					return "Rollback of #" + strconv.FormatInt(*c.RollbackOf, 10)
				}

				return ""
			})
			g.Filter(func(f *Filter[ChangeRecord]) {
				f.Equal("UserID", "Who").SelectFrom(accountOptions)
				f.Equal("Action", "Change").Select(actions...)
				f.Equal("SubjectType", "Model").SelectFrom(a.changedTables)
				f.Equal("SubjectID", "Record ID")
				f.Between("CreatedAt", "When")
			})
		})
	res.name, res.readOnly, res.keepRows, res.untracked = "auth.history", true, true, true

	return res
}

func labelColors() map[string]string {
	colors := map[string]string{}
	for action, label := range changeLabels {
		colors[label] = changeColors[action]
	}

	return colors
}

// changedTables are the choices of the filter for the kind of record.
func (a *Admin) changedTables(ctx context.Context) ([]Option, error) {
	tables, err := model.Query[ChangeRecord]().Distinct().Where("action", "<>", changeFile).OrderBy("subject_type").Pluck[string](ctx, "subject_type")
	options := make([]Option, len(tables))
	for i, table := range tables {
		options[i] = Choice(table, a.tableLabel(table))
	}

	return options, err
}

// tableLabel names the records of a table.
func (a *Admin) tableLabel(table string) string {
	return cmp.Or(panelTables[table], a.tableTitle(table), table)
}

// recordTitle names the record of a change, such as "Posts #3".
func (a *Admin) recordTitle(c ChangeRecord) string {
	if c.Action == changeFile {
		return c.trashed().Path
	}

	return a.tableLabel(c.SubjectType) + " #" + deref(c.SubjectID)
}

// fields are the columns or the links that changed.
func (c ChangeRecord) fields() []string {
	switch c.Action {
	case changeRelation:
		return []string{relationLabel(deref(c.Relation))}
	case changeFile:
		return []string{"file"}
	}
	names := map[string]bool{}
	for _, text := range []*string{c.OldValues, c.NewValues} {
		for name := range rawValues(text) {
			names[name] = true
		}
	}
	sorted := make([]string, 0, len(names))
	for name := range names {
		sorted = append(sorted, name)
	}
	slices.Sort(sorted)

	return sorted
}

// historyRoutes are the pages of the change history, for administrators only.
func (a *Admin) historyRoutes(route *routing.Router) {
	route.Prefix("/auth/history").Name("auth.history.").Middleware(web.MiddlewareFunc(onlyAdministrators)).Group(func(route *routing.Router) {
		route.Get("/", a.changes.index).Name("index")
		route.Get("/{id}", a.showChange).Name("show")
		route.Post("/{id}/rollback", a.rollBackChange).Name("rollback")
	})
}

func onlyAdministrators(r *web.Request, next web.Next) *web.Response {
	if !CurrentUser(r).IsAdministrator() {
		return denied(r, "Only administrators open this page.")
	}

	return next(r)
}

// historyPage is the data of the view history.
type historyPage struct {
	Title  string
	ID     int64
	Action string
	Label  string
	When   string
	Who    string
	IP     string
	Path   string
	// RolledBack is when the change was rolled back, or "".
	RolledBack string
	// RollbackOf is the change that this one undid, or 0.
	RollbackOf int64
	Rows       []changedField
	// Batch are the changes of the same request.
	Batch          []batchEntry
	CanRollBackAll bool
	// Conflicts are the newer values that the rollback Scope would overwrite.
	Conflicts []string
	Scope     string
}

type changedField struct{ Field, Old, New string }

type batchEntry struct {
	ID      int64
	Action  string
	Label   string
	Current bool
}

func (a *Admin) showChange(r *web.Request) *web.Response { return a.changePage(r, nil, "") }

func (a *Admin) changePage(r *web.Request, conflicts []string, scope string) *web.Response {
	c, err := model.FromRoute[ChangeRecord](r, "id")
	if err != nil {
		return web.Fail(err)
	}
	batch, err := batchOf(r, c)
	if err != nil {
		return web.Fail(err)
	}
	page := historyPage{
		Title: "Change history", ID: c.ID, Action: changeLabels[c.Action], Label: a.recordTitle(c),
		When: timeText(c.CreatedAt), Who: deref(c.UserName), IP: deref(c.IP), Path: deref(c.Path),
		RolledBack: timeText(c.RolledBackAt), Conflicts: conflicts, Scope: scope, Rows: c.rows(),
	}
	if c.RollbackOf != nil {
		page.RollbackOf = *c.RollbackOf
	}
	for _, other := range batch {
		page.Batch = append(page.Batch, batchEntry{other.ID, changeLabels[other.Action], a.recordTitle(other), other.ID == c.ID})
		page.CanRollBackAll = page.CanRollBackAll || other.RolledBackAt == nil
	}

	return viewPage(r, "history", page)
}

func timeText(at *time.Time) string {
	if at == nil {
		return ""
	}

	return at.UTC().Format("2 Jan 2006 15:04:05")
}

// rows are the values before and after the change.
func (c ChangeRecord) rows() []changedField {
	switch c.Action {
	case changeRelation:
		list := func(text *string) string {
			keys := rawLinks(text)
			if len(keys) == 0 {
				return "—"
			}

			return "#" + strings.Join(keys, ", #")
		}

		return []changedField{{c.fields()[0], list(c.OldValues), list(c.NewValues)}}
	case changeFile:
		return []changedField{{"file", c.trashed().Path, "—"}}
	}
	before, after := rawValues(c.OldValues), rawValues(c.NewValues)
	var rows []changedField
	for _, name := range c.fields() {
		text := func(values map[string]json.RawMessage) string {
			raw, ok := values[name]
			if !ok || string(raw) == "null" {
				return "—"
			}
			value, err := decodeJSON(string(raw))
			if text, ok := value.(string); ok && err == nil {
				return text
			}

			return string(raw)
		}
		rows = append(rows, changedField{name, text(before), text(after)})
	}

	return rows
}

// rollBackChange puts the old values of a change, or of its whole request,
// back. When newer values would be overwritten, the page asks first.
func (a *Admin) rollBackChange(r *web.Request) *web.Response {
	var form struct {
		Scope     string `json:"scope"`
		Confirmed bool   `json:"confirmed"`
	}
	if err := r.ValidateInto(&form, rule.Field(&form.Scope, rule.Required, rule.In("entry", "batch"))); err != nil {
		return web.Fail(err)
	}
	c, err := model.FromRoute[ChangeRecord](r, "id")
	if err != nil {
		return web.Fail(err)
	}
	batch, err := batchOf(r, c)
	if err != nil {
		return web.Fail(err)
	}
	changes := slices.DeleteFunc(slices.Clone(batch), func(other ChangeRecord) bool { return other.RolledBackAt != nil })
	if form.Scope == "entry" {
		changes = withFiles(c, batch)
	}
	if len(changes) == 0 || form.Scope == "entry" && c.RolledBackAt != nil {
		return web.Invalid("rollback", "This was already rolled back.")
	}

	if !form.Confirmed {
		conflicts, err := a.conflicts(r, changes)
		if err != nil {
			return rollbackFailed(r, err)
		}
		if len(conflicts) > 0 {
			return a.changePage(r, conflicts, form.Scope)
		}
	}
	notes, err := a.rollBack(r, changes)
	if err != nil {
		return rollbackFailed(r, err)
	}

	return web.RedirectRoute("admin.auth.history.show", "id", c.ID).With("status", strings.Join(append([]string{"Rolled back."}, notes...), " "))
}

func rollbackFailed(r *web.Request, err error) *web.Response {
	if refused, ok := errors.AsType[*refusal](err); ok {
		return web.Invalid("rollback", "Nothing was rolled back. "+refused.message)
	}
	r.Report(err)

	return web.Invalid("rollback", "Nothing was rolled back. The database refused the old values. The reason is in the application log.")
}
