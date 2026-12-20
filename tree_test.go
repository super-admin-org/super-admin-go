package admin_test

import (
	"context"
	"encoding/json"
	"net/url"
	"slices"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/schema"

	admin "github.com/super-admin-org/super-admin-go"
)

// Genre is a row of a tree whose top rows have the parent 0.
type Genre struct {
	ID       int64
	ParentID int64
	Order    int64
	Title    string
}

// Folder is a row of a tree whose top rows have no parent.
type Folder struct {
	ID       int64
	ParentID *int64
	Order    int64
	Name     string
}

func createGenresTables(ctx context.Context) error {
	err := schema.Create(ctx, "genres", func(table *schema.Blueprint) {
		table.ID()
		table.BigInteger("parent_id").Default(0)
		table.Integer("order").Default(0)
		table.String("title")
	})
	if err != nil {
		return err
	}

	return schema.Create(ctx, "folders", func(table *schema.Blueprint) {
		table.ID()
		table.BigInteger("parent_id").Nullable()
		table.Integer("order").Default(0)
		table.String("name")
	})
}

// genresPanel makes the tree Fruit > Apple > Green apple, Fruit > Pear,
// and Vegetables, and returns the panel with the rows by title.
func genresPanel(t *testing.T, res *admin.ResourceOf[Genre]) (*laraveltest.Client, map[string]Genre) {
	t.Helper()

	client := newPanelWith(t, laravel.Options{Packages: []laravel.Package{admin.New(res)}})
	createAdministrator(t, client)
	logIn(client, "root").AssertRedirect("/admin")
	ctx := client.Context()
	rows := map[string]Genre{}
	add := func(title string, parent string, order int64) {
		row := Genre{Title: title, ParentID: rows[parent].ID, Order: order}
		if err := model.Create(ctx, &row); err != nil {
			t.Fatal(err)
		}
		rows[title] = row
	}
	add("Fruit", "", 1)
	add("Apple", "Fruit", 2)
	add("Green apple", "Apple", 3)
	add("Pear", "Fruit", 4)
	add("Vegetables", "", 5)

	return client, rows
}

// place is a row in the order the tree page sends.
type place struct {
	ID       string  `json:"id"`
	Children []place `json:"children"`
}

func orderOf(t *testing.T, places ...place) url.Values {
	t.Helper()

	encoded, err := json.Marshal(places)
	if err != nil {
		t.Fatal(err)
	}

	return url.Values{"_order": {string(encoded)}}
}

func TestATreeShowsAndOrdersRows(t *testing.T) {
	var deleted []string
	res := admin.NewResource[Genre]("genres", "Genres").Tree(func(tree *admin.Tree[Genre]) {
		tree.MaxDepth(3)
	}).Deleting(func(_ context.Context, c *Genre) error {
		deleted = append(deleted, c.Title)
		return nil
	}).Form(func(f *admin.Form[Genre]) {
		f.TreeParent("ParentID", "Parent")
		f.Text("Title")
	})
	client, rows := genresPanel(t, res)
	fruit, apple, green, pear, veg := rows["Fruit"], rows["Apple"], rows["Green apple"], rows["Pear"], rows["Vegetables"]

	page := client.Get("/admin/genres").AssertOK().
		AssertSeeHTML(`data-menu-tree data-tree-text-ids`).AssertSeeHTML(`data-menu-save`).
		AssertSeeHTML(`href="http://example.com/admin/genres/create"`).
		AssertSeeHTML(`<span class="dd-content">Green apple</span>`).
		AssertSee("Delete this row and every row below it?")
	if at := strings.Index(page.Body, ">Apple<"); at < 0 || at > strings.Index(page.Body, ">Green apple<") || strings.Index(page.Body, ">Pear<") > strings.Index(page.Body, ">Vegetables<") {
		t.Error("the tree isn't in order")
	}

	// Vegetables moves to the top, Pear below it, and Green apple below Fruit.
	client.Put("/admin/genres", orderOf(t,
		place{ID: id(veg.ID), Children: []place{{ID: id(pear.ID)}}},
		place{ID: id(fruit.ID), Children: []place{{ID: id(apple.ID)}, {ID: id(green.ID)}}},
	)).AssertRedirect("/admin/genres").AssertSessionHas("status", "Genres: the order is saved.")
	for title, want := range map[string][2]int64{
		"Vegetables": {0, 1}, "Pear": {veg.ID, 2}, "Fruit": {0, 3}, "Apple": {fruit.ID, 4}, "Green apple": {fruit.ID, 5},
	} {
		client.AssertDatabaseHas("genres", db.Values{"title": title, "parent_id": want[0], "order": want[1]})
	}

	// An order without every row, with a row twice, or too deep is refused.
	for name, order := range map[string]url.Values{
		"missing": orderOf(t, place{ID: id(veg.ID)}),
		"twice":   orderOf(t, place{ID: id(veg.ID), Children: []place{{ID: id(veg.ID)}}}, place{ID: id(fruit.ID)}, place{ID: id(apple.ID)}, place{ID: id(green.ID)}, place{ID: id(pear.ID)}),
		"deep": orderOf(t, place{ID: id(veg.ID), Children: []place{{ID: id(pear.ID), Children: []place{{ID: id(fruit.ID), Children: []place{
			{ID: id(apple.ID)}}}}}}}, place{ID: id(green.ID)}),
		"broken": {"_order": {"[{"}},
	} {
		t.Run(name, func(t *testing.T) {
			client.From("/admin/genres").Put("/admin/genres", order).AssertInvalid("_order")
		})
	}
	client.AssertDatabaseHas("genres", db.Values{"title": "Vegetables", "parent_id": 0, "order": 1})

	// The parent can't be the row or a row below it.
	edit := client.Get("/admin/genres/" + id(fruit.ID) + "/edit").AssertOK().
		AssertSeeHTML(`>None (at the top)</option>`).AssertSeeHTML(`>— Pear</option>`)
	if strings.Contains(edit.Body, ">— Apple</option>") || strings.Contains(edit.Body, ">Fruit</option>") {
		t.Error("the parent can be the row or a row below it")
	}
	client.From("/admin/genres/"+id(fruit.ID)+"/edit").Put("/admin/genres/"+id(fruit.ID), url.Values{"parent_id": {id(apple.ID)}, "title": {"Fruit"}}).
		AssertInvalid("parent_id")
	client.Put("/admin/genres/"+id(apple.ID), url.Values{"parent_id": {id(veg.ID)}, "title": {"Apple"}}).AssertRedirect("/admin/genres")
	client.AssertDatabaseHas("genres", db.Values{"title": "Apple", "parent_id": veg.ID})

	// Deleting a row deletes the rows below it, the deepest first.
	client.From("/admin/genres").Delete("/admin/genres/" + id(fruit.ID)).AssertRedirect("/admin/genres")
	if !slices.Equal(deleted, []string{"Green apple", "Fruit"}) {
		t.Errorf("deleted %v", deleted)
	}
	client.AssertDatabaseMissing("genres", db.Values{"title": "Green apple"})
	client.AssertDatabaseHas("genres", db.Values{"title": "Apple"})

	// An admin who may only look sees no Save button and can't save.
	editor := editorOf(t, client, "GET", "/genres*")
	editor.Get("/admin/genres").AssertOK().AssertDontSeeHTML("data-menu-save>").AssertSeeHTML("dd-fixed")
	editor.Put("/admin/genres", orderOf(t, place{ID: id(veg.ID)})).AssertForbidden()
}

func TestATreeWithoutParentsHasNil(t *testing.T) {
	client := newPanelWith(t, laravel.Options{Packages: []laravel.Package{admin.New(
		admin.NewResource[Folder]("folders", "Folders").Tree(func(tree *admin.Tree[Folder]) {
			tree.Title("Name").Branch(func(f Folder) any { return "<" + f.Name + ">" }).DisableCreate().DisableRefresh()
		}).Form(func(f *admin.Form[Folder]) {
			f.TreeParent("ParentID")
			f.Text("Name")
		}),
	)}})
	createAdministrator(t, client)
	logIn(client, "root").AssertRedirect("/admin")
	ctx := client.Context()
	docs := Folder{Name: "Docs"}
	if err := model.Create(ctx, &docs); err != nil {
		t.Fatal(err)
	}
	drafts := Folder{Name: "Drafts", ParentID: &docs.ID}
	if err := model.Create(ctx, &drafts); err != nil {
		t.Fatal(err)
	}

	client.Get("/admin/folders").AssertOK().
		AssertSeeHTML("&lt;Drafts&gt;").AssertDontSeeHTML("/admin/folders/create").AssertDontSee("Refresh")
	client.Get("/admin/folders/create").AssertOK().AssertSeeHTML(`<option value="" selected>None (at the top)</option><option value="1">Docs</option><option value="2">— Drafts</option>`).AssertDontSeeHTML(`<option value="">—</option>`)
	client.Post("/admin/folders", url.Values{"parent_id": {""}, "name": {"Top"}}).AssertRedirect("/admin/folders")
	client.AssertDatabaseHas("folders", db.Values{"name": "Top", "parent_id": nil})

	top := find[Folder](t, client, "name", "Top")
	client.Put("/admin/folders", orderOf(t, place{ID: id(drafts.ID)}, place{ID: id(docs.ID), Children: []place{{ID: id(top.ID)}}})).
		AssertRedirect("/admin/folders")
	client.AssertDatabaseHas("folders", db.Values{"name": "Drafts", "parent_id": nil, "order": 1})
	client.AssertDatabaseHas("folders", db.Values{"name": "Top", "parent_id": docs.ID, "order": 3})
}

func TestActionsOnDetailPagesAndTheirMessages(t *testing.T) {
	client := talksPanel(t, admin.NewResource[Talk]("talks", "Talks").Grid(func(g *admin.Grid[Talk]) {
		g.Column("Title")
		admin.RowAction(g, admin.Action[Talk, admin.NoInput]{
			Key: "feature", Title: "Feature", Detail: true, Alert: true,
			Handle: func(_ context.Context, talks []Talk, _ admin.NoInput) (string, error) {
				return talks[0].Title + " is featured.", nil
			},
		})
		admin.RowAction(g, admin.Action[Talk, Rename]{
			Key: "copy", Title: "Copy", Detail: true,
			Form: func(f *admin.Form[Rename]) { f.Text("Title") },
			Handle: func(ctx context.Context, talks []Talk, in Rename) (string, error) {
				return "Copied.", model.Update(ctx, &talks[0], db.Values{"title": in.Title})
			},
			Then: func(_ context.Context, talks []Talk) string { return "/admin/talks?copied=" + id(talks[0].ID) },
		})
		admin.RowAction(g, admin.Action[Talk, admin.NoInput]{
			Key: "plain", Title: "Plain",
			Handle: func(context.Context, []Talk, admin.NoInput) (string, error) { return "Done.", nil },
		})
	}), nil)
	alpha := find[Talk](t, client, "title", "Alpha")
	show := "/admin/talks/" + id(alpha.ID)

	client.Get(show).AssertOK().
		AssertSeeHTML(`form="action-feature" name="ids[]" value="` + id(alpha.ID) + `"`).
		AssertSeeHTML(`id="action-copy-modal"`).AssertDontSeeHTML(`form="action-plain"`)

	// From the detail page, the action goes back to it, and Alert opens a dialog.
	client.From(show).Post("/admin/talks/actions/feature", url.Values{"ids[]": {id(alpha.ID)}}).
		AssertRedirect(show).AssertSessionHas("toast", "Alpha is featured.").AssertSessionHas("toast_alert", true).
		AssertSeeHTML(`data-toast-alert`).AssertSee("Alpha is featured.")

	// Then opens another page, and the message is a note.
	client.From(show).Post("/admin/talks/actions/copy", url.Values{"ids[]": {id(alpha.ID)}, "title": {"Alpha 2"}}).
		AssertRedirect("/admin/talks?copied="+id(alpha.ID)).AssertSessionHas("toast", "Copied.").
		AssertSeeHTML(`data-toast>`).AssertDontSeeHTML("data-toast-alert")
	client.Get("/admin/talks").AssertDontSeeHTML("data-toast")

	// From the list, it goes back to the list.
	client.From("/admin/talks?_sort=title").Post("/admin/talks/actions/plain", url.Values{"ids[]": {id(alpha.ID)}}).
		AssertRedirect("/admin/talks?_sort=title")
}
