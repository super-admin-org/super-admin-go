package admin_test

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	admin "github.com/super-admin-org/super-admin-go"
)

func TestDetailPagesShowValuesInMoreWays(t *testing.T) {
	res := admin.NewResource[Talk]("talks", "Talks").Grid(func(g *admin.Grid[Talk]) {
		g.Column("ID").Sortable()
		g.Column("Status").Using(map[string]string{"live": "On air"}, "Off air")
		g.Column("Public").Using(map[string]string{"true": "Open to all"})
	}).Show(func(s *admin.Show[Talk]) {
		s.Field("Status").Using(map[string]string{"live": "On air"})
		s.Field("Shout").Display(func(talk Talk) any { return "<b>" + talk.Title + "</b>" }).HTML()
		s.Field("Rank").FileSize()
		s.Field("Bytes").Display(func(Talk) any { return 1536 }).FileSize()
		s.Field("Data").Display(func(talk Talk) any { return map[string]any{"rank": talk.Rank} }).JSON()
		s.Field("Raw").Display(func(Talk) any { return `{"a":[1,2]}` }).JSON()
	})
	client := talksPanel(t, res, nil)

	alpha := find[Talk](t, client, "title", "Alpha")
	client.Get("/admin/talks/" + id(alpha.ID)).AssertOK().
		AssertSee("On air").
		AssertSeeHTML("<b>Alpha</b>").
		AssertSee("3 B").AssertSee("1.5 KB").
		AssertSeeHTML("<pre class=\"cell-code\">{\n  &#34;rank&#34;: 3\n}</pre>").
		AssertSeeHTML("<pre class=\"cell-code\">{\n  &#34;a&#34;: [\n    1,\n    2\n  ]\n}</pre>")

	client.Get("/admin/talks?_sort=id").AssertOK().
		AssertSee("On air").AssertSee("Off air").AssertSee("Open to all")
	// A value that isn't a key shows as it is.
	rows := exported(t, client, "_export=all&_sort=id")
	if got := rows[1][1] + "," + rows[2][1] + "," + rows[1][2] + "," + rows[2][2]; got != "On air,Off air,Open to all,No" {
		t.Errorf("exported %q", got)
	}
}

func TestMoreWidgets(t *testing.T) {
	client := newPanelWith(t, laravel.Options{Packages: []laravel.Package{
		admin.New(admin.NewPage("tour", "Tour", func(*web.Request) (admin.Widget, error) {
			return admin.Stack{
				admin.Callout{Title: "Heads up", Text: "<careful>"},
				admin.Callout{Style: "info", Text: "Info"},
				admin.Carousel{Title: "Venues", Height: 120, Slides: []admin.Slide{
					{Image: "/a.png", Caption: "Hall <A>"}, {Image: "/b.png"},
				}},
				admin.Carousel{},
				admin.Collapse{
					{Title: "First", Content: admin.Text("One")},
					{Title: "Second", Content: admin.HTML("<i>Two</i>"), Open: true},
				},
			}, nil
		})),
	}})
	createAdministrator(t, client)
	logIn(client, "root").AssertRedirect("/admin")

	page := client.Get("/admin/tour").AssertOK().
		AssertSeeHTML(`<div class="callout callout-danger">`).AssertSee("Heads up").AssertSeeHTML("&lt;careful&gt;").
		AssertSeeHTML(`<div class="callout callout-info">`).
		AssertSeeHTML(`aria-label="Venues"`).AssertSeeHTML(`alt="Hall &lt;A&gt;"`).AssertSeeHTML("height: 120px").
		AssertSeeHTML(`aria-label="2 of 2"`).AssertSeeHTML(`data-carousel-move="1"`).AssertSee("1 / 2").
		AssertSee("No pictures yet.").
		AssertSee("One").AssertSeeHTML("<i>Two</i>")
	if strings.Count(page.Body, `data-carousel-slide hidden`) != 1 {
		t.Error("the carousel doesn't show one picture")
	}
	if strings.Count(page.Body, "widget-collapse-item\" open") != 1 || strings.Count(page.Body, `<details name="collapse-`) != 2 {
		t.Error("the collapse doesn't open the second item only")
	}

	for name, w := range map[string]admin.Widget{
		"callout":  admin.Callout{Style: "dark"},
		"carousel": admin.Carousel{Height: -1},
		"collapse": admin.Collapse{{Content: admin.Alert{Style: "x"}}},
	} {
		if _, err := w.Render(client.Context()); err == nil {
			t.Errorf("%s rendered", name)
		}
	}
}

func TestTheTopBarShowsWidgets(t *testing.T) {
	client := newPanelWith(t, laravel.Options{Packages: []laravel.Package{
		admin.New(admin.NewResource[Event]("events", "Events")).Navbar(func(ctx context.Context) (admin.Navbar, error) {
			return admin.Navbar{
				Left:  []admin.Widget{admin.Text("Hello, " + admin.CurrentUser(ctx).Name)},
				Right: []admin.Widget{admin.HTML(`<a href="/">Website</a>`), admin.Alert{Style: "bad"}},
			}, nil
		}),
	}})
	client.Get("/admin/auth/login").AssertOK().AssertDontSee("Website")
	createAdministrator(t, client)
	logIn(client, "root").AssertRedirect("/admin")

	// A widget that fails is left out, and the page still opens.
	client.Get("/admin/events").AssertOK().
		AssertSeeHTML(`data-navbar="left"`).AssertSee("Hello, Root Admin").
		AssertSeeHTML(`data-navbar="right"><a href="/">Website</a></div>`)
}

// Message is the input of a form page.
type Message struct {
	Subject string
	Body    string
	Copies  int64
	Token   string
}

func TestAFormPageSendsItsInput(t *testing.T) {
	var sent []Message
	client := newPanelWith(t, laravel.Options{Packages: []laravel.Package{
		admin.New(admin.NewResource[Event]("events", "Events"), admin.NewForm("tools/message", "Message", admin.FormPage[Message]{
			Description: "Sends a <message>.",
			Form: func(f *admin.Form[Message]) {
				f.Text("Subject").Rules(rule.Required)
				f.Textarea("Body")
				f.Number("Copies").Default(int64(1)).Rules(rule.Min(1))
				f.Password("Token")
			},
			Fill: func(*web.Request) (Message, error) { return Message{Subject: "Hello"}, nil },
			Handle: func(_ *web.Request, m Message) (string, error) {
				if m.Subject == "no" {
					return "", admin.Refuse("Not this one.")
				}
				sent = append(sent, m)

				return "Sent.", nil
			},
			Submit:  "Send",
			Confirm: "Send it?",
		})),
	}})
	createAdministrator(t, client)
	logIn(client, "root").AssertRedirect("/admin")

	client.Get("/admin/tools/message").AssertOK().
		AssertSee("Sends a <message>.").AssertSeeHTML(`value="Hello"`).
		AssertSeeHTML(`action="http://example.com/admin/tools/message"`).AssertSeeHTML(`data-confirm="Send it?"`).
		AssertSee("Send")
	client.From("/admin/tools/message").Post("/admin/tools/message", url.Values{"subject": {""}, "copies": {"0"}}).
		AssertInvalid("subject", "copies")
	client.From("/admin/tools/message").Post("/admin/tools/message", url.Values{"subject": {"no"}, "body": {"B"}, "copies": {"1"}, "token": {"t"}}).
		AssertSee("Not this one.").AssertSeeHTML(`value="no"`)
	client.From("/admin/tools/message").Post("/admin/tools/message", url.Values{"subject": {"Hi"}, "body": {"There"}, "copies": {"2"}, "token": {"t0p"}}).
		AssertRedirect("/admin/tools/message").AssertSessionHas("status", "Sent.")
	// A Password input gives the hash, as in a resource's form.
	if len(sent) != 1 || sent[0].Subject != "Hi" || sent[0].Body != "There" || sent[0].Copies != 2 || !strings.HasPrefix(sent[0].Token, "$2y$") {
		t.Errorf("sent %+v", sent)
	}
	rows := logRows(t, client)
	post := rows[slices.IndexFunc(rows, func(row admin.OperationLog) bool { return row.Method == "POST" && strings.Contains(row.Input, `"Hi"`) })]
	if strings.Contains(post.Input, "t0p") || !strings.Contains(post.Input, `"token":"*****-filtered-out-*****"`) {
		t.Errorf("the log has %s", post.Input)
	}

	editor := editorOf(t, client, "GET", "/tools/message")
	editor.Get("/admin/tools/message").AssertOK()
	editor.Post("/admin/tools/message", url.Values{"subject": {"Hi"}, "copies": {"1"}}).AssertForbidden()
}

// Account and Profile are the inputs of the steps of a form.
type Account struct{ Email string }

type Profile struct {
	Name string
	Age  *int64
}

func TestStepsKeepTheirInputUntilTheLast(t *testing.T) {
	var done []string
	client := newPanelWith(t, laravel.Options{Packages: []laravel.Package{
		admin.New(admin.NewResource[Event]("events", "Events"), admin.NewSteps("join", "Join", func(_ *web.Request, steps admin.Steps) (string, error) {
			account, profile := admin.StepInput[Account](steps, "account"), admin.StepInput[Profile](steps, "profile")
			if profile.Name == "Nobody" {
				return "", admin.Refuse("Choose another name.")
			}
			done = append(done, account.Email+" "+profile.Name)
			if wrong := admin.StepInput[Account](steps, "profile"); wrong.Email != "" {
				t.Error("the wrong type gave a value")
			}

			return "Welcome, " + profile.Name + ".", nil
		},
			admin.Step("account", "Account", func(f *admin.Form[Account]) { f.Email("Email").Rules(rule.Required) }),
			admin.Step("profile", "Profile", func(f *admin.Form[Profile]) {
				f.Text("Name").Rules(rule.Required)
				f.Number("Age")
			}),
		)),
	}})
	createAdministrator(t, client)
	logIn(client, "root").AssertRedirect("/admin")

	client.Get("/admin/join").AssertOK().
		AssertSeeHTML(`aria-current="step"`).AssertSee("Account").AssertSee("Profile").
		AssertSeeHTML(`name="_step" value="account"`).AssertSeeHTML(`name="email"`).AssertSee("Next").AssertDontSee("Back")
	// A later step waits for the ones before it.
	client.Get("/admin/join?step=profile").AssertRedirect("/admin/join?step=account")
	client.Post("/admin/join", url.Values{"_step": {"profile"}, "name": {"Ada"}}).AssertRedirect("/admin/join?step=account")
	client.Post("/admin/join", url.Values{"_step": {"nope"}}).AssertNotFound()

	client.From("/admin/join").Post("/admin/join", url.Values{"_step": {"account"}, "email": {""}}).AssertInvalid("email")
	client.Post("/admin/join", url.Values{"_step": {"account"}, "email": {"ada@example.com"}}).AssertRedirect("/admin/join?step=profile")
	client.Get("/admin/join?step=profile").AssertOK().
		AssertSeeHTML(`name="_step" value="profile"`).AssertSeeHTML(`href="http://example.com/admin/join?step=account" class="glass-btn glass-btn-secondary">Back`).
		AssertSee("Submit").AssertSeeHTML("form-step-done")
	// Going back shows what the step had.
	client.Get("/admin/join?step=account").AssertOK().AssertSeeHTML(`value="ada@example.com"`)

	client.From("/admin/join?step=profile").Post("/admin/join", url.Values{"_step": {"profile"}, "name": {"Nobody"}, "age": {"1"}}).
		AssertSee("Choose another name.")
	client.Post("/admin/join", url.Values{"_step": {"profile"}, "name": {"Ada"}, "age": {"36"}}).
		AssertRedirect("/admin/join").AssertSessionHas("status", "Welcome, Ada.")
	if len(done) != 1 || done[0] != "ada@example.com Ada" {
		t.Errorf("done %v", done)
	}
	// The steps start again.
	client.Get("/admin/join?step=profile").AssertRedirect("/admin/join?step=account")
}
