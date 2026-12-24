package admin

import (
	"context"
	"fmt"
	"html/template"
	"slices"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

// largestTree is how many accounts the tree on the Users page shows.
const largestTree = 500

// hierarchyPanel is the data of the view partials.hierarchy.
type hierarchyPanel struct {
	Switches []shownSwitch
	Tree     []treeUser
	TooLarge bool
}

type shownSwitch struct {
	Name, Label, Help string
	On                bool
}

type treeUser struct {
	ID    int64
	Name  string
	Depth int
}

// Indent is the space before the name, in rem.
func (u treeUser) Indent() float64 { return float64(u.Depth) * 1.25 }

// hierarchyPanel shows administrators the switches and the tree above the list
// of users.
func (a *Admin) hierarchyPanel(r *web.Request) (template.HTML, error) {
	if !CurrentUser(r).IsAdministrator() {
		return "", nil
	}
	settings, err := a.hierarchySettings(r)
	if err != nil {
		return "", err
	}
	tree, err := loadUserTree(r)
	if err != nil {
		return "", err
	}
	data := hierarchyPanel{TooLarge: len(tree.ids) > largestTree}
	for _, s := range hierarchySwitches {
		data.Switches = append(data.Switches, shownSwitch{s.name, s.label, s.help, settings[s.name]})
	}
	if !data.TooLarge {
		names, err := userNames(r)
		if err != nil {
			return "", err
		}
		data.Tree = tree.shown(names)
	}

	return render(r, "partials.hierarchy", data)
}

func userNames(ctx context.Context) (map[int64]string, error) {
	users, err := model.Query[User]().Get(ctx)
	names := make(map[int64]string, len(users))
	for _, user := range users {
		names[user.ID] = user.Name
	}

	return names, err
}

// shown lists the accounts in tree order. One whose parent is missing shows at
// the top.
func (t *userTree) shown(names map[int64]string) []treeUser {
	var rows []treeUser
	seen := map[int64]bool{}
	var walk func(id int64, depth int)
	walk = func(id int64, depth int) {
		if seen[id] {
			return
		}
		seen[id] = true
		rows = append(rows, treeUser{id, names[id], depth})
		for _, child := range t.ids {
			if t.parents[child] == id {
				walk(child, depth+1)
			}
		}
	}
	for _, id := range t.ids {
		if _, known := t.parents[t.parents[id]]; !known {
			walk(id, 0)
		}
	}
	for _, id := range t.ids {
		walk(id, 0)
	}

	return rows
}

// saveHierarchy saves the panel's switches.
func (a *Admin) saveHierarchy(r *web.Request) *web.Response {
	if !CurrentUser(r).IsAdministrator() {
		return denied(r, "")
	}
	var form struct {
		Enable      string `json:"enable"`
		Permissions string `json:"permissions"`
		Rows        string `json:"rows"`
		Users       string `json:"users"`
	}
	if err := r.ValidateInto(&form,
		rule.Field(&form.Enable, rule.Required, rule.In("0", "1")),
		rule.Field(&form.Permissions, rule.Required, rule.In("0", "1")),
		rule.Field(&form.Rows, rule.Required, rule.In("0", "1")),
		rule.Field(&form.Users, rule.Required, rule.In("0", "1")),
	); err != nil {
		return web.Fail(err)
	}
	values := map[string]string{"enable": form.Enable, "permissions": form.Permissions, "rows": form.Rows, "users": form.Users}
	err := db.Transaction(r, func(ctx context.Context) error { return saveSwitches(ctx, values) })
	if err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("admin.auth.users.index").With("status", "Hierarchy settings saved.")
}

func saveSwitches(ctx context.Context, values map[string]string) error {
	for _, s := range hierarchySwitches {
		if value := values[s.name]; value != "" {
			if err := saveSetting(ctx, s.key(), value); err != nil {
				return err
			}
		}
	}

	return nil
}

// fields are the inputs of an account's place in the hierarchy. user has no ID
// when it is new.
func (h *hierarchy) fields(ctx context.Context, user *User) ([]formField, error) {
	var fields []formField
	if h.canMove(user.ID) {
		names, err := userNames(ctx)
		if err != nil {
			return nil, err
		}
		field := formField{
			Name: "parent_id", Label: "Parent", Input: "select", Empty: true,
			Help: "The user above this one. Permissions and rows flow up to the parent, never down.",
		}
		for _, id := range h.possibleParents(user.ID) {
			field.Options = append(field.Options, Option{Value: id, Label: names[id]})
		}
		slices.SortStableFunc(field.Options, func(a, b Option) int { return strings.Compare(strings.ToLower(a.Label), strings.ToLower(b.Label)) })
		if user.ID == 0 {
			field.Value = h.usualParent()
		} else if user.ParentID != nil {
			field.Value = *user.ParentID
		}
		fields = append(fields, field)
	}
	if h.actor.IsAdministrator() && h.settings["enable"] {
		own := map[string]*bool{"permissions": user.InheritPermissions, "rows": user.InheritRows, "users": user.LimitUsers}
		for _, s := range hierarchySwitches {
			if s.column == "" {
				continue
			}
			value := "default"
			if own[s.name] != nil {
				value = switchText(*own[s.name])
			}
			fields = append(fields, formField{
				Name: s.column, Label: s.label, Input: "select", Value: value, Help: s.help,
				Options: []Option{
					{Value: "default", Label: "Default (" + switchText(h.settings[s.name]) + ")"},
					{Value: "on", Label: "On"}, {Value: "off", Label: "Off"},
				},
			})
		}
	}
	if user.ID == 0 || !h.settings.allows("permissions", user) {
		return fields, nil
	}

	all, err := loadInherited(ctx, h.tree, user)
	if err != nil {
		return nil, err
	}
	var names []string
	from := map[string][]string{}
	for _, p := range all.permissions {
		if from[p.Name] == nil {
			names = append(names, p.Name)
		}
		if !slices.Contains(from[p.Name], p.from) {
			from[p.Name] = append(from[p.Name], p.from)
		}
	}
	lines := make([]string, len(names))
	for i, name := range names {
		lines[i] = template.HTMLEscapeString(fmt.Sprintf("%s (%s)", name, strings.Join(from[name], ", ")))
	}
	if len(lines) == 0 {
		lines = []string{"None"}
	}

	return append(fields, formField{Name: "inherited", Label: "Inherited permissions", Input: "html", HTML: template.HTML(strings.Join(lines, "<br>"))}), nil
}

// usualParent is the parent of a new account that names none, or 0.
func (h *hierarchy) usualParent() int64 {
	if h.restricts() {
		return h.actor.ID
	}

	return h.root
}

// userPlace is the part of the user form that places the account. An input
// that wasn't sent changes nothing.
type userPlace struct {
	ParentID           *int64
	InheritPermissions string
	InheritRows        string
	LimitUsers         string
}

const (
	deniedParent  = "You may only place users below yourself."
	invalidParent = "This user cannot be the parent: it does not exist or is below this user."
)

// placeOf returns the columns that place the account, after checking what the
// signed-in admin may choose. user is as stored, and has no ID when it is new.
func (h *hierarchy) placeOf(user *User, form userPlace) (db.Values, error) {
	values := db.Values{}
	for column, sent := range map[string]string{"inherit_permissions": form.InheritPermissions, "inherit_rows": form.InheritRows, "limit_users": form.LimitUsers} {
		if sent == "" {
			continue
		}
		if !h.actor.IsAdministrator() {
			return nil, inputError(column, "Only administrators change the hierarchy switches of a user.")
		}
		switch sent {
		case "default":
			values[column] = (*bool)(nil)
		case "on", "off":
			values[column] = ptr(sent == "on")
		default:
			return nil, inputError(column, "Choose Default, On or Off.")
		}
	}

	parent := form.ParentID
	switch {
	case user.ID != 0 && (user.ID == h.root || parent == nil || user.ParentID != nil && *parent == *user.ParentID):
		// The account stays where it is.
		return values, nil
	case parent == nil:
		if usual := h.usualParent(); usual != 0 {
			values["parent_id"] = &usual
		}

		return values, nil
	}
	if _, exists := h.tree.parents[*parent]; !exists || user.ID != 0 && (*parent == user.ID || slices.Contains(h.tree.below(user.ID), *parent)) {
		return nil, inputError("parent_id", invalidParent)
	}
	if !h.canMove(user.ID) || !slices.Contains(h.possibleParents(user.ID), *parent) {
		return nil, inputError("parent_id", deniedParent)
	}
	values["parent_id"] = parent

	return values, nil
}

// allowedRoles returns the roles to save for an account: the chosen ones, and
// those that the signed-in admin may not take away. self is whether a limited
// admin changes their own account, whose roles stay.
func (h *hierarchy) allowedRoles(ctx context.Context, chosen, current []int64, self bool) ([]int64, error) {
	if !h.restricts() {
		return chosen, nil
	}
	roles, err := model.Query[Role]().Get(ctx)
	if err != nil {
		return nil, err
	}
	links, ok := keepLinks(chosen, current, func(id int64) bool {
		return !self && slices.ContainsFunc(roles, func(role Role) bool { return role.ID == id && h.mayGiveRole(role) })
	})
	if !ok {
		return nil, inputError("roles", "You may only give roles below your level, or roles you have yourself.")
	}

	return links, nil
}

// allowedPermissions is allowedRoles for the permissions of an account or a
// role.
func (h *hierarchy) allowedPermissions(chosen, current []int64, self bool) ([]int64, error) {
	if !h.restricts() {
		return chosen, nil
	}
	links, ok := keepLinks(chosen, current, func(id int64) bool { return !self && h.mayGivePermission(Permission{ID: id}) })
	if !ok {
		return nil, inputError("permissions", "You may only give permissions you have yourself.")
	}

	return links, nil
}

// cleanUser prepares an account for its deletion: the accounts below move one
// level up, and its links go.
func (a *Admin) cleanUser(ctx context.Context, user *User) error {
	h, err := a.hierarchy(ctx)
	if err != nil {
		return err
	}
	if h.settings["enable"] && user.ID == h.root {
		return Refuse("The user at the top of the tree cannot be deleted.")
	}
	parent := user.ParentID
	if parent == nil && h.root != 0 && h.root != user.ID {
		parent = &h.root
	}
	children, err := model.Query[User]().WhereEq("parent_id", user.ID).OrderBy("id").Get(ctx)
	if err != nil {
		return err
	}
	for _, child := range children {
		to := parent
		if to != nil && *to == child.ID {
			to = nil
		}
		if err := model.Update(ctx, &child, db.Values{"parent_id": to}); err != nil {
			return err
		}
	}

	return unlink[User](ctx, user.ID, map[string]string{"admin_role_users": "user_id", "admin_user_permissions": "user_id"})
}

// checkTree refuses an account whose parent is missing or below it, which a
// rollback could cause.
func (a *Admin) checkTree(ctx context.Context, user *User) error {
	tree, err := loadUserTree(ctx)
	if err != nil || user.ParentID == nil {
		return err
	}
	if _, exists := tree.parents[*user.ParentID]; !exists || *user.ParentID == user.ID || slices.Contains(tree.below(user.ID), *user.ParentID) {
		return Refuse(invalidParent)
	}

	return nil
}

// rootAccount returns the ID of the account at the top, or nil without any.
func (a *Admin) rootAccount(ctx context.Context) (*int64, error) {
	tree, err := loadUserTree(ctx)
	if err != nil {
		return nil, err
	}
	if root := tree.root(a.cfg.HierarchyRoot); root != 0 {
		return &root, nil
	}

	return nil, nil
}
