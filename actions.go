package admin

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"
)

// Action is a button of a list that runs Handle on the server. Handle receives
// the rows the action is for and the input of its form, and returns the
// message the admin sees. It can return Refuse to show the admin why nothing
// happened.
//
// I is the type of the input, a struct whose fields Form adds inputs for, as
// for a resource's form. An action without input uses NoInput.
//
//	admin.RowAction(g, admin.Action[models.Post, admin.NoInput]{
//		Key: "publish", Title: "Publish", Icon: "icon-upload", Confirm: "Publish this post?",
//		Handle: func(ctx context.Context, posts []models.Post, _ admin.NoInput) (string, error) {
//			return "Published.", model.Update(ctx, &posts[0], db.Values{"published": true})
//		},
//	})
type Action[T, I any] struct {
	// Key names the action in its URL. It has letters, digits, and dashes,
	// and no other action of the list has it.
	Key string
	// Title is the button's text, and Icon its icon, such as "icon-upload".
	Title string
	Icon  string
	// Danger shows the button in red.
	Danger bool
	// Confirm is the question the admin answers before an action without a
	// form runs.
	Confirm string
	// Form adds the inputs that the admin fills in before the action runs.
	Form   func(f *Form[I])
	Handle func(ctx context.Context, rows []T, input I) (string, error)
	// Alert shows Handle's message in a dialog that the admin closes, in
	// place of a note that hides by itself.
	Alert bool
	// Then returns the URL to open after Handle succeeds, such as the page of
	// a row it made, or a file to download. "" goes back to the page the
	// admin came from.
	Then func(ctx context.Context, rows []T) string
	// Detail also shows a row action's button on the row's detail page.
	Detail bool
}

// NoInput is the input of an action without a form.
type NoInput struct{}

// RowAction adds a button to each row of the list.
func RowAction[T, I any](g *Grid[T], a Action[T, I]) { addAction(g, a, "row") }

// BatchAction adds a button for the rows that the admin selects. It needs a
// model whose ID the list can select.
func BatchAction[T, I any](g *Grid[T], a Action[T, I]) { addAction(g, a, "batch") }

// GridAction adds a button above the list, for an action that is for no row in
// particular, such as an import.
func GridAction[T, I any](g *Grid[T], a Action[T, I]) { addAction(g, a, "grid") }

// BatchEdit adds a button for the selected rows that opens their edit pages
// one after another: saving one opens the next.
func (g *Grid[T]) BatchEdit() { g.batchEdit = true }

// gridAction is an Action without its input type.
type gridAction[T any] interface {
	about() actionAbout
	check(disk string) error
	fields(ctx context.Context) ([]formField, error)
	run(r *web.Request, rows []T) (string, error)
	then(ctx context.Context, rows []T) string
	secretNames() []string
	passwordNames() []string
}

type actionAbout struct {
	key, title, icon, confirm, kind string
	danger, form, alert, detail     bool
}

type boundAction[T, I any] struct {
	Action[T, I]
	kind string
	form *Form[I]
}

func addAction[T, I any](g *Grid[T], a Action[T, I], kind string) {
	g.actions = append(g.actions, &boundAction[T, I]{Action: a, kind: kind})
}

func (a *boundAction[T, I]) about() actionAbout {
	return actionAbout{a.Key, a.Title, a.Icon, a.Confirm, a.kind, a.Danger, a.Form != nil, a.Alert, a.Detail}
}

var actionKey = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

func (a *boundAction[T, I]) check(disk string) error {
	switch {
	case !actionKey.MatchString(a.Key):
		return fmt.Errorf("the action key %q must have lowercase letters, digits, and dashes", a.Key)
	case a.Title == "":
		return fmt.Errorf("the action %q has no Title", a.Key)
	case a.Handle == nil:
		return fmt.Errorf("the action %q has no Handle", a.Key)
	case a.Detail && a.kind != "row":
		return fmt.Errorf("the action %q is for no row in particular, so it can't show on detail pages", a.Key)
	case a.Form == nil:
		return nil
	}

	var err error
	a.form, err = buildInputForm(fmt.Sprintf("the action %q", a.Key), disk, a.Form)

	return err
}

func (a *boundAction[T, I]) then(ctx context.Context, rows []T) string {
	if a.Then == nil {
		return ""
	}

	return a.Then(ctx, rows)
}

func (a *boundAction[T, I]) passwordNames() []string {
	if a.form == nil {
		return nil
	}

	return a.form.passwordNames()
}

func (a *boundAction[T, I]) secretNames() []string {
	if a.form == nil {
		return nil
	}

	return a.form.secretNames()
}

func (a *boundAction[T, I]) fields(ctx context.Context) ([]formField, error) {
	if a.form == nil {
		return nil, nil
	}

	return a.form.show(ctx, nil)
}

func (a *boundAction[T, I]) run(r *web.Request, rows []T) (string, error) {
	var input I
	if a.form != nil {
		var err error
		if input, err = readInput(r, a.form); err != nil {
			return "", err
		}
	}

	return a.Handle(r, rows, input)
}

// checkActions checks the list's actions once the resource is built.
func (res *ResourceOf[T]) checkActions(disk string) error {
	keys := map[string]bool{}
	for _, a := range res.grid.actions {
		about := a.about()
		if err := a.check(disk); err != nil {
			return err
		}
		if keys[about.key] {
			return fmt.Errorf("two actions have the key %q", about.key)
		}
		keys[about.key] = true
		if about.kind != "grid" && res.grid.id == nil {
			return fmt.Errorf("the action %q is for rows, and the model's ID has a type the list can't select", about.key)
		}
	}
	if res.grid.batchEdit && (res.readOnly || res.grid.id == nil) {
		return errors.New("BatchEdit needs edit pages and an ID the list can select")
	}

	return res.linkQuickCreate()
}

// shownAction is an action as the list shows it.
type shownAction struct {
	Key, Title, Icon, Confirm string
	// Kind is "row", "batch", or "grid".
	Kind   string
	Danger bool
	Route  string
	// Fields are the inputs of the action's form, and Open whether the form
	// opens at once, to show its errors.
	Fields []formField
	Open   bool
	// IDs are the rows of the form that opens again.
	IDs []string
}

func (res *ResourceOf[T]) shownActions(ctx context.Context) ([]shownAction, error) {
	var shown []shownAction
	failed, _ := oldInput(ctx, "_action")
	for _, a := range res.grid.actions {
		about := a.about()
		fields, err := a.fields(ctx)
		if err != nil {
			return nil, err
		}
		action := shownAction{
			Key: about.key, Title: about.title, Icon: about.icon, Confirm: about.confirm, Kind: about.kind,
			Danger: about.danger, Route: "admin." + res.routeName() + ".action", Fields: fields,
		}
		if about.form && slices.Equal(failed, []string{about.key}) {
			action.Open = true
			action.IDs, _ = oldInput(ctx, "ids")
		}
		shown = append(shown, action)
	}

	return shown, nil
}

// act runs the action of the request on its rows.
func (res *ResourceOf[T]) act(r *web.Request) *web.Response {
	key := r.PathValue("action")
	i := slices.IndexFunc(res.grid.actions, func(a gridAction[T]) bool { return a.about().key == key })
	if i < 0 {
		return web.Abort(404)
	}
	a := res.grid.actions[i]
	var rows []T
	if a.about().kind != "grid" {
		var form struct {
			IDs []string `json:"ids"`
		}
		if err := r.BindInto(&form); err != nil {
			return web.Fail(err)
		}
		ids, err := res.parseIDs(db.From(r).Dialect(), form.IDs)
		if err != nil || len(ids) == 0 || a.about().kind == "row" && len(ids) > 1 {
			return web.Invalid("ids", "Select the rows first.")
		}
		if rows, err = whereAny(Owned(r, model.Query[T]()).With(res.grid.relation...), res.grid.idColumn, ids).Get(r); err != nil {
			return web.Fail(err)
		}
		if len(rows) == 0 {
			return web.Invalid("ids", "The rows were deleted meanwhile.")
		}
	}

	message, err := a.run(r, rows)
	if refused, ok := errors.AsType[*refusal](err); ok {
		return web.Invalid("ids", refused.message)
	}
	if err != nil {
		return web.Fail(err)
	}

	list := strings.TrimSuffix(r.URL.Path, "/actions/"+key)
	back := res.backTo(r, list)
	if link := a.then(r, rows); link != "" {
		back = web.Redirect(link)
	} else if from, err := url.Parse(r.Header.Get("Referer")); err == nil && len(rows) == 1 && a.about().kind == "row" &&
		from.Path == list+"/"+url.PathEscape(valueText(reflect.ValueOf(rows[0]).FieldByIndex(res.grid.id.Index))) {
		// A row action on the detail page goes back to it.
		back = web.Redirect(from.Path)
	}
	if message != "" {
		back = back.With("toast", message)
		if a.about().alert {
			back = back.With("toast_alert", true)
		}
	}

	return back
}
