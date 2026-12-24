package admin

import (
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"slices"

	"go.laravel.com/routing"
	"go.laravel.com/urls"
	"go.laravel.com/web"
)

// buildInputForm builds a form whose input is a struct of its own, rather than
// a row of a table, such as the form of an action. owner names it in errors.
func buildInputForm[I any](owner, disk string, build func(f *Form[I])) (*Form[I], error) {
	fields, err := structFields(reflect.TypeFor[I]())
	if err != nil {
		return nil, fmt.Errorf("%s: %w", owner, err)
	}
	form := newForm[I](fields, disk)
	build(form)
	if err := form.checkFields(); err != nil {
		return nil, fmt.Errorf("%s: %w", owner, err)
	}
	for _, ff := range form.fields {
		if ff.links != nil || ff.nest != nil || ff.uploads() || ff.unique || ff.shown != nil {
			return nil, fmt.Errorf("the form of %s can't have the input %s of %q: it saves to a table or a disk", owner, ff.input, ff.name)
		}
	}

	return form, nil
}

// readInput validates the request with the form's rules and returns its input.
func readInput[I any](r *web.Request, form *Form[I]) (I, error) {
	var input I
	in, err := form.read(r, nil)
	if err != nil {
		return input, err
	}
	v := reflect.ValueOf(&input).Elem()
	for _, c := range in.columns {
		v.FieldByIndex(c.field.Index).Set(c.value)
	}

	return input, nil
}

// passwordNames returns the password inputs of the form, which the session
// doesn't keep after a mistake.
func (f *Form[T]) passwordNames() []string {
	var names []string
	for _, ff := range f.fields {
		if ff.field != nil && ff.input == "password" {
			names = append(names, ff.name, ff.name+"_confirmation")
		}
	}

	return names
}

// secretNames returns the inputs of the form that the operation log leaves
// out.
func (f *Form[T]) secretNames() []string {
	var names []string
	for _, ff := range f.fields {
		if ff.field != nil && (ff.input == "password" || ff.field.Secret) {
			names = append(names, ff.field.Column)
		}
	}

	return names
}

// FormPage is a page with a form whose input isn't a row of a table, such as
// a message to send or the settings of a service. I is the type of the input,
// a struct whose fields Form adds inputs for, as for a resource's form.
type FormPage[I any] struct {
	// Description is a text above the form.
	Description string
	Form        func(f *Form[I])
	// Fill returns the values the form shows at first. Without it, the form
	// shows the defaults of its fields.
	Fill func(r *web.Request) (I, error)
	// Handle runs with input that passed the form's rules, and returns the
	// message the admin sees. It can return Refuse to show the admin why
	// nothing happened.
	Handle func(r *web.Request, input I) (string, error)
	// Submit is the text of the button. The default is "Submit".
	Submit string
	// Confirm is a question the admin answers before the form is sent.
	Confirm string
}

// NewForm returns a page with a form under /admin/<slug>. Pass it to New with
// the resources:
//
//	admin.New(posts(), admin.NewForm("newsletter", "Newsletter", admin.FormPage[Newsletter]{
//		Form: func(f *admin.Form[Newsletter]) {
//			f.Text("Subject").Rules(rule.Required)
//			f.Textarea("Body").Rules(rule.Required)
//		},
//		Handle: func(r *web.Request, letter Newsletter) (string, error) {
//			return "The newsletter is on its way.", send(r, letter)
//		},
//	}))
//
// The admin needs the permissions to open it, GET, and to send it, POST.
func NewForm[I any](slug, title string, p FormPage[I]) Resource {
	return &pageOfForm[I]{slug: slug, title: title, FormPage: p}
}

type pageOfForm[I any] struct {
	FormPage[I]
	slug, title string
	form        *Form[I]
}

func (p *pageOfForm[I]) Slug() string    { return p.slug }
func (p *pageOfForm[I]) Title() string   { return p.title }
func (p *pageOfForm[I]) icon() string    { return "icon-edit" }
func (p *pageOfForm[I]) disks() []string { return nil }

func (p *pageOfForm[I]) check(cfg Config) (err error) {
	if err := checkSlug("form page", p.slug); err != nil {
		return err
	}
	owner := fmt.Sprintf("the form page %q", p.slug)
	if p.Form == nil || p.Handle == nil {
		return fmt.Errorf("%s needs Form and Handle", owner)
	}
	p.form, err = buildInputForm(owner, cfg.UploadDisk, p.Form)

	return err
}

func (p *pageOfForm[I]) secretInputs() []string { return p.form.secretNames() }

func (p *pageOfForm[I]) passwordInputs() []string { return p.form.passwordNames() }

func (p *pageOfForm[I]) routes(route *routing.Router) {
	route.Get("/"+p.slug, p.show).Name(p.slug + ".index")
	route.Post("/"+p.slug, p.send).Name(p.slug + ".store")
}

// shownForm is a form that isn't a resource's, as a page shows it.
type shownForm struct {
	Title, Description string
	Action             string
	Fields             []formField
	Submit, Confirm    string
	// Steps are the steps of NewSteps, Back links to the step before, and
	// Step is the key of the step that the form sends.
	Steps []shownStep
	Back  string
	Step  string
}

func (p *pageOfForm[I]) show(r *web.Request) *web.Response {
	var input *I
	if p.Fill != nil {
		filled, err := p.Fill(r)
		if err != nil {
			return web.Fail(err)
		}
		input = &filled
	}
	fields, err := p.form.show(r, input)
	if err != nil {
		return web.Fail(err)
	}
	action, err := urls.Route(r, "admin."+p.slug+".store")
	if err != nil {
		return web.Fail(err)
	}

	return viewPage(r, "form-page", shownForm{
		Title: p.title, Description: p.Description, Action: action, Fields: fields,
		Submit: cmp.Or(p.Submit, "Submit"), Confirm: p.Confirm,
	})
}

func (p *pageOfForm[I]) send(r *web.Request) *web.Response {
	input, err := readInput(r, p.form)
	if err != nil {
		return web.Fail(err)
	}
	message, err := p.Handle(r, input)
	if refused, ok := errors.AsType[*refusal](err); ok {
		return web.Invalid("_form", refused.message)
	}
	if err != nil {
		return web.Fail(err)
	}
	back := web.RedirectRoute("admin." + p.slug + ".index")
	if message != "" {
		back = back.With("status", message)
	}

	return back
}

// FormStep is one form of NewSteps. Make it with Step.
type FormStep interface {
	about() (key, title string)
	build(owner, disk string) error
	fields(ctx context.Context, stored any) ([]formField, error)
	read(r *web.Request) (any, error)
	// load returns the step's input that the session keeps.
	load(r *web.Request, key string) (any, bool)
	secretNames() []string
	passwordNames() []string
}

// Step returns a step of NewSteps: its key, which the step's URL has, its
// title, and its form. I is the type of its input.
func Step[I any](key, title string, build func(f *Form[I])) FormStep {
	return &formStep[I]{key: key, title: title, build_: build}
}

type formStep[I any] struct {
	key, title string
	build_     func(f *Form[I])
	form       *Form[I]
}

func (s *formStep[I]) about() (string, string) { return s.key, s.title }

func (s *formStep[I]) build(owner, disk string) (err error) {
	owner = fmt.Sprintf("the step %q of %s", s.key, owner)
	switch {
	case !actionKey.MatchString(s.key):
		return fmt.Errorf("%s: the key must have lowercase letters, digits, and dashes", owner)
	case s.title == "":
		return fmt.Errorf("%s has no title", owner)
	case s.build_ == nil:
		return fmt.Errorf("%s has no form", owner)
	}
	s.form, err = buildInputForm(owner, disk, s.build_)

	return err
}

func (s *formStep[I]) fields(ctx context.Context, stored any) ([]formField, error) {
	input, _ := stored.(I)
	if stored == nil {
		return s.form.show(ctx, nil)
	}

	return s.form.show(ctx, &input)
}

func (s *formStep[I]) read(r *web.Request) (any, error) { return readInput(r, s.form) }

func (s *formStep[I]) load(r *web.Request, key string) (any, bool) {
	return r.Session().Value[I](key)
}

func (s *formStep[I]) secretNames() []string { return s.form.secretNames() }

func (s *formStep[I]) passwordNames() []string { return s.form.passwordNames() }

// Steps holds the inputs of the steps of NewSteps. Read one with StepInput.
type Steps struct{ inputs map[string]any }

// StepInput returns the input of the step with the key. It is the zero value
// when the key or the type is not the step's.
func StepInput[I any](steps Steps, key string) I {
	input, _ := steps.inputs[key].(I)

	return input
}

// NewSteps returns a page under /admin/<slug> whose forms the admin fills in
// one after another. The session keeps the input of each step until the last
// one, when done runs with all of them, and returns the message the admin
// sees. done can return Refuse to show the admin why nothing happened.
//
//	admin.NewSteps("onboarding", "Onboarding", func(r *web.Request, steps admin.Steps) (string, error) {
//		account := admin.StepInput[Account](steps, "account")
//		profile := admin.StepInput[Profile](steps, "profile")
//
//		return "Welcome, " + profile.Name + ".", create(r, account, profile)
//	},
//		admin.Step("account", "Account", func(f *admin.Form[Account]) { f.Email("Email").Rules(rule.Required) }),
//		admin.Step("profile", "Profile", func(f *admin.Form[Profile]) { f.Text("Name").Rules(rule.Required) }),
//	)
//
// The admin needs the permissions to open it, GET, and to send each step,
// POST.
func NewSteps(slug, title string, done func(r *web.Request, steps Steps) (string, error), steps ...FormStep) Resource {
	return &stepsPage{slug: slug, title: title, done: done, steps: steps}
}

type stepsPage struct {
	slug, title string
	done        func(r *web.Request, steps Steps) (string, error)
	steps       []FormStep
}

// shownStep is a step as the row of steps above the form shows it.
type shownStep struct {
	Number      int
	Title       string
	URL         string
	Done, Now   bool
	Unavailable bool
}

func (p *stepsPage) Slug() string    { return p.slug }
func (p *stepsPage) Title() string   { return p.title }
func (p *stepsPage) icon() string    { return "icon-list-ol" }
func (p *stepsPage) disks() []string { return nil }

func (p *stepsPage) check(cfg Config) error {
	if err := checkSlug("steps page", p.slug); err != nil {
		return err
	}
	owner := fmt.Sprintf("the steps page %q", p.slug)
	if p.done == nil || len(p.steps) < 2 {
		return fmt.Errorf("%s needs a done function and two steps or more", owner)
	}
	keys := map[string]bool{}
	for _, step := range p.steps {
		if err := step.build(owner, cfg.UploadDisk); err != nil {
			return err
		}
		key, _ := step.about()
		if keys[key] {
			return fmt.Errorf("%s has two steps with the key %q", owner, key)
		}
		keys[key] = true
	}

	return nil
}

func (p *stepsPage) passwordInputs() []string {
	var names []string
	for _, step := range p.steps {
		names = append(names, step.passwordNames()...)
	}

	return names
}

func (p *stepsPage) secretInputs() []string {
	var names []string
	for _, step := range p.steps {
		names = append(names, step.secretNames()...)
	}

	return names
}

func (p *stepsPage) routes(route *routing.Router) {
	route.Get("/"+p.slug, p.show).Name(p.slug + ".index")
	route.Post("/"+p.slug, p.send).Name(p.slug + ".store")
}

// sessionKey is where the session keeps a step's input. A slug may have dots,
// which the session reads as nesting, so it is encoded.
func (p *stepsPage) sessionKey(step FormStep) string {
	key, _ := step.about()

	return "admin_steps." + base64.RawURLEncoding.EncodeToString([]byte(p.slug)) + "." + key
}

// stored returns the inputs that the session keeps, by step.
func (p *stepsPage) stored(r *web.Request) []any {
	inputs := make([]any, len(p.steps))
	for i, step := range p.steps {
		if input, ok := step.load(r, p.sessionKey(step)); ok {
			inputs[i] = input
		}
	}

	return inputs
}

// stepURL returns the page's URL that opens a step.
func (p *stepsPage) stepURL(r *web.Request, step FormStep) (string, error) {
	page, err := urls.Route(r, "admin."+p.slug+".index")
	if err != nil {
		return "", err
	}
	key, _ := step.about()

	return page + "?" + url.Values{"step": {key}}.Encode(), nil
}

// open returns the index of the step to show: the one the request names, but
// not past the first step without input.
func (p *stepsPage) open(key string, stored []any) int {
	at := max(slices.IndexFunc(p.steps, func(step FormStep) bool { k, _ := step.about(); return k == key }), 0)
	if missing := slices.Index(stored, nil); missing >= 0 && missing < at {
		return missing
	}

	return at
}

func (p *stepsPage) show(r *web.Request) *web.Response {
	stored := p.stored(r)
	at := p.open(r.URL.Query().Get("step"), stored)
	if key, _ := p.steps[at].about(); r.URL.Query().Has("step") && r.URL.Query().Get("step") != key {
		link, err := p.stepURL(r, p.steps[at])
		if err != nil {
			return web.Fail(err)
		}

		return web.Redirect(link)
	}
	fields, err := p.steps[at].fields(r, stored[at])
	if err != nil {
		return web.Fail(err)
	}
	page := shownForm{Title: p.title, Fields: fields, Submit: "Next"}
	if page.Action, err = urls.Route(r, "admin."+p.slug+".store"); err != nil {
		return web.Fail(err)
	}
	page.Step, _ = p.steps[at].about()
	if at == len(p.steps)-1 {
		page.Submit = "Submit"
	}
	if at > 0 {
		if page.Back, err = p.stepURL(r, p.steps[at-1]); err != nil {
			return web.Fail(err)
		}
	}
	reachable := true
	for i, step := range p.steps {
		_, title := step.about()
		shown := shownStep{Number: i + 1, Title: title, Done: stored[i] != nil && i != at, Now: i == at, Unavailable: !reachable}
		if reachable && i != at {
			if shown.URL, err = p.stepURL(r, step); err != nil {
				return web.Fail(err)
			}
		}
		reachable = reachable && stored[i] != nil
		page.Steps = append(page.Steps, shown)
	}

	return viewPage(r, "form-page", page)
}

func (p *stepsPage) send(r *web.Request) *web.Response {
	var form struct {
		Step string `json:"_step"`
	}
	if err := r.BindInto(&form); err != nil {
		return web.Fail(err)
	}
	at := slices.IndexFunc(p.steps, func(step FormStep) bool { k, _ := step.about(); return k == form.Step })
	if at < 0 {
		return web.Abort(404)
	}
	stored := p.stored(r)
	if missing := slices.Index(stored, nil); missing >= 0 && missing < at {
		link, err := p.stepURL(r, p.steps[missing])
		if err != nil {
			return web.Fail(err)
		}

		return web.Redirect(link)
	}
	input, err := p.steps[at].read(r)
	if err != nil {
		return web.Fail(err)
	}
	r.Session().Put(p.sessionKey(p.steps[at]), input)
	if at < len(p.steps)-1 {
		link, err := p.stepURL(r, p.steps[at+1])
		if err != nil {
			return web.Fail(err)
		}

		return web.Redirect(link)
	}

	steps := Steps{inputs: map[string]any{}}
	stored[at] = input
	for i, step := range p.steps {
		key, _ := step.about()
		steps.inputs[key] = stored[i]
	}
	message, err := p.done(r, steps)
	if refused, ok := errors.AsType[*refusal](err); ok {
		return web.Invalid("_form", refused.message)
	}
	if err != nil {
		return web.Fail(err)
	}
	for _, step := range p.steps {
		r.Session().Forget(p.sessionKey(step))
	}
	back := web.RedirectRoute("admin." + p.slug + ".index")
	if message != "" {
		back = back.With("status", message)
	}

	return back
}
