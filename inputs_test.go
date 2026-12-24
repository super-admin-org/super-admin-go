package admin_test

import (
	"context"
	"maps"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/numeric"
	"go.laravel.com/schema"
	"go.laravel.com/storage"
	"go.laravel.com/webtest"

	admin "github.com/super-admin-org/super-admin-go"
)

// Venue has a field for each of the more particular inputs of a form.
type Venue struct {
	ID        int64
	Website   string
	Address   *string
	Phone     string
	Color     string
	Opens     string
	Closes    string
	Season    string
	Built     int64
	Fee       numeric.Decimal
	Share     float64
	Volume    int64
	Icon      string
	Zone      string
	Kind      string
	Perks     db.JSON[[]string]
	Rooms     db.JSON[[]string]
	Tags      db.JSON[[]string]
	Lanes     db.JSON[[]int64]
	Meta      db.JSON[map[string]string]
	Starts    date.Date
	Ends      date.Date
	DoorsAt   *time.Time
	LastAt    *time.Time
	Photos    db.JSON[[]string]
	Papers    db.JSON[[]string]
	CreatedAt time.Time
	UpdatedAt time.Time
}

func createVenuesTable(ctx context.Context) error {
	return schema.Create(ctx, "venues", func(table *schema.Blueprint) {
		table.ID()
		table.String("website")
		table.String("address").Nullable()
		table.String("phone")
		table.String("color")
		table.String("opens")
		table.String("closes")
		table.String("season")
		table.Integer("built")
		table.Decimal("fee", 10, 2)
		table.Double("share")
		table.Integer("volume")
		table.String("icon")
		table.String("zone")
		table.String("kind")
		table.JSON("perks")
		table.JSON("rooms")
		table.JSON("tags")
		table.JSON("lanes")
		table.JSON("meta")
		table.Date("starts")
		table.Date("ends")
		table.Timestamp("doors_at").Nullable()
		table.Timestamp("last_at").Nullable()
		table.JSON("photos")
		table.JSON("papers")
		table.Timestamps()
	})
}

func venueForm(f *admin.Form[Venue]) {
	f.URL("Website")
	f.IP("Address", "IP address")
	f.Phone("Phone")
	f.Color("Color")
	f.Divider("Hours")
	f.TimeRange("Opens", "Closes", "Opening hours")
	f.Month("Season")
	f.Year("Built")
	f.Currency("Fee").Symbol("€")
	f.Rate("Share").Range(0, 100)
	f.Slider("Volume").Range(0, 11)
	f.Icon("Icon")
	f.Timezone("Zone").Default("Asia/Dhaka")
	f.HTML("<em>Shown as it is</em>")
	f.Radio("Kind").Options(admin.Choice("hall", "Hall"), admin.Choice("park", "Park")).Buttons()
	f.Checkbox("Perks").Options(admin.Choice("wifi", "Wi-Fi"), admin.Choice("food", "Food")).Cards()
	f.Listbox("Rooms").Options(admin.Choice("a", "Room A"), admin.Choice("b", "Room B"), admin.Choice("c", "Room C"))
	f.Fieldset("Details", func(f *admin.Form[Venue]) {
		f.Tags("Tags").Options(admin.Choice("loud", "loud"))
		f.List("Lanes")
		f.KeyValue("Meta")
	}).Collapsed()
	f.DateRange("Starts", "Ends")
	f.DatetimeRange("DoorsAt", "LastAt")
	f.MultipleImage("Photos")
	f.MultipleFile("Papers").Directory("papers")
}

type venues struct {
	*laraveltest.Client
	uploads string
}

func openVenues(t *testing.T) *venues {
	t.Helper()

	v := &venues{uploads: t.TempDir()}
	v.Client = newPanelWith(t, laravel.Options{
		Packages: []laravel.Package{admin.New(admin.NewResource[Venue]("venues", "Venues").Form(venueForm))},
		Configure: func(cfg *config.Config, _ *config.Env) {
			cfg.Filesystems.Disks["local"] = config.LocalDisk{Root: t.TempDir()}
			cfg.Filesystems.Disks["public"] = config.LocalDisk{Root: v.uploads, Mount: "/storage", Public: true}
		},
	})
	createAdministrator(t, v.Client)
	logIn(v.Client, "root").AssertRedirect("/admin")

	return v
}

func (v *venues) form(changes url.Values) url.Values {
	form := url.Values{
		"website": {"https://example.com/hall"}, "address": {"2001:db8::1"}, "phone": {"+880 (17) 1234-5678"},
		"color": {"#3B82F6"}, "opens": {"09:30"}, "closes": {"22:00:30"}, "season": {"2026-12"}, "built": {"1998"},
		"fee": {"12.50"}, "share": {"7.5"}, "volume": {"11"}, "icon": {"icon-music"}, "zone": {"Asia/Dhaka"},
		"kind": {"park"}, "perks[]": {"food", "wifi"}, "rooms[]": {"c", "a"},
		"tags[]": {" loud ", "outdoor", "loud", ""}, "lanes[]": {"3", "", "1"},
		"meta[keys][]": {"floor", "", "seats"}, "meta[values][]": {"2", "", "40"},
		"starts": {"2026-12-01"}, "ends": {"2026-12-03"}, "doors_at": {"2026-12-01T18:00"}, "last_at": {"2026-12-03T23:00"},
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

func (v *venues) create(changes url.Values, files ...webtest.File) *webtest.Response {
	return v.From("/admin/venues/create").Upload("/admin/venues", v.form(changes), files...)
}

func (v *venues) venue(t *testing.T) Venue {
	t.Helper()

	venue, err := model.Query[Venue]().OrderBy("id").First(v.Context())
	if err != nil {
		t.Fatal(err)
	}

	return venue
}

func (v *venues) stored(t *testing.T) []string {
	t.Helper()

	var files []string
	for path, err := range storage.From(v.Context()).Disk("public").AllFiles(v.Context(), "") {
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, path)
	}
	slices.Sort(files)

	return files
}

func pdf(field, name string) webtest.File {
	return webtest.File{Field: field, Name: name, Content: []byte("%PDF-1.4\n" + name + "\n%%EOF")}
}

func TestEveryNewInputIsSaved(t *testing.T) {
	v := openVenues(t)

	v.create(nil, webtest.FakeImage("photos[]", "a.png", 4, 3), webtest.FakeImage("photos[]", "b.png", 4, 3), pdf("papers[]", "plan.pdf")).
		AssertRedirect("/admin/venues").AssertSee("Venues saved.")

	got := v.venue(t)
	if got.Website != "https://example.com/hall" || *got.Address != "2001:db8::1" || got.Phone != "+880 (17) 1234-5678" || got.Color != "#3B82F6" {
		t.Errorf("texts = %+v", got)
	}
	if got.Opens != "09:30" || got.Closes != "22:00:30" || got.Season != "2026-12" || got.Built != 1998 {
		t.Errorf("times = %q %q %q %d", got.Opens, got.Closes, got.Season, got.Built)
	}
	if !got.Fee.Equal(numeric.MustParse("12.50")) || got.Share != 7.5 || got.Volume != 11 || got.Icon != "icon-music" || got.Zone != "Asia/Dhaka" {
		t.Errorf("numbers = %v %v %v %q %q", got.Fee, got.Share, got.Volume, got.Icon, got.Zone)
	}
	if got.Kind != "park" || !slices.Equal(got.Perks.V, []string{"wifi", "food"}) || !slices.Equal(got.Rooms.V, []string{"a", "c"}) {
		t.Errorf("choices = %q %q %q", got.Kind, got.Perks.V, got.Rooms.V)
	}
	// Tags are trimmed and kept once, and empty items are left out.
	if !slices.Equal(got.Tags.V, []string{"loud", "outdoor"}) || !slices.Equal(got.Lanes.V, []int64{3, 1}) {
		t.Errorf("lists = %q %v", got.Tags.V, got.Lanes.V)
	}
	if !maps.Equal(got.Meta.V, map[string]string{"floor": "2", "seats": "40"}) {
		t.Errorf("meta = %v", got.Meta.V)
	}
	if got.Starts.String() != "2026-12-01" || got.Ends.String() != "2026-12-03" ||
		!got.DoorsAt.Equal(time.Date(2026, 12, 1, 18, 0, 0, 0, time.UTC)) || !got.LastAt.Equal(time.Date(2026, 12, 3, 23, 0, 0, 0, time.UTC)) {
		t.Errorf("ranges = %v %v %v %v", got.Starts, got.Ends, got.DoorsAt, got.LastAt)
	}
	if len(got.Photos.V) != 2 || !strings.HasPrefix(got.Photos.V[0], "images/") || len(got.Papers.V) != 1 || !strings.HasPrefix(got.Papers.V[0], "papers/") {
		t.Errorf("files = %q %q", got.Photos.V, got.Papers.V)
	}
	if files := v.stored(t); len(files) != 3 {
		t.Errorf("stored = %q", files)
	}

	v.Get("/admin/venues").AssertSee("floor: 2, seats: 40").AssertSee("loud, outdoor")
}

func TestTheNewInputsShowOnTheirPages(t *testing.T) {
	v := openVenues(t)

	v.Get("/admin/venues/create").AssertOK().
		AssertSeeHTML(`enctype="multipart/form-data"`).
		AssertSeeHTML(`type="url" id="website"`).
		AssertSeeHTML(`type="text" id="address"`).
		AssertSeeHTML(`type="tel" id="phone"`).
		AssertSeeHTML(`type="color" value="#000000"`).
		AssertSeeHTML(`<label for="opens" class="md:col-span-1 pt-2 text-sm font-medium text-gray-700">Opening hours`).
		AssertSeeHTML(`type="time" id="closes" name="closes" value="" aria-label="Closes"`).
		AssertSeeHTML(`type="month" id="season"`).
		AssertSeeHTML(`type="number" step="1" min="1" max="9999" id="built"`).
		AssertSeeHTML(`<span class="input-addon">€</span>`).
		AssertSeeHTML(`type="number" step="any" min="0" max="100" id="share"`).
		AssertSeeHTML(`<span class="input-addon">%</span>`).
		AssertSeeHTML(`type="range" id="volume" name="volume" min="0" max="11" step="1"`).
		AssertSeeHTML(`data-icon-picker`).
		AssertSeeHTML(`<option value="Asia/Dhaka" selected>Asia/Dhaka</option>`).
		AssertSeeHTML(`<em>Shown as it is</em>`).
		AssertSeeHTML(`<span class="text-xs font-semibold uppercase tracking-wide text-gray-500">Hours</span>`).
		AssertSeeHTML(`class="choice-buttons"`).
		AssertSeeHTML(`<input type="radio" name="kind" value="hall" class="peer sr-only"><span>Hall</span>`).
		AssertSeeHTML(`<input type="checkbox" name="perks[]" value="wifi" class="peer sr-only"><span>Wi-Fi</span>`).
		AssertSeeHTML(`data-listbox-filter`).
		AssertSeeHTML(`<details class="rounded-lg border border-gray-200/70 bg-white/40">`).
		AssertSeeHTML(`<datalist id="tags-options"><option value="loud">loud</option></datalist>`).
		AssertSeeHTML(`<template data-list-template>`).
		AssertSeeHTML(`name="meta[keys][]"`).
		AssertSeeHTML(`type="date" id="starts"`).
		AssertSeeHTML(`type="datetime-local" id="last_at"`).
		AssertSeeHTML(`name="photos[]" multiple`).
		AssertSeeHTML(`super-admin-form.js`)

	v.create(nil, webtest.FakeImage("photos[]", "a.png", 4, 3)).AssertRedirect("/admin/venues")
	got := v.venue(t)
	v.Get("/admin/venues/" + id(got.ID) + "/edit").AssertOK().
		AssertSeeHTML(`type="color" value="#3B82F6"`).
		AssertSeeHTML(`name="opens" value="09:30"`).
		AssertSeeHTML(`name="closes" value="22:00:30"`).
		AssertSeeHTML(`name="season" value="2026-12"`).
		AssertSeeHTML(`<input type="radio" name="kind" value="park" checked class="peer sr-only">`).
		AssertSeeHTML(`<input type="hidden" name="tags[]" value="outdoor">`).
		AssertSeeHTML(`name="lanes[]" value="3"`).
		AssertSeeHTML(`name="meta[keys][]" value="floor"`).
		AssertSeeHTML(`name="meta[values][]" value="40"`).
		AssertSeeHTML(`name="ends" value="2026-12-03"`).
		AssertSeeHTML(`name="_remove_photos[]" value="` + got.Photos.V[0] + `"`).
		AssertSeeHTML(`/storage/` + got.Photos.V[0])
	v.Get("/admin/venues/" + id(got.ID)).AssertOK().AssertSee("floor: 2, seats: 40").AssertDontSee("Shown as it is")
}

func TestTheNewInputsRefuseWrongValues(t *testing.T) {
	v := openVenues(t)

	for _, c := range []struct {
		field  string
		values url.Values
	}{
		{"website", url.Values{"website": {"ftp://example.com"}}},
		{"website", url.Values{"website": {"example"}}},
		{"address", url.Values{"address": {"999.1.1.1"}}},
		{"phone", url.Values{"phone": {"call me"}}},
		{"color", url.Values{"color": {"blue"}}},
		{"opens", url.Values{"opens": {"25:00"}}},
		{"closes", url.Values{"closes": {"09:00"}}},
		{"season", url.Values{"season": {"2026-13"}}},
		{"built", url.Values{"built": {"10000"}}},
		{"share", url.Values{"share": {"101"}}},
		{"volume", url.Values{"volume": {"12"}}},
		{"zone", url.Values{"zone": {"Mars/Base"}}},
		{"kind", url.Values{"kind": {"barn"}}},
		{"perks", url.Values{"perks[]": {"pool"}}},
		{"rooms", url.Values{"rooms[]": {"z"}}},
		{"tags", url.Values{"tags[]": {strings.Repeat("x", 256)}}},
		{"lanes", url.Values{"lanes[]": {"two"}}},
		{"meta", url.Values{"meta[keys][]": {"floor", "floor"}, "meta[values][]": {"1", "2"}}},
		{"meta", url.Values{"meta[keys][]": {""}, "meta[values][]": {"orphan"}}},
		{"ends", url.Values{"ends": {"2026-11-30"}}},
		{"last_at", url.Values{"last_at": {"2026-12-01T17:59"}}},
		{"starts", url.Values{"starts": {""}}},
	} {
		v.create(c.values).AssertRedirectBackWithErrors(c.field)
	}
	v.create(nil, pdf("photos[]", "plan.pdf")).AssertRedirectBackWithErrors("photos")

	v.AssertDatabaseCount("venues", 0)
	if files := v.stored(t); len(files) != 0 {
		t.Errorf("files = %q", files)
	}
	v.create(url.Values{"closes": {"09:00"}}).AssertSee("The closes can&#39;t be before the opens.")
}

func TestAnErrorKeepsTheTypedItems(t *testing.T) {
	v := openVenues(t)

	v.create(url.Values{"website": {""}, "tags[]": {"quiet"}, "lanes[]": {"8"}, "meta[keys][]": {"door"}, "meta[values][]": {"north"}}).
		AssertSee("The website field is required.").
		AssertSeeHTML(`<input type="hidden" name="tags[]" value="quiet">`).
		AssertSeeHTML(`name="lanes[]" value="8"`).
		AssertSeeHTML(`name="meta[keys][]" value="door"`).
		AssertSeeHTML(`name="meta[values][]" value="north"`).
		// The fieldset opens to show what went wrong.
		AssertSeeHTML(`<details class="rounded-lg border border-gray-200/70 bg-white/40" open>`)
}

func TestFilesOfAListAreKeptAddedAndRemoved(t *testing.T) {
	v := openVenues(t)
	v.create(nil, webtest.FakeImage("photos[]", "a.png", 4, 3), webtest.FakeImage("photos[]", "b.png", 4, 3)).AssertRedirect("/admin/venues")
	before := v.venue(t)
	page := "/admin/venues/" + id(before.ID)

	form := v.form(url.Values{"_method": {"PUT"}, "_remove_photos[]": {before.Photos.V[0], "images/elsewhere.png"}})
	v.From(page+"/edit").Upload(page, form, webtest.FakeImage("photos[]", "c.png", 4, 3)).AssertRedirect("/admin/venues")

	after := v.venue(t)
	if len(after.Photos.V) != 2 || after.Photos.V[0] != before.Photos.V[1] || slices.Contains(after.Photos.V, before.Photos.V[0]) {
		t.Errorf("photos = %q, were %q", after.Photos.V, before.Photos.V)
	}
	if got := v.stored(t); !slices.Equal(got, slices.Sorted(slices.Values(after.Photos.V))) {
		t.Errorf("stored = %q, want %q", got, after.Photos.V)
	}

	// An edit without uploads keeps the files.
	v.Put(page, v.form(nil)).AssertRedirect("/admin/venues")
	if got := v.venue(t); !slices.Equal(got.Photos.V, after.Photos.V) {
		t.Errorf("photos = %q, want %q", got.Photos.V, after.Photos.V)
	}

	v.Delete(page).AssertRedirect("/admin/venues")
	if files := v.stored(t); len(files) != 0 {
		t.Errorf("files after delete = %q", files)
	}
}
