package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"reflect"
	"slices"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

// Tree shows the rows of a model as a tree in place of the list, such as the
// categories of a shop. The admin drags a row to another place, or below
// another row, and saves the order. Configure it with ResourceOf.Tree.
type Tree[T any] struct {
	parentName, orderName, titleName string
	branch                           func(item T) any
	query                            func(q *model.Builder[T]) *model.Builder[T]
	relations                        []string
	maxDepth                         int
	noCreate, noSave, noRefresh      bool

	// parent, order, and title are the fields, once the resource is built.
	parent, order, title *field
	id                   *field
}

// Tree shows the rows as a tree on the list page. The model needs a field for
// the parent's ID, ParentID by default, a whole number field for the order,
// Order by default, and a field for the title, Title by default:
//
//	admin.NewResource[models.Category]("categories", "Categories").Tree(func(t *admin.Tree[models.Category]) {
//		t.Branch(func(c models.Category) any { return c.Title + " (" + c.Slug + ")" })
//	})
//
// A parent ID of 0 or nil puts a row at the top. Deleting a row deletes the
// rows below it too, in the same transaction, with the delete hooks.
func (res *ResourceOf[T]) Tree(build func(t *Tree[T])) *ResourceOf[T] {
	res.tree = &Tree[T]{parentName: "ParentID", orderName: "Order", titleName: "Title"}
	if build != nil {
		build(res.tree)
	}

	return res
}

// Parent names the Go field that holds the ID of the row's parent.
func (t *Tree[T]) Parent(name string) *Tree[T] {
	t.parentName = name

	return t
}

// Order names the Go field that holds the row's place among the others.
func (t *Tree[T]) Order(name string) *Tree[T] {
	t.orderName = name

	return t
}

// Title names the Go field that the tree shows for each row.
func (t *Tree[T]) Title(name string) *Tree[T] {
	t.titleName = name

	return t
}

// Branch shows what the function returns for each row in place of its title:
// text, which is escaped, a template.HTML, or a Widget.
func (t *Tree[T]) Branch(show func(item T) any) *Tree[T] {
	t.branch = show

	return t
}

// Query limits the rows of the tree, such as to one shop's categories.
func (t *Tree[T]) Query(query func(q *model.Builder[T]) *model.Builder[T]) *Tree[T] {
	t.query = query

	return t
}

// With loads relationships that Branch reads, such as "Shop".
func (t *Tree[T]) With(relations ...string) *Tree[T] {
	t.relations = append(t.relations, relations...)

	return t
}

// MaxDepth refuses an order with rows more levels deep than depth. 1 keeps
// every row at the top.
func (t *Tree[T]) MaxDepth(depth int) *Tree[T] {
	t.maxDepth = depth

	return t
}

// DisableCreate hides the button to the create page.
func (t *Tree[T]) DisableCreate() *Tree[T] {
	t.noCreate = true

	return t
}

// DisableSave keeps the order as it is: the admin can't drag rows.
func (t *Tree[T]) DisableSave() *Tree[T] {
	t.noSave = true

	return t
}

// DisableRefresh hides the button that loads the tree again.
func (t *Tree[T]) DisableRefresh() *Tree[T] {
	t.noRefresh = true

	return t
}

// check finds the tree's fields once the resource is built.
func (t *Tree[T]) check(all []field, id *field) error {
	find := func(name, what string, fits func(f field) bool) (*field, error) {
		i := slices.IndexFunc(all, func(f field) bool { return f.Name == name })
		if i < 0 {
			return nil, fmt.Errorf("the tree's %s field %q isn't a field of the model", what, name)
		}
		if !fits(all[i]) {
			return nil, fmt.Errorf("the tree's %s field %q has a type that doesn't fit", what, name)
		}

		return &all[i], nil
	}
	if id == nil {
		return fmt.Errorf("the tree needs a model whose ID the panel can select")
	}
	t.id = id
	var err error
	if t.parent, err = find(t.parentName, "parent", func(f field) bool { return f.base() == id.base() }); err != nil {
		return err
	}
	if t.order, err = find(t.orderName, "order", func(f field) bool { return f.whole() && !f.Nullable }); err != nil {
		return err
	}
	t.title, err = find(t.titleName, "title", func(f field) bool { return !f.many() })
	if err != nil && t.branch == nil {
		return err
	}
	// With Branch the title only names the rows in TreeParent's list.
	if err != nil {
		t.title = nil
	}
	if t.maxDepth < 0 {
		return fmt.Errorf("the tree's MaxDepth must be 1 or more")
	}

	return nil
}

// treeRow is a row with its ID and its parent's ID as text.
type treeRow[T any] struct {
	item         T
	id, parentID string
}

// rows loads the rows of the tree, in order.
func (t *Tree[T]) rows(ctx context.Context) ([]treeRow[T], error) {
	q := Owned(ctx, model.Query[T]()).With(t.relations...)
	if t.query != nil {
		q = t.query(q)
	}
	items, err := q.OrderBy(t.order.Column).OrderBy(t.id.Column).Get(ctx)
	if err != nil {
		return nil, err
	}
	rows := make([]treeRow[T], len(items))
	for i, item := range items {
		v := reflect.ValueOf(item)
		rows[i] = treeRow[T]{item: item, id: valueText(v.FieldByIndex(t.id.Index)), parentID: t.parentText(v)}
	}

	return rows, nil
}

// parentText returns the parent's ID of a row as text, and "" at the top.
func (t *Tree[T]) parentText(v reflect.Value) string {
	parent := v.FieldByIndex(t.parent.Index)
	if parent.Kind() == reflect.Pointer {
		if parent.IsNil() {
			return ""
		}
		parent = parent.Elem()
	}
	if parent.IsZero() {
		return ""
	}

	return valueText(parent)
}

// treeNode is a row and the rows below it.
type treeNode[T any] struct {
	row      treeRow[T]
	children []*treeNode[T]
}

// nest builds the tree. A row whose parent is missing shows at the top, and so
// does one of rows that are below each other, so the admin can move them.
func nest[T any](rows []treeRow[T]) []*treeNode[T] {
	known := map[string]bool{}
	for _, row := range rows {
		known[row.id] = true
	}
	seen := map[string]bool{}
	var build func(row treeRow[T]) *treeNode[T]
	build = func(row treeRow[T]) *treeNode[T] {
		seen[row.id] = true
		node := &treeNode[T]{row: row}
		for _, child := range rows {
			if child.parentID == row.id && !seen[child.id] {
				node.children = append(node.children, build(child))
			}
		}

		return node
	}
	var top []*treeNode[T]
	for _, row := range rows {
		if !seen[row.id] && (row.parentID == "" || !known[row.parentID]) {
			top = append(top, build(row))
		}
	}
	for _, row := range rows {
		if !seen[row.id] {
			top = append(top, build(row))
		}
	}

	return top
}

// below returns the rows below the row with the ID, deepest first.
func below[T any](nodes []*treeNode[T], id string) []treeRow[T] {
	var rows []treeRow[T]
	var collect func(nodes []*treeNode[T])
	collect = func(nodes []*treeNode[T]) {
		for _, node := range nodes {
			collect(node.children)
			rows = append(rows, node.row)
		}
	}
	var find func(nodes []*treeNode[T]) bool
	find = func(nodes []*treeNode[T]) bool {
		for _, node := range nodes {
			if node.row.id == id {
				collect(node.children)
				return true
			}
			if find(node.children) {
				return true
			}
		}

		return false
	}
	find(nodes)

	return rows
}

// treeBranch is a row of the tree page.
type treeBranch struct {
	ID       string
	Title    template.HTML
	Children []treeBranch
	// Slug names the resource's routes, and Editable is whether the rows
	// have edit pages.
	Slug     string
	Editable bool
}

// treePage is the list page of a resource with a tree.
type treePage struct {
	Title, Slug           string
	Branches              []treeBranch
	Create, Save, Refresh bool
	// Editable is whether the rows have edit pages.
	Editable bool
}

func (res *ResourceOf[T]) showTree(r *web.Request) *web.Response {
	t := res.tree
	rows, err := t.rows(r)
	if err != nil {
		return web.Fail(err)
	}
	var shown func(nodes []*treeNode[T]) []treeBranch
	shown = func(nodes []*treeNode[T]) []treeBranch {
		branches := make([]treeBranch, len(nodes))
		for i, node := range nodes {
			var title template.HTML
			if t.branch != nil {
				title = detailContent(r, t.branch(node.row.item))
			} else {
				title = template.HTML(template.HTMLEscapeString(display(reflect.ValueOf(node.row.item).FieldByIndex(t.title.Index))))
			}
			branches[i] = treeBranch{ID: node.row.id, Title: title, Children: shown(node.children), Slug: res.routeName(), Editable: !res.readOnly}
		}

		return branches
	}

	return viewPage(r, "tree", treePage{
		Title: res.title, Slug: res.routeName(), Branches: shown(nest(rows)),
		Create: !t.noCreate && !res.readOnly, Save: !t.noSave, Refresh: !t.noRefresh,
		Editable: !res.readOnly,
	})
}

// treePlace is a row in the order that the tree page sends.
type treePlace struct {
	ID       json.RawMessage `json:"id"`
	Children []treePlace     `json:"children"`
}

// idText returns the ID that the page sent as text: a number or a string.
func (p treePlace) idText() string {
	var text string
	if json.Unmarshal(p.ID, &text) == nil {
		return text
	}

	return strings.TrimSpace(string(p.ID))
}

// saveTree moves the rows to the places the admin dragged them to.
func (res *ResourceOf[T]) saveTree(r *web.Request) *web.Response {
	t := res.tree
	if t.noSave {
		return web.Abort(404)
	}
	var form struct {
		Order string `json:"_order"`
	}
	if err := r.ValidateInto(&form, rule.Field(&form.Order, rule.Required)); err != nil {
		return web.Fail(err)
	}
	var places []treePlace
	if err := json.Unmarshal([]byte(form.Order), &places); err != nil {
		return web.Invalid("_order", "The order isn't valid.")
	}

	err := db.Transaction(r, func(ctx context.Context) error {
		rows, err := t.rows(ctx)
		if err != nil {
			return err
		}
		left := map[string]*treeRow[T]{}
		for i := range rows {
			left[rows[i].id] = &rows[i]
		}
		order := int64(0)
		var place func(parent *treeRow[T], places []treePlace, depth int) error
		place = func(parent *treeRow[T], places []treePlace, depth int) error {
			for _, p := range places {
				if t.maxDepth > 0 && depth > t.maxDepth {
					return inputError("_order", fmt.Sprintf("The tree can be %d levels deep at most.", t.maxDepth))
				}
				// Each row has one place, so none can end up below itself.
				row := left[p.idText()]
				if row == nil {
					return inputError("_order", "The tree has changed since you opened this page, so the order wasn't saved. Try again.")
				}
				delete(left, row.id)
				order++
				values := db.Values{t.order.Column: order}
				parentID := ""
				if parent != nil {
					parentID = parent.id
				}
				if row.parentID != parentID {
					values[t.parent.Column] = t.parentValue(parent)
				}
				if err := model.Update(ctx, &row.item, values); err != nil {
					return err
				}
				if err := place(row, p.Children, depth+1); err != nil {
					return err
				}
			}

			return nil
		}
		if err := place(nil, places, 1); err != nil {
			return err
		}
		if len(left) > 0 {
			return inputError("_order", "The tree has changed since you opened this page, so the order wasn't saved. Try again.")
		}

		return nil
	})
	if err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("admin."+res.routeName()+".index").With("status", res.title+": the order is saved.")
}

// parentValue returns the value of the parent field for a row below parent,
// or at the top without one.
func (t *Tree[T]) parentValue(parent *treeRow[T]) any {
	if parent == nil {
		if t.parent.Nullable {
			return nil
		}

		return reflect.Zero(t.parent.Type).Interface()
	}

	return reflect.ValueOf(parent.item).FieldByIndex(t.id.Index).Interface()
}

// withBelow adds the rows below the items, which a delete removes first.
func (res *ResourceOf[T]) withBelow(ctx context.Context, items []T) ([]T, error) {
	if res.tree == nil {
		return items, nil
	}
	rows, err := res.tree.rows(ctx)
	if err != nil {
		return nil, err
	}
	nodes := nest(rows)
	seen := map[string]bool{}
	var all []T
	for _, item := range items {
		id := valueText(reflect.ValueOf(item).FieldByIndex(res.tree.id.Index))
		for _, row := range below(nodes, id) {
			if !seen[row.id] {
				seen[row.id] = true
				all = append(all, row.item)
			}
		}
		if !seen[id] {
			seen[id] = true
			all = append(all, item)
		}
	}

	return all, nil
}

// parentOptions lists the rows that can be the parent of item: all but item
// and the rows below it, indented by depth.
func (t *Tree[T]) parentOptions(ctx context.Context, item *T) ([]Option, error) {
	rows, err := t.rows(ctx)
	if err != nil {
		return nil, err
	}
	root := Option{Value: "", Label: "None (at the top)"}
	if !t.parent.Nullable {
		root.Value = reflect.Zero(t.parent.Type).Interface()
	}
	options := []Option{root}
	except := ""
	if item != nil {
		except = valueText(reflect.ValueOf(*item).FieldByIndex(t.id.Index))
	}
	var walk func(nodes []*treeNode[T], depth int)
	walk = func(nodes []*treeNode[T], depth int) {
		for _, node := range nodes {
			if node.row.id == except {
				continue
			}
			label := ""
			if t.title != nil {
				label = display(reflect.ValueOf(node.row.item).FieldByIndex(t.title.Index))
			} else {
				label = "#" + node.row.id
			}
			options = append(options, Option{Value: reflect.ValueOf(node.row.item).FieldByIndex(t.id.Index).Interface(), Label: strings.Repeat("— ", depth) + label})
			walk(node.children, depth+1)
		}
	}
	walk(nest(rows), 0)

	return options, nil
}

// TreeParent adds a select for the parent of a row in a resource with a Tree.
// It lists the rows of the tree, indented, except the row itself and the rows
// below it, so that a row can't move below itself.
func (f *Form[T]) TreeParent(name string, title ...string) *FormField[T] {
	ff := f.Select(name, title...)
	ff.treeParent = true

	return ff
}

// linkTree connects the form's TreeParent to the tree.
func (res *ResourceOf[T]) linkTree() error {
	for _, ff := range res.form.fields {
		if !ff.treeParent {
			continue
		}
		if res.tree == nil {
			return fmt.Errorf("TreeParent %q needs the resource's Tree", ff.name)
		}
		if ff.field == nil || ff.field.Name != res.tree.parent.Name {
			return fmt.Errorf("TreeParent %q must be the tree's parent field %q", ff.name, res.tree.parent.Name)
		}
		tree := res.tree
		ff.itemOptions = tree.parentOptions
	}

	return nil
}
