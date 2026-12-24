package admin

import (
	"context"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// The user hierarchy is a tree of the admin accounts. Permissions and rows
// flow up from an account to those above it, never down, and the Administrator
// role never flows up. The level of the roles ranks the accounts: nobody
// manages an account, or gives a role, above their own level.

// hierarchySwitch is one of the panel's switches of the hierarchy. The keys
// are the PHP edition's, with "1" for on and "0" for off.
type hierarchySwitch struct {
	name, env, label, help string
	// column is the account's own switch, or "" for the main one.
	column string
}

func (s hierarchySwitch) key() string { return "hierarchy." + s.name }

var hierarchySwitches = []hierarchySwitch{
	{
		name: "enable", env: "ADMIN_HIERARCHY", label: "User hierarchy",
		help: "Off: the panel ignores the tree, the role levels and the switches below.",
	},
	{
		name: "permissions", env: "ADMIN_HIERARCHY_PERMISSIONS", label: "Inherit permissions", column: "inherit_permissions",
		help: "A parent also has the permissions of the users below. The Administrator role never flows up.",
	},
	{
		name: "rows", env: "ADMIN_HIERARCHY_ROWS", label: "Inherit list rows", column: "inherit_rows",
		help: "A parent also sees the rows of the users below, on pages whose rows have an owner.",
	},
	{
		name: "users", env: "ADMIN_HIERARCHY_USERS", label: "Limit users page", column: "limit_users",
		help: "Users who are not administrators manage only themselves and the users below them.",
	},
}

// hierarchySettings are the switches as they are now.
type hierarchySettings map[string]bool

// hierarchySettings returns the stored switches, or else those of the
// environment.
func (a *Admin) hierarchySettings(ctx context.Context) (hierarchySettings, error) {
	settings := hierarchySettings{}
	for _, s := range hierarchySwitches {
		stored, err := setting(ctx, s.key())
		if err != nil {
			return nil, err
		}
		settings[s.name] = stored == "1"
		if stored == "" {
			settings[s.name] = a.cfg.Hierarchy[s.name]
		}
	}

	return settings, nil
}

// allows reports whether a switch is on for an account: its own value, or the
// panel's.
func (s hierarchySettings) allows(name string, user *User) bool {
	if !s["enable"] || user == nil {
		return false
	}
	own := map[string]*bool{"permissions": user.InheritPermissions, "rows": user.InheritRows, "users": user.LimitUsers}[name]
	if own == nil {
		return s[name]
	}

	return *own
}

// userTree is every account's place in the hierarchy.
type userTree struct {
	// ids are the accounts, in order, and parents the account above each.
	ids     []int64
	parents map[int64]int64
}

func loadUserTree(ctx context.Context) (*userTree, error) {
	type place struct {
		ID       int64
		ParentID *int64
	}
	rows, err := db.Table("admin_users").Select("id", "parent_id").OrderBy("id").Get[place](ctx)
	if err != nil {
		return nil, err
	}
	tree := &userTree{parents: make(map[int64]int64, len(rows))}
	for _, row := range rows {
		tree.ids = append(tree.ids, row.ID)
		tree.parents[row.ID] = 0
		if row.ParentID != nil {
			tree.parents[row.ID] = *row.ParentID
		}
	}

	return tree, nil
}

// root returns the account at the top: the configured one, or else the first
// without a parent, or 0.
func (t *userTree) root(configured int64) int64 {
	if parent, ok := t.parents[configured]; ok && parent == 0 {
		return configured
	}
	for _, id := range t.ids {
		if t.parents[id] == 0 {
			return id
		}
	}

	return 0
}

// below returns the accounts below the one with the ID, at any depth.
func (t *userTree) below(id int64) []int64 {
	children := map[int64][]int64{}
	for _, user := range t.ids {
		if parent := t.parents[user]; parent != 0 {
			children[parent] = append(children[parent], user)
		}
	}
	var found []int64
	seen := map[int64]bool{id: true}
	queue := slices.Clone(children[id])
	for len(queue) > 0 {
		user := queue[0]
		queue = queue[1:]
		if seen[user] {
			continue
		}
		seen[user] = true
		found = append(found, user)
		queue = append(queue, children[user]...)
	}

	return found
}

// inherited is what an account has through the accounts below it.
type inherited struct {
	permissions []inheritedPermission
	// roles are the slugs of their roles, for the menu.
	roles []string
}

// inheritedPermission is a permission with the name of the account it comes
// from.
type inheritedPermission struct {
	Permission
	from string
}

// loadInherited loads what the accounts below give the user.
func loadInherited(ctx context.Context, tree *userTree, user *User) (inherited, error) {
	var all inherited
	for ids := range slices.Chunk(tree.below(user.ID), 500) {
		users, err := model.Query[User]().With("roles.permissions", "permissions").WhereIn("id", ids).OrderBy("id").Get(ctx)
		if err != nil {
			return all, err
		}
		for _, below := range users {
			permissions := slices.Clone(below.Permissions)
			for _, role := range below.Roles {
				if role.Slug == administratorSlug {
					continue
				}
				permissions = append(permissions, role.Permissions...)
				if !slices.Contains(all.roles, role.Slug) {
					all.roles = append(all.roles, role.Slug)
				}
			}
			for _, permission := range permissions {
				all.permissions = append(all.permissions, inheritedPermission{permission, below.Name})
			}
		}
	}

	return all, nil
}

// hierarchy decides what the signed-in admin may do with accounts, roles and
// permissions.
type hierarchy struct {
	actor    *User
	settings hierarchySettings
	tree     *userTree
	root     int64
}

// hierarchy returns the hierarchy for a page that changes accounts or roles.
// It reads the tree as it is now.
func (a *Admin) hierarchy(ctx context.Context) (*hierarchy, error) {
	settings, err := a.hierarchySettings(ctx)
	if err != nil {
		return nil, err
	}
	tree, err := loadUserTree(ctx)
	if err != nil {
		return nil, err
	}

	return &hierarchy{actor: CurrentUser(ctx), settings: settings, tree: tree, root: tree.root(a.cfg.HierarchyRoot)}, nil
}

// restricts reports whether the rank and the tree limit the signed-in admin:
// everyone but administrators, while the hierarchy is on.
func (h *hierarchy) restricts() bool { return h.settings["enable"] && !h.actor.IsAdministrator() }

// level is the rank of an account: the highest level of its own roles.
func level(user *User) int64 {
	if user.IsAdministrator() {
		return math.MaxInt64
	}
	highest := int64(0)
	for _, role := range user.Roles {
		highest = max(highest, role.Level)
	}

	return highest
}

// manageable returns the accounts that the signed-in admin manages, and false
// for all of them.
func (h *hierarchy) manageable() ([]int64, bool) {
	if !h.restricts() || !h.settings.allows("users", h.actor) {
		return nil, false
	}

	return append([]int64{h.actor.ID}, h.tree.below(h.actor.ID)...), true
}

// canManage reports whether the signed-in admin may change or delete an
// account, which needs its roles.
func (h *hierarchy) canManage(user *User) bool {
	if !h.restricts() || user.ID == h.actor.ID {
		return true
	}
	if user.IsAdministrator() || level(user) > level(h.actor) {
		return false
	}
	ids, limited := h.manageable()

	return !limited || slices.Contains(ids, user.ID)
}

// canManageRole reports whether the signed-in admin may change a role: one
// below their level.
func (h *hierarchy) canManageRole(role Role) bool {
	return !h.restricts() || role.Slug != administratorSlug && role.Level < level(h.actor)
}

// mayGiveRole reports whether the signed-in admin may give a role: one below
// their level, or one they have.
func (h *hierarchy) mayGiveRole(role Role) bool {
	return h.canManageRole(role) || slices.ContainsFunc(h.actor.Roles, func(own Role) bool { return own.ID == role.ID })
}

// mayGivePermission reports whether the signed-in admin may give a permission:
// one they have.
func (h *hierarchy) mayGivePermission(p Permission) bool {
	return !h.restricts() || slices.ContainsFunc(h.actor.allPermissions(), func(own Permission) bool { return own.ID == p.ID })
}

// possibleParents returns the accounts that can be above the account with the
// ID, which is 0 for a new one.
func (h *hierarchy) possibleParents(id int64) []int64 {
	ids := h.tree.ids
	if h.restricts() {
		ids = append([]int64{h.actor.ID}, h.tree.below(h.actor.ID)...)
	}
	if id == 0 {
		return ids
	}
	except := append(h.tree.below(id), id)

	return slices.DeleteFunc(slices.Clone(ids), func(user int64) bool { return slices.Contains(except, user) })
}

// canMove reports whether the signed-in admin may choose the parent of the
// account with the ID, which is 0 for a new one. Those who aren't
// administrators move only the accounts below them, because a parent gains the
// permissions of its children.
func (h *hierarchy) canMove(id int64) bool {
	if id == 0 {
		return true
	}

	return id != h.root && (!h.restricts() || slices.Contains(h.tree.below(h.actor.ID), id))
}

// keepLinks returns the links to save: those the admin chose, and those that
// are there and that the admin may not take away. It reports false when the
// admin chose one that they may not give.
func keepLinks(chosen, current []int64, mayGive func(id int64) bool) ([]int64, bool) {
	var links []int64
	for _, id := range chosen {
		if !mayGive(id) && !slices.Contains(current, id) {
			return nil, false
		}
		if !slices.Contains(links, id) {
			links = append(links, id)
		}
	}
	for _, id := range current {
		if !mayGive(id) && !slices.Contains(links, id) {
			links = append(links, id)
		}
	}

	return links, true
}

// place sets what the hierarchy gives a signed-in admin for the request: the
// permissions of the accounts below, and the owners whose rows they reach.
func (a *Admin) place(ctx context.Context, user *User) error {
	p, ok := ctx.Value(panelKey{}).(*panel)
	if !ok || user.IsAdministrator() {
		return nil
	}
	settings, err := a.hierarchySettings(ctx)
	if err != nil || !settings["enable"] {
		return err
	}
	p.limited, p.owners = true, []int64{user.ID}
	if !settings.allows("permissions", user) && (len(a.owners) == 0 || !settings.allows("rows", user)) {
		return nil
	}
	tree, err := loadUserTree(ctx)
	if err != nil {
		return err
	}
	if settings.allows("rows", user) {
		p.owners = append(p.owners, tree.below(user.ID)...)
	}
	if settings.allows("permissions", user) {
		user.inherited, err = loadInherited(ctx, tree, user)
	}

	return err
}

// OwnedBy gives each row an owner: the admin whose ID the Go field name holds,
// an int64 or a *int64. While the user hierarchy is on, admins reach only
// their own rows and, with "Inherit list rows", those of the users below them,
// in lists, exports, forms, detail pages, deletes and actions. Administrators
// reach every row, and only they see rows without an owner.
//
//	admin.NewResource[models.Post]("posts", "Posts").OwnedBy("AdminUserID")
//
// A new row belongs to the admin who creates it. Queries of your own code,
// such as those of a page of widgets, return every row unless they use Owned.
func (res *ResourceOf[T]) OwnedBy(name string) *ResourceOf[T] {
	res.ownerName = name

	return res
}

// ownedResource is a resource whose rows may have an owner.
type ownedResource interface {
	model() reflect.Type
	owner() *field
}

func (res *ResourceOf[T]) owner() *field { return res.ownerField }

// Owned limits a query of an owned model to the rows that the signed-in admin
// reaches, as the panel's own pages do:
//
//	count, err := admin.Owned(r, model.Query[models.Post]()).Count(r)
func Owned[T any](ctx context.Context, query *model.Builder[T]) *model.Builder[T] {
	column, owners, limited := ownersOf(ctx, reflect.TypeFor[T]())
	if !limited {
		return query
	}

	// A group of its own, so an "or" that follows can't undo it.
	return query.WhereGroup(func(q *model.Builder[T]) *model.Builder[T] { return q.WhereIn(column, owners) })
}

// ownersOf returns the owner column of a model and the owners whose rows the
// signed-in admin reaches, and false when they reach every row.
func ownersOf(ctx context.Context, t reflect.Type) (string, []int64, bool) {
	p, ok := ctx.Value(panelKey{}).(*panel)
	if !ok || !p.limited || p.admin.owners[t] == nil {
		return "", nil, false
	}

	return p.admin.owners[t].Column, p.owners, true
}

// reaches reports whether the signed-in admin reaches a row.
func reaches[T any](ctx context.Context, item *T) bool {
	_, owners, limited := ownersOf(ctx, reflect.TypeFor[T]())

	return !limited || slices.Contains(owners, ownerOf(ctx, item))
}

func ownerOf[T any](ctx context.Context, item *T) int64 {
	p, ok := ctx.Value(panelKey{}).(*panel)
	if !ok || p.admin.owners[reflect.TypeFor[T]()] == nil {
		return 0
	}
	v := reflect.ValueOf(item).Elem().FieldByIndex(p.admin.owners[reflect.TypeFor[T]()].Index)
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return 0
		}
		v = v.Elem()
	}

	return wholeNumber(v)
}

// own gives a new row its owner, and refuses an owner that the signed-in admin
// doesn't reach.
func own[T any](ctx context.Context, item *T, creating bool) error {
	p, ok := ctx.Value(panelKey{}).(*panel)
	if !ok || p.admin.owners[reflect.TypeFor[T]()] == nil {
		return nil
	}
	if user := CurrentUser(ctx); creating && user != nil && ownerOf(ctx, item) == 0 {
		f := p.admin.owners[reflect.TypeFor[T]()]
		id := reflect.New(f.base()).Elem()
		id.Set(reflect.ValueOf(user.ID).Convert(f.base()))
		reflect.ValueOf(item).Elem().FieldByIndex(f.Index).Set(f.wrap(id))
	}
	if !reaches(ctx, item) {
		return Refuse("You may only give rows to yourself or to the users below you.")
	}

	return nil
}

// fromRoute loads the row of the request, if the signed-in admin reaches it.
func fromRoute[T any](ctx context.Context, r model.Request) (T, error) {
	return Owned(ctx, model.Query[T]()).FromRoute(r, "id")
}

// parseSwitch reads on and off from the environment or an option.
func parseSwitch(value string) (on, ok bool) {
	switch strings.ToLower(value) {
	case "on", "true", "1", "yes":
		return true, true
	case "off", "false", "0", "no":
		return false, true
	}

	return false, false
}

func switchText(on bool) string {
	if on {
		return "on"
	}

	return "off"
}

func switchValue(on bool) string { return strconv.Itoa(map[bool]int{true: 1}[on]) }
