package admin

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
)

// Manual is the help that a page of the panel shows under its content: what
// the page is for, the pages to fill in before it, and its steps. Each text has
// an English and a Bangla version; the Panel settings choose which ones show.
// A Bangla text left empty shows the English one.
//
// The panel has a manual for each of its own pages, and one for the list, the
// form, and the detail page of every resource. Admin.Manual replaces one or
// adds one for a page of the application:
//
//	admin.New(posts()).Manual("posts/form", admin.Manual{
//		Title:   "Posts: form",
//		English: "Write a post. It shows on the website once it is published.",
//		Bangla:  "একটি পোস্ট লিখুন। প্রকাশ করার পরে এটি ওয়েবসাইটে দেখাবে।",
//		Steps: []admin.ManualStep{
//			{Target: "#title", English: "Type the title.", Bangla: "শিরোনাম লিখুন।"},
//			{Target: "#status", English: "Choose Published to show the post.", Bangla: "পোস্ট দেখাতে Published বেছে নিন।"},
//		},
//		Needs: []admin.ManualNeed{
//			{Page: "categories", English: "A post belongs to a category.", Bangla: "প্রতিটি পোস্ট একটি ক্যাটাগরির অংশ।"},
//		},
//	})
type Manual struct {
	// Title names the page in the Panel settings, where an admin can hide
	// its manual. It is the page's title when empty.
	Title string
	// English and Bangla say what the page is for.
	English, Bangla string
	// Steps are the steps of the page, in order.
	Steps []ManualStep
	// Needs are the pages to fill in before this one, such as the
	// permissions before the roles.
	Needs []ManualNeed
	// Docs is the page of the full manual, with pictures: a path under
	// https://super-admin.org/go/manual/, such as "users", or a full URL.
	// It is the manual of lists, forms or detail pages when empty.
	Docs string
}

// ManualStep is one step of a page.
type ManualStep struct {
	// Target is a CSS selector of the part of the page that the step is
	// about, such as "#title" or "[data-grid-create]". The button "Show the
	// steps on the page" puts the step's number there, and a step whose
	// target isn't on the page is left out. A step without Target always
	// shows.
	Target          string
	English, Bangla string
}

// ManualNeed is a page to fill in before the page of the manual.
type ManualNeed struct {
	// Page is the path of the page in the panel, such as "auth/permissions".
	Page string
	// English and Bangla say why the page comes first.
	English, Bangla string
}

// ManualSite is where the full manual is.
const ManualSite = "https://super-admin.org/"

const (
	manualSetting         = "manual"
	manualLanguageSetting = "manual_language"
	manualHiddenSetting   = "manual_hidden"
)

var (
	manualChoice = choice{
		key: manualSetting, label: "User manual",
		help: "The box under each page that explains its steps.",
		options: []Option{
			{Value: "show", Label: "Show: every page has its manual"},
			{Value: "hide", Label: "Hide: no page shows a manual"},
		},
	}
	manualLanguageChoice = choice{
		key: manualLanguageSetting, label: "Language of the user manual",
		help: "The language of the manuals' texts.",
		options: []Option{
			{Value: "english", Label: "English"},
			{Value: "bangla", Label: "Bangla (বাংলা)"},
			{Value: "both", Label: "Both: English, then Bangla"},
		},
	}
)

// Manual sets the manual of a page of the panel, in place of the one the
// panel has. page is the page's path in the panel, as in its link, except
// that the form of a resource is "<slug>/form", for both its create and its
// edit page, and its detail page is "<slug>/show". The dashboard is
// "dashboard" and the login page is "auth/login".
func (a *Admin) Manual(page string, m Manual) *Admin {
	a.ownManuals = append(a.ownManuals, pageManual{page: page, manual: m})

	return a
}

// Manual sets the manual of one of the extension's pages, as Admin.Manual
// does. The application's own manual of the page wins.
func (e *Registrar) Manual(page string, m Manual) {
	e.manuals = append(e.manuals, pageManual{page: page, manual: m})
}

type pageManual struct {
	page   string
	manual Manual
}

// manualPage returns the key of a page's manual from its route's URI.
func manualPage(uri, prefix string) string {
	path := strings.Trim(uri, "/")
	if prefix != "" {
		rest, ok := strings.CutPrefix(path, prefix)
		if !ok || (rest != "" && rest[0] != '/') {
			return ""
		}
		path = strings.Trim(rest, "/")
	}
	if path == "" {
		return "dashboard"
	}
	parts := strings.Split(path, "/")
	last := len(parts) - 1
	param := func(part string) bool { return strings.HasPrefix(part, "{") }
	switch {
	case last > 0 && parts[last] == "create":
		return strings.Join(parts[:last], "/") + "/form"
	case last > 1 && parts[last] == "edit" && param(parts[last-1]):
		return strings.Join(parts[:last-1], "/") + "/form"
	case last > 0 && param(parts[last]):
		return strings.Join(parts[:last], "/") + "/show"
	}

	return path
}

// resourceManuals are the pages of a resource for the generic manuals.
type resourceManuals interface {
	manualPages() (tree, readOnly bool)
}

func (res *ResourceOf[T]) manualPages() (tree, readOnly bool) { return res.tree != nil, res.readOnly }

// collectManuals sets the manual of every page: the application's, then the
// extensions', then the panel's own, then the generic ones of the resources.
func (a *Admin) collectManuals() {
	a.manuals = nil
	a.manualIndex = map[string]int{}
	add := func(page string, m Manual) {
		if _, ok := a.manualIndex[page]; ok {
			return
		}
		a.manualIndex[page] = len(a.manuals)
		a.manuals = append(a.manuals, pageManual{page: page, manual: m})
	}
	for _, own := range a.ownManuals {
		add(own.page, own.manual)
	}
	for _, e := range a.installed {
		for _, m := range e.manuals {
			add(m.page, m.manual)
		}
	}
	for _, m := range builtInManuals(len(a.installed) > 0) {
		add(m.page, m.manual)
	}
	for _, res := range a.allResources() {
		pages, ok := res.(resourceManuals)
		if !ok {
			continue
		}
		tree, readOnly := pages.manualPages()
		if tree {
			add(res.Slug(), treeManual(res.Title()))
		} else {
			add(res.Slug(), listManual(res.Title()))
		}
		if !readOnly {
			add(res.Slug()+"/form", formManual(res.Title()))
		}
		add(res.Slug()+"/show", showManual(res.Title()))
	}
	// A manual without a title is named after its page.
	for i := range a.manuals {
		if a.manuals[i].manual.Title == "" {
			a.manuals[i].manual.Title = a.manuals[i].page
		}
	}
}

// manualOptions are the pages with a manual, for the Panel settings.
func (a *Admin) manualOptions() []Option {
	options := make([]Option, len(a.manuals))
	for i, m := range a.manuals {
		options[i] = Option{Value: m.page, Label: m.manual.Title}
	}

	return options
}

// manualText is a text in one language.
type manualText struct {
	Lang string
	Text string
}

// shownManual is the manual of the page, as the view partials.manual shows it.
type shownManual struct {
	Page    string
	Heading []manualText
	Intro   []manualText
	Steps   []manualStepShown
	Needs   []shownNeed
	// NeedsHeading is the title of the list of Needs.
	NeedsHeading []manualText
	Docs         []shownLink
	// Show is the label of the button that numbers the steps on the page.
	Show string
	// Settings is the link to the Panel settings, for the admins who may
	// open them, and SettingsLabel its text.
	Settings      string
	SettingsLabel string
}

type manualStepShown struct {
	Target string
	Texts  []manualText
}

type shownNeed struct {
	Title string
	URL   string
	Texts []manualText
}

type shownLink struct {
	Lang  string
	Label string
	URL   string
}

// manualTexts returns the texts of the chosen language.
func manualTexts(language, english, bangla string) []manualText {
	if bangla == "" {
		bangla = english
	}
	switch language {
	case "bangla":
		return []manualText{{"bn", bangla}}
	case "both":
		if bangla == english {
			return []manualText{{"en", english}}
		}

		return []manualText{{"en", english}, {"bn", bangla}}
	}

	return []manualText{{"en", english}}
}

// shownManual returns the manual of the request's page, or nil when it has
// none or the settings hide it.
func (a *Admin) shownManual(ctx context.Context) *shownManual {
	p, ok := ctx.Value(panelKey{}).(*panel)
	if !ok || p.page == "" {
		return nil
	}
	at, ok := a.manualIndex[p.page]
	if !ok {
		return nil
	}
	settings, err := p.settings()
	if err != nil {
		return nil
	}
	if show := settings[manualSetting]; show == "hide" || (show != "show" && a.cfg.Manual == "hide") {
		return nil
	}
	if slices.Contains(strings.Split(settings[manualHiddenSetting], ","), p.page) {
		return nil
	}
	language := settings[manualLanguageSetting]
	if !manualLanguageChoice.has(language) {
		language = a.cfg.ManualLanguage
	}

	m := a.manuals[at].manual
	shown := &shownManual{
		Page:          p.page,
		Heading:       manualTexts(language, "How to use this page", "এই পেজটি কীভাবে ব্যবহার করবেন"),
		Intro:         manualTexts(language, m.English, m.Bangla),
		NeedsHeading:  manualTexts(language, "Before you start", "শুরু করার আগে"),
		Show:          "Show the steps on the page",
		SettingsLabel: "Manual settings",
	}
	if language == "bangla" {
		shown.Show, shown.SettingsLabel = "পেজে ধাপগুলো দেখান", "ম্যানুয়াল সেটিংস"
	}
	if m.English == "" {
		shown.Intro = nil
	}
	for _, step := range m.Steps {
		shown.Steps = append(shown.Steps, manualStepShown{Target: step.Target, Texts: manualTexts(language, step.English, step.Bangla)})
	}
	user := CurrentUser(ctx)
	for _, need := range m.Needs {
		n := shownNeed{Title: need.Page, Texts: manualTexts(language, need.English, need.Bangla)}
		if i, ok := a.manualIndex[need.Page]; ok {
			n.Title = a.manuals[i].manual.Title
		}
		if link := a.url(need.Page); a.mayOpen(user, http.MethodGet, link) {
			n.URL = link
		}
		shown.Needs = append(shown.Needs, n)
	}
	shown.Docs = manualLinks(language, m.Docs)
	if link := a.url("auth/panel"); user != nil && a.mayOpen(user, http.MethodGet, link) {
		shown.Settings = link
	}

	return shown
}

// manualLinks returns the links to the full manual of a page.
func manualLinks(language, docs string) []shownLink {
	if strings.HasPrefix(docs, "http://") || strings.HasPrefix(docs, "https://") {
		return []shownLink{{"en", "Full manual", docs}}
	}
	english := shownLink{"en", "Full manual with pictures", ManualSite + "go/manual/" + docs}
	bangla := shownLink{"bn", "ছবিসহ পূর্ণ ম্যানুয়াল", ManualSite + "bn/go/manual/" + docs}
	switch language {
	case "bangla":
		return []shownLink{bangla}
	case "both":
		return []shownLink{english, bangla}
	}

	return []shownLink{english}
}

// manualFields are the fields of the manuals in the Panel settings.
func (a *Admin) manualFields(settings map[string]string) []formField {
	hidden := []string{}
	if stored := settings[manualHiddenSetting]; stored != "" {
		hidden = strings.Split(stored, ",")
	}

	return []formField{
		manualChoice.field(settings[manualSetting], a.cfg.Manual),
		manualLanguageChoice.field(settings[manualLanguageSetting], a.cfg.ManualLanguage),
		{
			Name: manualHiddenSetting, Label: "Pages without a manual", Input: "checkboxes",
			Options: a.manualOptions(), Value: hidden,
			Help: "The manual of a ticked page doesn't show, even when the manuals show.",
		},
	}
}

// keepPages returns the pages that have a manual, joined for the setting.
func (a *Admin) keepPages(pages []string) string {
	kept := make([]string, 0, len(pages))
	for _, page := range pages {
		if _, ok := a.manualIndex[page]; ok && !slices.Contains(kept, page) {
			kept = append(kept, page)
		}
	}

	return strings.Join(kept, ",")
}

// checkManuals refuses a manual for a page that the panel doesn't have the
// form of: a typo in a page would leave the manual out without a word.
func (a *Admin) checkManuals() error {
	for _, m := range a.ownManuals {
		if m.page == "" || strings.Trim(m.page, "/") != m.page {
			return fmt.Errorf("super admin: the manual of page %q: the page is a path such as posts, without a slash at its ends", m.page)
		}
	}

	return nil
}
