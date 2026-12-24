package admin_test

import (
	"bytes"
	"context"
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/numeric"
	"go.laravel.com/schema"
	"go.laravel.com/storage"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/webtest"

	admin "github.com/super-admin-org/super-admin-go"
)

// Size is an enum whose String isn't what the database stores.
type Size int64

func (s Size) String() string { return [...]string{"none", "small", "large"}[s] }

type Category struct {
	ID   uuid.UUID
	Name string
}

// Product has a field for each input of the form builder.
type Product struct {
	ID         int64
	Name       string
	SKU        string `db:"sku"`
	About      *string
	Email      string
	Secret     string `json:"-"`
	Status     Status
	Size       Size
	Grade      *string
	Stock      int8
	Price      numeric.Decimal
	Weight     *float64
	Active     bool `db:",default"`
	Featured   bool
	Released   date.Date
	ExpiresAt  *time.Time
	CheckedAt  *time.Time
	Colors     db.JSON[[]string]
	Packs      db.JSON[[]int64]
	Source     string
	Cover      *string
	Manual     string
	CategoryID *uuid.UUID
	MakerID    int64
	CreatedAt  time.Time
	UpdatedAt  time.Time

	Category *Category `model:"belongs_to"`
	Maker    *Speaker  `model:"belongs_to,foreign_key=maker_id"`
	Topics   []Topic   `model:"belongs_to_many,table=product_topics"`
	Labels   []Label   `model:"belongs_to_many,table=product_labels"`
}

// Label has a key that isn't a number.
type Label struct {
	ID   uuid.UUID
	Name string
}

func createProductsTables(ctx context.Context) error {
	for _, table := range []struct {
		name  string
		build func(table *schema.Blueprint)
	}{
		{"categories", func(table *schema.Blueprint) { table.UUID("id").Primary(); table.String("name") }},
		{"labels", func(table *schema.Blueprint) { table.UUID("id").Primary(); table.String("name") }},
		{"products", func(table *schema.Blueprint) {
			table.ID()
			table.String("name")
			table.String("sku").Unique()
			table.Text("about").Nullable()
			table.String("email")
			table.String("secret")
			table.String("status")
			table.Integer("size")
			table.String("grade").Nullable()
			table.Integer("stock")
			table.Decimal("price", 12, 2)
			table.Double("weight").Nullable()
			table.Boolean("active").Default(true)
			table.Boolean("featured")
			table.Date("released")
			table.Timestamp("expires_at").Nullable()
			table.Timestamp("checked_at").Nullable()
			table.JSON("colors")
			table.JSON("packs")
			table.String("source")
			table.String("cover").Nullable()
			table.String("manual")
			table.UUID("category_id").Nullable()
			table.ForeignID("maker_id").References("speakers")
			table.Timestamps()
		}},
		{"product_topics", func(table *schema.Blueprint) { table.BigInteger("product_id"); table.BigInteger("topic_id") }},
		{"product_labels", func(table *schema.Blueprint) { table.BigInteger("product_id"); table.UUID("label_id") }},
	} {
		if err := schema.Create(ctx, table.name, table.build); err != nil {
			return err
		}
	}

	return nil
}

func productForm(f *admin.Form[Product]) {
	f.Display("ID")
	f.Display("Category.Name", "Current category")
	f.Display("Summary").Show(func(p Product) any { return p.Name + " <" + p.SKU + ">" })
	f.Text("Name").Placeholder("A short name").Default("Untitled")
	f.Text("SKU").Rules(rule.AlphaDash, rule.Max(12)).Unique().Help("Printed on the box.")
	f.Textarea("About")
	f.Email("Email")
	f.Password("Secret").Confirmed()
	f.Select("Status").Options(admin.Choice(Status("draft"), "Draft"), admin.Choice(Status("live"), "Live")).Default("draft")
	f.Radio("Size").Options(admin.Choice(Size(1), "Small"), admin.Choice(Size(2), "Large"))
	f.Radio("Grade").Options(admin.Choice("a", "A"), admin.Choice("b", "B"))
	f.Number("Stock").RulesFor(func(p Product) []validation.Rule {
		if p.ID == 0 {
			return []validation.Rule{rule.Min(1)}
		}

		return nil
	})
	f.Decimal("Price").Rules(rule.Min(0), rule.DecimalBetween(0, 2))
	f.Decimal("Weight")
	f.Switch("Active").Default(true)
	f.Checkbox("Featured")
	f.Date("Released")
	f.Date("ExpiresAt")
	f.Datetime("CheckedAt")
	f.Checkbox("Colors").Options(admin.Choice("red", "Red"), admin.Choice("blue", "Blue"))
	f.MultipleSelect("Packs").Options(admin.Choice(6, "Six"), admin.Choice(12, "Twelve"))
	f.Hidden("Source").Default("panel")
	f.Image("Cover").Rules(rule.Max(100))
	f.File("Manual").Directory("manuals")
	f.BelongsTo("Category", "Name")
	f.BelongsTo("Maker", "Name", "Made by")
	f.BelongsToMany("Topics", "Name")
	f.BelongsToMany("Labels", "Name")
}

type shop struct {
	*laraveltest.Client
	uploads  string
	private  string
	ada      Speaker
	tools    Category
	toys     Category
	topics   []Topic
	labels   []Label
	resource *admin.ResourceOf[Product]
}

// openShop has two categories, a maker, two topics, two labels, and a public
// disk in a temporary directory.
func openShop(t *testing.T, build func(f *admin.Form[Product])) *shop {
	t.Helper()

	s := &shop{uploads: t.TempDir(), private: t.TempDir()}
	s.resource = admin.NewResource[Product]("products", "Products").Columns("ID", "Name", "Price", "Released", "Colors").Form(build)
	s.Client = newPanelWith(t, laravel.Options{
		Packages: []laravel.Package{admin.New(s.resource)},
		Configure: func(cfg *config.Config, _ *config.Env) {
			cfg.Filesystems.Disks["public"] = config.LocalDisk{Root: s.uploads, Mount: "/storage", Public: true}
			cfg.Filesystems.Disks["local"] = config.LocalDisk{Root: s.private}
		},
	})
	createAdministrator(t, s.Client)
	logIn(s.Client, "root").AssertRedirect("/admin")

	ctx := s.Context()
	s.ada, s.tools, s.toys = Speaker{Name: "Ada"}, Category{Name: "Tools"}, Category{Name: "Toys"}
	s.topics, s.labels = []Topic{{Name: "Go"}, {Name: "SQL"}}, []Label{{Name: "Eco"}, {Name: "New"}}
	for _, err := range []error{
		model.Create(ctx, &s.ada), model.Create(ctx, &s.tools), model.Create(ctx, &s.toys),
		model.CreateMany(ctx, s.topics), model.CreateMany(ctx, s.labels),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}

	return s
}

func (s *shop) form(changes url.Values) url.Values {
	form := url.Values{
		"name": {"Hammer"}, "sku": {"HM-1"}, "about": {"Hits nails"}, "email": {"shop@example.com"},
		"secret": {"hammer-time"}, "secret_confirmation": {"hammer-time"},
		"status": {"live"}, "size": {"2"}, "grade": {"b"}, "stock": {"5"}, "price": {"19.95"}, "weight": {"1.5"},
		"active": {"0"}, "featured": {"0", "1"}, "released": {"2026-12-01"}, "expires_at": {"2027-01-31"},
		"checked_at": {"2026-12-02T08:15"}, "colors[]": {"blue", "red"}, "packs[]": {"12"}, "source": {"panel"},
		"category_id": {s.tools.ID.String()}, "maker_id": {id(s.ada.ID)},
		"topics[]": {id(s.topics[0].ID), id(s.topics[1].ID)}, "labels[]": {s.labels[1].ID.String()},
	}
	for name, values := range changes {
		if values == nil {
			delete(form, name)
		} else {
			form[name] = values
		}
	}

	return form
}

func (s *shop) product(t *testing.T) Product {
	t.Helper()

	product, err := model.Query[Product]().With("topics", "labels").OrderBy("id").First(s.Context())
	if err != nil {
		t.Fatal(err)
	}

	return product
}

func (s *shop) stored(t *testing.T) []string {
	t.Helper()

	var files []string
	for path, err := range storage.From(s.Context()).Disk("public").AllFiles(s.Context(), "") {
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, path)
	}
	slices.Sort(files)

	return files
}

// create saves the form with a manual, which every product needs.
func (s *shop) create(changes url.Values, files ...webtest.File) *webtest.Response {
	return s.From("/admin/products/create").Upload("/admin/products", s.form(changes), append(files, manual("guide.pdf"))...)
}

func manual(name string) webtest.File {
	return webtest.File{Field: "manual", Name: name, Content: []byte("%PDF-1.4\n" + name + "\n%%EOF")}
}

func TestEveryInputOfTheFormIsSaved(t *testing.T) {
	s := openShop(t, productForm)

	cover := webtest.FakeImage("cover", "a.png", 40, 30)
	cover.Name = "../../evil.php"
	s.create(nil, cover).AssertRedirect("/admin/products").AssertSee("Products saved.")

	p := s.product(t)
	if p.Name != "Hammer" || p.SKU != "HM-1" || *p.About != "Hits nails" || p.Email != "shop@example.com" || p.Source != "panel" {
		t.Errorf("texts = %+v", p)
	}
	if p.Status != "live" || p.Size != 2 || *p.Grade != "b" || p.Stock != 5 || *p.Weight != 1.5 || !p.Price.Equal(numeric.MustParse("19.95")) {
		t.Errorf("choices and numbers = %+v", p)
	}
	// The column's default is true, and the switch was off.
	if p.Active || !p.Featured {
		t.Errorf("active = %v, featured = %v", p.Active, p.Featured)
	}
	if p.Released.String() != "2026-12-01" || !p.ExpiresAt.Equal(time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC)) || !p.CheckedAt.Equal(time.Date(2026, 12, 2, 8, 15, 0, 0, time.UTC)) {
		t.Errorf("released = %v, expires = %v, checked = %v", p.Released, p.ExpiresAt, p.CheckedAt)
	}
	if !slices.Equal(p.Colors.V, []string{"red", "blue"}) || !slices.Equal(p.Packs.V, []int64{12}) {
		t.Errorf("colors = %v, packs = %v", p.Colors.V, p.Packs.V)
	}
	if !hash.Check("hammer-time", p.Secret) {
		t.Errorf("secret = %q", p.Secret)
	}
	if *p.CategoryID != s.tools.ID || p.MakerID != s.ada.ID || len(p.Topics) != 2 || len(p.Labels) != 1 || p.Labels[0].Name != "New" {
		t.Errorf("relationships = %v, %v, %v, %v", p.CategoryID, p.MakerID, p.Topics, p.Labels)
	}

	// The files have names of their own, and extensions from their contents.
	if !strings.HasPrefix(*p.Cover, "images/") || !strings.HasSuffix(*p.Cover, ".png") || strings.Contains(*p.Cover, "evil") {
		t.Errorf("cover = %q", *p.Cover)
	}
	if !strings.HasPrefix(p.Manual, "manuals/") || !strings.HasSuffix(p.Manual, ".pdf") {
		t.Errorf("manual = %q", p.Manual)
	}
	if got := s.stored(t); !slices.Equal(got, []string{*p.Cover, p.Manual}) {
		t.Errorf("files = %q", got)
	}
	s.Get("/storage/"+*p.Cover).AssertOK().AssertHeader("Content-Type", "image/png")
}

func TestTheCreatePageHasTheDefaults(t *testing.T) {
	s := openShop(t, productForm)

	s.Get("/admin/products/create").AssertOK().
		AssertSeeHTML(`enctype="multipart/form-data"`).
		AssertSeeHTML(`name="name" value="Untitled" placeholder="A short name"`).
		AssertSeeHTML(`<option value="draft" selected>Draft</option>`).
		AssertSeeHTML(`type="hidden" name="source" value="panel"`).
		AssertSeeHTML(`role="switch" id="active" name="active" value="1" checked`).
		AssertSeeHTML(`<input type="radio" name="size" value="2">`).
		AssertSeeHTML(`<input type="radio" name="grade" value="" checked> None`).
		AssertSeeHTML(`type="email" id="email"`).
		AssertSeeHTML(`type="password" id="secret_confirmation"`).
		AssertSeeHTML(`type="date" id="released"`).
		AssertSee("Printed on the box.").
		AssertDontSee("Current category")
}

func TestTheEditPageShowsEveryValue(t *testing.T) {
	s := openShop(t, productForm)
	s.create(nil, webtest.FakeImage("cover", "a.png", 4, 3)).AssertRedirect("/admin/products")
	p := s.product(t)

	s.Get("/admin/products/" + id(p.ID) + "/edit").AssertOK().
		AssertSee("Current category").
		AssertSee("Hammer <HM-1>").
		AssertSeeHTML(`value="19.95"`).
		AssertSeeHTML(`<option value="live" selected>Live</option>`).
		AssertSeeHTML(`<input type="radio" name="size" value="2" checked>`).
		AssertSeeHTML(`<input type="radio" name="grade" value="b" checked>`).
		AssertSeeHTML(`name="released" value="2026-12-01"`).
		AssertSeeHTML(`name="expires_at" value="2027-01-31"`).
		AssertSeeHTML(`name="checked_at" value="2026-12-02T08:15"`).
		AssertSeeHTML(`name="colors[]" value="red" checked`).
		AssertSeeHTML(`<option value="12" selected>Twelve</option>`).
		AssertSeeHTML(`<option value="6">Six</option>`).
		AssertSeeHTML(`<option value="` + s.tools.ID.String() + `" selected>Tools</option>`).
		AssertSeeHTML(`<option value="` + id(s.ada.ID) + `" selected>Ada</option>`).
		AssertSeeHTML(`name="topics[]" value="` + id(s.topics[1].ID) + `" checked`).
		AssertSeeHTML(`name="labels[]" value="` + s.labels[0].ID.String() + `" class`).
		AssertSeeHTML(`/storage/` + *p.Cover + `" alt="Cover"`).
		AssertSeeHTML(`name="_remove_cover"`).
		// A required file can be replaced, but not removed.
		AssertDontSeeHTML(`name="_remove_manual"`).
		AssertSee("Leave empty to keep the current password.").
		AssertDontSee(p.Secret)

	s.Get("/admin/products").AssertSee("19.95").AssertSee("2026-12-01").AssertSee("red, blue")
}

func TestAnEditKeepsWhatTheFormLeavesOut(t *testing.T) {
	s := openShop(t, productForm)
	s.create(nil, webtest.FakeImage("cover", "a.png", 4, 3)).AssertRedirect("/admin/products")
	before := s.product(t)
	page := "/admin/products/" + id(before.ID)

	s.Put(page, s.form(url.Values{
		"name": {"Mallet"}, "secret": {""}, "secret_confirmation": {""}, "about": {""}, "grade": {""}, "weight": {""},
		"expires_at": {""}, "checked_at": {""}, "colors[]": nil, "packs[]": nil, "topics[]": nil, "labels[]": {s.labels[0].ID.String()},
		"category_id": {""}, "created_at": {"2001-01-01T00:00"}, "id": {"77"}, "active": {"0", "1"}, "stock": {"0"},
	})).AssertRedirect("/admin/products")

	p := s.product(t)
	if p.ID != before.ID || p.Name != "Mallet" || p.Secret != before.Secret || !p.CreatedAt.Equal(before.CreatedAt) || !p.Active || p.Stock != 0 {
		t.Errorf("product = %+v", p)
	}
	if *p.Cover != *before.Cover || p.Manual != before.Manual || len(s.stored(t)) != 2 {
		t.Errorf("files = %q, %q, %q", *p.Cover, p.Manual, s.stored(t))
	}
	if p.About != nil || p.Grade != nil || p.Weight != nil || p.ExpiresAt != nil || p.CheckedAt != nil || p.CategoryID != nil {
		t.Errorf("empty fields = %+v", p)
	}
	if len(p.Colors.V) != 0 || len(p.Packs.V) != 0 || len(p.Topics) != 0 || len(p.Labels) != 1 || p.Labels[0].Name != "Eco" {
		t.Errorf("lists = %v, %v, %v, %v", p.Colors.V, p.Packs.V, p.Topics, p.Labels)
	}
}

func TestTheFormRefusesWrongValues(t *testing.T) {
	s := openShop(t, productForm)
	missing := uuid.New().String()

	for _, c := range []struct {
		field  string
		values url.Values
	}{
		{"name", url.Values{"name": {""}}},
		{"name", url.Values{"name": {strings.Repeat("x", 256)}}},
		{"sku", url.Values{"sku": {"no spaces"}}},
		{"sku", url.Values{"sku": {"much-too-long-for-it"}}},
		{"email", url.Values{"email": {"nobody"}}},
		{"secret", url.Values{"secret": {""}, "secret_confirmation": {""}}},
		{"secret", url.Values{"secret_confirmation": {"other"}}},
		{"status", url.Values{"status": {"gone"}}},
		{"status", url.Values{"status": {""}}},
		{"size", url.Values{"size": {"large"}}},
		{"size", url.Values{"size": nil}},
		{"grade", url.Values{"grade": {"z"}}},
		{"stock", url.Values{"stock": {"0"}}},
		{"stock", url.Values{"stock": {"200"}}},
		{"price", url.Values{"price": {"-1"}}},
		{"price", url.Values{"price": {"1.234"}}},
		{"price", url.Values{"price": {"cheap"}}},
		{"price", url.Values{"price": {""}}},
		{"released", url.Values{"released": {"soon"}}},
		{"released", url.Values{"released": {""}}},
		{"colors", url.Values{"colors[]": {"red", "pink"}}},
		{"packs", url.Values{"packs[]": {"7"}}},
		{"category_id", url.Values{"category_id": {missing}}},
		{"category_id", url.Values{"category_id": {"1 or 1=1"}}},
		{"maker_id", url.Values{"maker_id": {"999"}}},
		{"maker_id", url.Values{"maker_id": {""}}},
		{"topics", url.Values{"topics[]": {id(s.topics[0].ID), "999"}}},
		{"labels", url.Values{"labels[]": {missing}}},
	} {
		s.create(c.values).AssertRedirectBackWithErrors(c.field)
	}

	s.create(nil, webtest.File{Field: "cover", Name: "a.png", Content: []byte("<html><script>")}).AssertRedirectBackWithErrors("cover")
	s.create(nil, webtest.FakeFile("cover", "big.png", 200)).AssertRedirectBackWithErrors("cover")
	s.Post("/admin/products", s.form(nil)).AssertInvalid("manual")

	s.AssertDatabaseCount("products", 0)
	if files := s.stored(t); len(files) != 0 {
		t.Errorf("files = %q", files)
	}
}

func TestAnErrorKeepsTheInput(t *testing.T) {
	s := openShop(t, productForm)

	s.create(url.Values{"name": {""}, "status": {"live"}, "size": {"1"}, "colors[]": {"blue"}, "active": {"0"}}).
		AssertSee("The name field is required.").
		AssertSeeHTML(`<option value="live" selected>Live</option>`).
		AssertSeeHTML(`name="size" value="1" checked`).
		AssertSeeHTML(`name="colors[]" value="blue" checked`).
		AssertSeeHTML(`name="colors[]" value="red" class`).
		AssertSeeHTML(`name="active" value="1" class`).
		AssertSeeHTML(`<option value="` + s.tools.ID.String() + `" selected>Tools</option>`).
		AssertDontSee("hammer-time")
	// A chosen title names the field as it is written.
	s.create(url.Values{"maker_id": {""}}).AssertSee("The Made by field is required.")
}

func TestUniqueIgnoresTheRowItself(t *testing.T) {
	s := openShop(t, productForm)
	s.create(nil).AssertRedirect("/admin/products")
	first := s.product(t)

	s.create(nil).AssertRedirectBackWithErrors("sku")
	s.create(url.Values{"sku": {"HM-2"}}).AssertRedirect("/admin/products")
	s.Put("/admin/products/"+id(first.ID), s.form(nil)).AssertRedirect("/admin/products")
	s.Put("/admin/products/"+id(first.ID), s.form(url.Values{"sku": {"HM-2"}})).AssertInvalid("sku")
}

func TestFilesAreReplacedRemovedAndDeleted(t *testing.T) {
	s := openShop(t, productForm)
	s.create(nil, webtest.FakeImage("cover", "a.png", 4, 3)).AssertRedirect("/admin/products")
	first := s.product(t)
	page := "/admin/products/" + id(first.ID)
	put := func(changes url.Values) url.Values {
		form := s.form(changes)
		form.Set("_method", "PUT")

		return form
	}

	// An edit that fails keeps the old files and no new one.
	s.From(page+"/edit").Upload(page, put(url.Values{"name": {""}}), webtest.FakeImage("cover", "b.png", 5, 3)).AssertRedirectBackWithErrors("name")
	if got := s.stored(t); !slices.Equal(got, []string{*first.Cover, first.Manual}) {
		t.Errorf("files after an error = %q", got)
	}

	s.Upload(page, put(nil), webtest.FakeImage("cover", "b.png", 5, 3), manual("second.pdf")).AssertRedirect("/admin/products")
	second := s.product(t)
	if got := s.stored(t); *second.Cover == *first.Cover || !slices.Equal(got, []string{*second.Cover, second.Manual}) {
		t.Errorf("files after a replacement = %q", got)
	}

	// Another product uses the same manual, so the file has to stay.
	s.create(url.Values{"sku": {"HM-2"}}).AssertRedirect("/admin/products")
	other := find[Product](t, s.Client, "sku", "HM-2")
	deleteFile := other.Manual
	if err := model.Update(s.Context(), &other, db.Values{"manual": second.Manual}); err != nil {
		t.Fatal(err)
	}
	if err := storage.Use("public").Delete(s.Context(), deleteFile); err != nil {
		t.Fatal(err)
	}

	// A required file isn't removed, whatever the request says.
	s.Put(page, s.form(url.Values{"_remove_cover": {"1"}, "_remove_manual": {"1"}})).AssertRedirect("/admin/products")
	third := s.product(t)
	if got := s.stored(t); third.Cover != nil || third.Manual != second.Manual || !slices.Equal(got, []string{second.Manual}) {
		t.Errorf("cover = %v, files after a removal = %q", third.Cover, got)
	}

	s.Delete(page).AssertRedirect("/admin/products")
	if got := s.stored(t); !slices.Equal(got, []string{second.Manual}) {
		t.Errorf("files = %q, want the one that another row uses", got)
	}
	s.Post("/admin/products/selected", url.Values{"_method": {"DELETE"}, "ids[]": {id(other.ID)}}).AssertRedirect("/admin/products")
	if got := s.stored(t); len(got) != 0 {
		t.Errorf("files after deleting every row = %q", got)
	}
}

func TestAFailedSaveKeepsNothing(t *testing.T) {
	s := openShop(t, func(f *admin.Form[Product]) {
		f.Text("Name")
		f.File("Manual")
		// The choices offer a maker that doesn't exist.
		f.BelongsTo("Maker", "Name").OptionsFrom(func(context.Context) ([]admin.Option, error) {
			return []admin.Option{admin.Choice(999, "Nobody")}, nil
		})
		f.BelongsToMany("Topics", "Name")
	})

	s.create(url.Values{"maker_id": {"999"}}).AssertRedirectBackWithErrors("_form").AssertSee("Nothing was saved")
	s.AssertDatabaseCount("products", 0).AssertDatabaseCount("product_topics", 0)
	if files := s.stored(t); len(files) != 0 {
		t.Errorf("files = %q", files)
	}
}

func TestAValueThatIsNoLongerAChoiceStays(t *testing.T) {
	s := openShop(t, productForm)
	s.create(nil).AssertRedirect("/admin/products")
	p := s.product(t)
	if err := model.Update(s.Context(), &p, db.Values{"status": "archived", "colors": db.NewJSON([]string{"green", "red"})}); err != nil {
		t.Fatal(err)
	}
	page := "/admin/products/" + id(p.ID)

	s.Get(page + "/edit").AssertSeeHTML(`<option value="archived" selected>archived</option>`).AssertSeeHTML(`value="green" checked`)
	s.Put(page, s.form(url.Values{"status": {"archived"}, "colors[]": {"green"}})).AssertRedirect("/admin/products")
	if p = s.product(t); p.Status != "archived" || !slices.Equal(p.Colors.V, []string{"green"}) {
		t.Errorf("status = %q, colors = %v", p.Status, p.Colors.V)
	}
	// After it was changed, it can't be chosen again.
	s.Put(page, s.form(nil)).AssertRedirect("/admin/products")
	s.Put(page, s.form(url.Values{"status": {"archived"}})).AssertInvalid("status")
}

func TestBelongsToOffersEveryRow(t *testing.T) {
	s := openShop(t, func(f *admin.Form[Product]) { f.Text("Name"); f.BelongsTo("Maker", "Name") })
	many := make([]Speaker, 50)
	for i := range many {
		many[i].Name = fmt.Sprintf("Maker %02d", i)
	}
	if err := model.CreateMany(s.Context(), many); err != nil {
		t.Fatal(err)
	}

	body := s.Get("/admin/products/create").AssertOK().Body
	if got := strings.Count(body, "<option"); got != 52 {
		t.Errorf("%d options, want 50 makers, Ada, and the empty one", got)
	}
	if strings.Contains(body, "multipart") {
		t.Error("a form without files is sent as multipart")
	}
}

func TestAnUploadOnAPrivateDiskGetsASignedLink(t *testing.T) {
	private := filepath.Join(t.TempDir(), "private")
	client := newPanelWith(t, laravel.Options{
		Packages: []laravel.Package{admin.New(admin.NewResource[Talk]("talks", "Talks").
			Grid(func(g *admin.Grid[Talk]) { g.Column("ID"); g.Column("Cover").File("vault") }).
			Form(func(f *admin.Form[Talk]) {
				f.Text("Title")
				f.Text("Status")
				f.Datetime("StartsAt")
				f.File("Cover").Disk("vault").Directory("papers").Rules(rule.Mimes("pdf"))
			}))},
		Configure: func(cfg *config.Config, _ *config.Env) {
			cfg.Filesystems.Disks["vault"] = config.LocalDisk{Root: private, Mount: "/vault"}
			cfg.Filesystems.Disks["local"] = config.LocalDisk{Root: private}
		},
	})
	createAdministrator(t, client)
	logIn(client, "root").AssertRedirect("/admin")

	file := manual("paper.pdf")
	file.Field = "cover"
	form := url.Values{"title": {"Keynote"}, "status": {"live"}, "starts_at": {"2026-12-24T10:00"}}
	client.Upload("/admin/talks", form, webtest.FakeImage("cover", "a.png", 2, 2)).AssertInvalid("cover")
	client.Upload("/admin/talks", form, file).AssertRedirect("/admin/talks")
	talk := find[Talk](t, client, "title", "Keynote")

	body := client.Get("/admin/talks").AssertOK().AssertSeeHTML("signature=").Body
	_, link, _ := strings.Cut(body, `/vault/`)
	link, _, _ = strings.Cut(link, `"`)
	client.Get("/vault/" + strings.ReplaceAll(link, "&amp;", "&")).AssertOK().AssertSee("paper.pdf")
	client.Get("/vault/" + *talk.Cover).AssertNotFound()
}

func TestAnAdminChangesTheirAvatar(t *testing.T) {
	s := openShop(t, productForm)
	root := find[admin.User](t, s.Client, "username", "root")
	setting := url.Values{"_method": {"PUT"}, "name": {"Root Admin"}}

	s.Get("/admin").AssertDontSeeHTML("object-cover")
	s.Upload("/admin/auth/setting", setting, webtest.File{Field: "avatar", Name: "a.png", Content: []byte("no image")}).AssertInvalid("avatar")
	s.Upload("/admin/auth/setting", setting, webtest.FakeImage("avatar", "me.png", 20, 20)).AssertRedirect("/admin/auth/setting")
	first := find[admin.User](t, s.Client, "username", "root").Avatar
	if first == nil || !strings.HasPrefix(*first, "images/") || !slices.Equal(s.stored(t), []string{*first}) {
		t.Fatalf("avatar = %v, files = %q", first, s.stored(t))
	}
	s.Get("/admin").AssertSeeHTML(`/storage/` + *first + `" alt="" class="w-10 h-10 rounded-full`)

	// The users page changes it too, and a save without a file keeps it.
	page, user := "/admin/auth/users/"+id(root.ID), url.Values{"_method": {"PUT"}, "username": {"root"}, "name": {"Root"}, "roles[]": {id(find[admin.Role](t, s.Client, "slug", "administrator").ID)}}
	s.Post(page, user).AssertRedirect("/admin/auth/users")
	if kept := find[admin.User](t, s.Client, "username", "root").Avatar; kept == nil || *kept != *first {
		t.Errorf("avatar = %v", kept)
	}
	s.Upload(page, user, webtest.FakeImage("avatar", "new.png", 21, 20)).AssertRedirect("/admin/auth/users")
	second := find[admin.User](t, s.Client, "username", "root").Avatar
	if *second == *first || !slices.Equal(s.stored(t), []string{*second}) {
		t.Errorf("avatar = %q, files = %q", *second, s.stored(t))
	}
	user.Set("_remove_avatar", "1")
	s.Post(page, user).AssertRedirect("/admin/auth/users")
	if removed := find[admin.User](t, s.Client, "username", "root").Avatar; removed != nil || len(s.stored(t)) != 0 {
		t.Errorf("avatar = %v, files = %q", removed, s.stored(t))
	}

	// A new account with a picture, which goes away with the account.
	s.Upload("/admin/auth/users", url.Values{
		"username": {"pic"}, "name": {"Pic"}, "password": {"secret-password"}, "password_confirmation": {"secret-password"},
	}, webtest.FakeImage("avatar", "p.png", 3, 3)).AssertRedirect("/admin/auth/users")
	pic := find[admin.User](t, s.Client, "username", "pic")
	if pic.Avatar == nil || len(s.stored(t)) != 1 {
		t.Errorf("avatar = %v, files = %q", pic.Avatar, s.stored(t))
	}
	s.Delete("/admin/auth/users/" + id(pic.ID)).AssertRedirect("/admin/auth/users")
	if len(s.stored(t)) != 0 {
		t.Errorf("files = %q", s.stored(t))
	}
}

func TestTheUploadLimitComesFromTheEnvironment(t *testing.T) {
	big := webtest.File{Field: "manual", Name: "big.pdf", Content: append([]byte("%PDF-1.4\n"), bytes.Repeat([]byte("x"), 17<<20)...)}
	// Each panel closes before the next one opens, because a test holds its
	// database in a transaction.
	for limit, refused := range map[string]bool{"16": true, "20": false} {
		t.Run(limit, func(t *testing.T) {
			client := newPanelWith(t, laravel.Options{
				Packages: []laravel.Package{admin.New(admin.NewResource[Product]("products", "Products").Form(func(f *admin.Form[Product]) { f.File("Manual") }))},
			}, laraveltest.Env(map[string]string{"ADMIN_UPLOAD_LIMIT": limit}))
			createAdministrator(t, client)
			logIn(client, "root")

			// An accepted form still can't be saved, since the row lacks its
			// other columns.
			if status := client.Upload("/admin/products", nil, big).Status; (status == 413) != refused {
				t.Errorf("a file of 17 MB gets status %d", status)
			}
		})
	}
}
