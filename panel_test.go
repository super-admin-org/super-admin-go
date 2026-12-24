package admin_test

import (
	"cmp"
	"context"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"testing"
	"testing/fstest"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/mysql"
	"go.laravel.com/db/postgres"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/hash"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/schema"
	"go.laravel.com/webtest"

	admin "github.com/super-admin-org/super-admin-go"
)

type Status string

// Event has one field of each kind the documentation lists as supported.
type Event struct {
	ID        int64
	Name      string
	Notes     string
	Subtitle  *string
	Status    Status
	Seats     int64
	Level     int8
	Stock     uint32
	Limit     *int64
	Price     float64
	Discount  *float64
	Public    bool
	StartsAt  time.Time
	EndsAt    *time.Time
	CreatedAt time.Time
	UpdatedAt time.Time
}

func createEventsTable(ctx context.Context) error {
	return schema.Create(ctx, "events", func(table *schema.Blueprint) {
		table.ID()
		table.String("name")
		table.Text("notes")
		table.String("subtitle").Nullable()
		table.String("status")
		table.BigInteger("seats")
		table.Integer("level")
		table.BigInteger("stock")
		table.BigInteger("limit").Nullable()
		table.Double("price")
		table.Double("discount").Nullable()
		table.Boolean("public")
		table.Timestamp("starts_at")
		table.Timestamp("ends_at").Nullable()
		table.Timestamps()
	})
}

// newPanel starts an application with the panel installed. It uses SQLite in
// memory unless ADMIN_TEST_DATABASE_URL names another database.
func newPanel(t *testing.T, views fs.FS, with ...laraveltest.Option) *laraveltest.Client {
	t.Helper()

	return newPanelWith(t, laravel.Options{
		Views:    views,
		Packages: []laravel.Package{admin.New(admin.NewResource[Event]("events", "Events"))},
	}, with...)
}

func newPanelWith(t *testing.T, options laravel.Options, with ...laraveltest.Option) *laraveltest.Client {
	t.Helper()

	// A test database is migrated once for all tests, so every panel has the
	// same migrations.
	options.Migrations = []db.Migration{
		{Name: "2026_12_16_000000_create_events_table", Run: createEventsTable},
		{Name: "2026_12_16_000001_create_talks_tables", Run: createTalksTables},
		{Name: "2026_12_16_000002_create_products_tables", Run: createProductsTables},
		{Name: "2026_12_17_000000_create_venues_table", Run: createVenuesTable},
		{Name: "2026_12_17_000001_create_members_table", Run: createMembersTable},
		{Name: "2026_12_17_000002_create_orders_tables", Run: createOrdersTables},
		{Name: "2026_12_18_000000_create_genres_tables", Run: createGenresTables},
	}
	if options.Configure == nil {
		// Uploads go to a folder that is deleted after the test.
		uploads, private := t.TempDir(), t.TempDir()
		options.Configure = func(cfg *config.Config, _ *config.Env) {
			cfg.Filesystems.Disks["public"] = config.LocalDisk{Root: uploads, Mount: "/storage", Public: true}
			cfg.Filesystems.Disks["local"] = config.LocalDisk{Root: private}
		}
	}
	options.Drivers = []db.Driver{sqlite.Driver, postgres.Driver, mysql.Driver}
	with = append([]laraveltest.Option{
		laraveltest.Env(map[string]string{
			"DATABASE_URL":   cmp.Or(os.Getenv("ADMIN_TEST_DATABASE_URL"), "sqlite::memory:"),
			"SESSION_DRIVER": "memory",
			"CACHE_STORE":    "memory",
			"BCRYPT_ROUNDS":  "4",
		}),
		laraveltest.RefreshDatabase,
	}, with...)

	return laraveltest.New(t, options, with...)
}

func createAdmin(t *testing.T, client *laraveltest.Client, username string) admin.User {
	t.Helper()

	password, err := hash.Make(client.Context(), "secret-password")
	if err != nil {
		t.Fatal(err)
	}
	user := admin.User{Username: username, Password: password, Name: "Root Admin"}
	if err := model.Create(client.Context(), &user); err != nil {
		t.Fatal(err)
	}

	return user
}

// createAdministrator creates the account root with the Administrator role,
// which admin:install gives to the accounts that exist before it.
func createAdministrator(t *testing.T, client *laraveltest.Client) {
	t.Helper()

	createAdmin(t, client, "root")
	client.Command("admin:install").AssertSuccessful()
}

func logIn(client *laraveltest.Client, username string) *webtest.Response {
	return client.Post("/admin/auth/login", url.Values{"username": {username}, "password": {"secret-password"}})
}

func signedInPanel(t *testing.T) *laraveltest.Client {
	t.Helper()

	client := newPanel(t, nil)
	createAdministrator(t, client)
	logIn(client, "root").AssertRedirect("/admin")

	return client
}

func eventForm(changes map[string]string) url.Values {
	form := url.Values{
		"name": {"Launch"}, "notes": {"Bring cake"}, "subtitle": {"A party"}, "status": {"open"},
		"seats": {"120"}, "level": {"3"}, "stock": {"7"}, "limit": {"50"},
		"price": {"19.95"}, "discount": {"2.5"}, "public": {"0", "1"},
		"starts_at": {"2026-12-24T18:30"}, "ends_at": {"2026-12-24T23:00"},
	}
	for name, value := range changes {
		form.Set(name, value)
	}

	return form
}

func firstEvent(t *testing.T, client *laraveltest.Client) Event {
	t.Helper()

	event, err := model.Query[Event]().First(client.Context())
	if err != nil {
		t.Fatal(err)
	}

	return event
}

func TestEveryDocumentedFieldTypeIsSaved(t *testing.T) {
	client := signedInPanel(t)

	client.Post("/admin/events", eventForm(nil)).AssertRedirect("/admin/events").AssertSee("Events saved.")

	event := firstEvent(t, client)
	if event.Name != "Launch" || event.Notes != "Bring cake" || event.Status != "open" || !event.Public {
		t.Errorf("text and checkbox fields = %+v", event)
	}
	if event.Subtitle == nil || *event.Subtitle != "A party" {
		t.Errorf("subtitle = %v", event.Subtitle)
	}
	if event.Seats != 120 || event.Level != 3 || event.Stock != 7 || event.Price != 19.95 {
		t.Errorf("number fields = %+v", event)
	}
	if event.Limit == nil || *event.Limit != 50 || event.Discount == nil || *event.Discount != 2.5 {
		t.Errorf("nullable numbers = %v, %v", event.Limit, event.Discount)
	}
	if want := time.Date(2026, 12, 24, 18, 30, 0, 0, time.UTC); !event.StartsAt.Equal(want) {
		t.Errorf("starts_at = %v, want %v", event.StartsAt, want)
	}
	if want := time.Date(2026, 12, 24, 23, 0, 0, 0, time.UTC); event.EndsAt == nil || !event.EndsAt.Equal(want) {
		t.Errorf("ends_at = %v, want %v", event.EndsAt, want)
	}
}

func TestEmptyNullableFieldsAreStoredAsNull(t *testing.T) {
	client := signedInPanel(t)
	empty := map[string]string{"subtitle": "", "limit": "", "discount": "", "ends_at": ""}

	client.Post("/admin/events", eventForm(empty)).AssertRedirect("/admin/events").AssertSee("Events saved.")
	event := firstEvent(t, client)
	if event.Subtitle != nil || event.Limit != nil || event.Discount != nil || event.EndsAt != nil {
		t.Fatalf("nullable fields = %+v", event)
	}

	path := fmt.Sprintf("/admin/events/%d", event.ID)
	client.Put(path, eventForm(nil)).AssertRedirect("/admin/events")
	client.Put(path, eventForm(empty)).AssertRedirect("/admin/events")
	event = firstEvent(t, client)
	if event.Subtitle != nil || event.Limit != nil || event.Discount != nil || event.EndsAt != nil {
		t.Fatalf("nullable fields after an update = %+v", event)
	}
}

func TestTheEditFormKeepsEveryValue(t *testing.T) {
	client := signedInPanel(t)
	client.Post("/admin/events", eventForm(nil)).AssertRedirect("/admin/events")
	event := firstEvent(t, client)

	client.Get(fmt.Sprintf("/admin/events/%d/edit", event.ID)).
		AssertOK().
		AssertSeeHTML(`name="status" value="open"`).
		AssertSeeHTML(`name="price" value="19.95"`).
		AssertSeeHTML(`name="limit" value="50"`).
		AssertSeeHTML(`name="starts_at" value="2026-12-24T18:30"`).
		AssertSeeHTML(`name="ends_at" value="2026-12-24T23:00"`).
		AssertSeeHTML(`step="any"`)
}

func TestInvalidFieldValuesAreRejected(t *testing.T) {
	client := signedInPanel(t)

	for field, value := range map[string]string{
		"name": "", "status": "", "seats": "many", "level": "300", "stock": "-1", "price": "cheap", "starts_at": "soon",
	} {
		client.From("/admin/events/create").
			Post("/admin/events", eventForm(map[string]string{field: value})).
			AssertRedirectBackWithErrors(field)
	}
	for _, field := range []string{"seats", "price", "starts_at"} {
		client.From("/admin/events/create").
			Post("/admin/events", eventForm(map[string]string{field: ""})).
			AssertRedirectBackWithErrors(field)
	}

	client.AssertDatabaseCount("events", 0)
}

func TestAnApplicationViewReplacesThePackageView(t *testing.T) {
	views := fstest.MapFS{
		"vendor/admin/login.html": {Data: []byte(`<h1>Our own login for {{.Title}}</h1>`)},
	}

	newPanel(t, views).Get("/admin/auth/login").AssertOK().AssertSeeHTML("<h1>Our own login for Super Admin</h1>")
	newPanel(t, nil).Get("/admin/auth/login").AssertOK().AssertDontSee("Our own login")
}
