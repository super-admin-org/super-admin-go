package admin

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

// users is the admin accounts' pages.
func (a *Admin) users() section[User] {
	return section[User]{
		name:    "users",
		title:   "Users",
		with:    []string{"roles", "permissions"},
		headers: []string{"ID", "Username", "Name", "Roles", "Two-factor", "Created At", "Updated At"},
		id:      func(user User) int64 { return user.ID },
		cells: func(user User) []gridCell {
			return []gridCell{
				textCell(user.ID), {Text: user.Username}, {Text: user.Name}, tagsCell(roleNames(user.Roles)),
				twoFactorCell(user), textCell(user.CreatedAt), textCell(user.UpdatedAt),
			}
		},
		// The PHP edition also protects the first account.
		locked: func(ctx context.Context, user User) bool {
			current := CurrentUser(ctx)

			return user.ID == 1 || current != nil && user.ID == current.ID
		},
		fields: a.userFields,
		save:   a.saveUser,
		removed: func(ctx context.Context, user User) {
			removeUnused[User](ctx, a.cfg.UploadDisk, "avatar", deref(user.Avatar))
		},
		remove: func(ctx context.Context, user *User) error {
			if err := unlink(ctx, user.ID, map[string]string{"admin_role_users": "user_id", "admin_user_permissions": "user_id"}); err != nil {
				return err
			}

			return model.Delete(ctx, user)
		},
	}
}

func (a *Admin) userFields(ctx context.Context, user *User) ([]formField, error) {
	roles, err := roleOptions(ctx)
	if err != nil {
		return nil, err
	}
	permissions, err := permissionOptions(ctx)
	if err != nil {
		return nil, err
	}

	creating := user == nil
	user = cmp.Or(user, &User{})
	passwordHelp := ""
	if !creating {
		passwordHelp = "Leave empty to keep the current password."
	}

	fields := []formField{
		{Name: "username", Label: "Username", Input: "text", Value: user.Username, Required: true},
		{Name: "name", Label: "Name", Input: "text", Value: user.Name, Required: true},
		a.avatarField(ctx, user),
		{Name: "password", Label: "Password", Input: "password", Required: creating, Help: passwordHelp},
		{Name: "password_confirmation", Label: "Password confirmation", Input: "password", Required: creating},
		{Name: "roles", Label: "Roles", Input: "checkboxes", Options: roles, Value: roleIDs(user.Roles)},
		{Name: "permissions", Label: "Permissions", Input: "checkboxes", Options: permissions, Value: permissionIDs(user.Permissions)},
	}
	if user.ProtectedByTwoFactor() && user.ID != CurrentUser(ctx).ID {
		fields = append(fields, formField{
			Name: "reset_two_factor", Label: "Reset two-factor", Input: "checkbox",
			Help: "For someone who lost their phone: they log in with only their password until they set it up again.",
		})
	}

	return fields, nil
}

func twoFactorCell(user User) gridCell {
	if user.ProtectedByTwoFactor() {
		return gridCell{Tags: []gridTag{{"On", badgeClasses["success"]}}}
	}

	return gridCell{Tags: []gridTag{{"Off", badgeClasses["default"]}}}
}

func (a *Admin) saveUser(r *web.Request, user *User) error {
	var form struct {
		Username             string      `json:"username"`
		Name                 string      `json:"name"`
		Password             string      `json:"password"`
		PasswordConfirmation string      `json:"password_confirmation"`
		Roles                []int64     `json:"roles"`
		Permissions          []int64     `json:"permissions"`
		Avatar               *web.Upload `json:"avatar"`
		RemoveAvatar         bool        `json:"_remove_avatar"`
		ResetTwoFactor       bool        `json:"reset_two_factor"`
	}
	passwordRules := []validation.Rule{hash.Password, rule.Confirmed}
	if user.ID == 0 {
		passwordRules = append([]validation.Rule{rule.Required}, passwordRules...)
	}
	if err := r.ValidateInto(&form,
		rule.Field(&form.Username, rule.Required, rule.Max(190), model.Unique[User]().Ignore(user.ID)),
		rule.Field(&form.Name, rule.Required, rule.Max(255)),
		rule.Field(&form.Password, passwordRules...),
		rule.Field(&form.Avatar, rule.Image),
		rule.Field(&form.Roles, rule.Each(model.Exists[Role]())),
		rule.Field(&form.Permissions, rule.Each(model.Exists[Permission]())),
	); err != nil {
		return err
	}

	values := db.Values{"username": form.Username, "name": form.Name}
	// Admins turn off their own on its page, which asks for their password.
	if form.ResetTwoFactor && user.ID != 0 && user.ID != CurrentUser(r).ID {
		maps.Copy(values, withoutTwoFactor())
	}
	hashed := ""
	if form.Password != "" {
		var err error
		if hashed, err = hash.Make(r, form.Password); err != nil {
			return err
		}
		values["password"] = hashed
	}

	err := a.changeAvatar(r, user, avatarForm{form.Avatar, form.RemoveAvatar}, values, func(ctx context.Context) error {
		if err := createOrUpdate(ctx, user, user.ID, values, func() {
			user.Username, user.Name, user.Password = form.Username, form.Name, hashed
			user.Avatar, _ = values["avatar"].(*string)
		}); err != nil {
			return err
		}
		if _, err := model.Sync(ctx, user, "roles", form.Roles); err != nil {
			return err
		}
		_, err := model.Sync(ctx, user, "permissions", form.Permissions)

		return err
	})
	if err != nil || hashed == "" {
		return err
	}

	return keepLoggedIn(r, user.ID)
}

// keepLoggedIn renews the session when an admin changed their own password,
// because a session is tied to the password it was made with. The account's
// other sessions and its remember cookies stop working.
func keepLoggedIn(r *web.Request, id int64) error {
	if CurrentUser(r).ID != id {
		return nil
	}
	fresh, err := model.Find[User](r, id)
	if err != nil {
		return err
	}

	return startSession(r, &fresh)
}

// roles is the roles' pages.
func (a *Admin) roles() section[Role] {
	return section[Role]{
		name:    "roles",
		title:   "Roles",
		with:    []string{"permissions"},
		headers: []string{"ID", "Slug", "Name", "Permissions", "Created At", "Updated At"},
		id:      func(role Role) int64 { return role.ID },
		cells: func(role Role) []gridCell {
			names := make([]string, len(role.Permissions))
			for i, p := range role.Permissions {
				names[i] = p.Name
			}

			return []gridCell{
				textCell(role.ID), {Text: role.Slug}, {Text: role.Name}, tagsCell(names),
				textCell(role.CreatedAt), textCell(role.UpdatedAt),
			}
		},
		locked: func(_ context.Context, role Role) bool { return role.Slug == administratorSlug },
		fields: func(ctx context.Context, role *Role) ([]formField, error) {
			permissions, err := permissionOptions(ctx)
			if err != nil {
				return nil, err
			}
			role = cmp.Or(role, &Role{})

			return []formField{
				{Name: "slug", Label: "Slug", Input: "text", Value: role.Slug, Required: true},
				{Name: "name", Label: "Name", Input: "text", Value: role.Name, Required: true},
				{Name: "permissions", Label: "Permissions", Input: "checkboxes", Options: permissions, Value: permissionIDs(role.Permissions)},
			}, nil
		},
		save: saveRole,
		remove: func(ctx context.Context, role *Role) error {
			if err := unlink(ctx, role.ID, map[string]string{"admin_role_users": "role_id", "admin_role_permissions": "role_id", "admin_role_menu": "role_id"}); err != nil {
				return err
			}

			return model.Delete(ctx, role)
		},
	}
}

func saveRole(r *web.Request, role *Role) error {
	var form struct {
		Slug        string  `json:"slug"`
		Name        string  `json:"name"`
		Permissions []int64 `json:"permissions"`
	}
	if err := r.ValidateInto(&form,
		rule.Field(&form.Slug, rule.Required, rule.Max(50), model.Unique[Role]().Ignore(role.ID)),
		rule.Field(&form.Name, rule.Required, rule.Max(50), model.Unique[Role]().Ignore(role.ID)),
		rule.Field(&form.Permissions, rule.Each(model.Exists[Permission]())),
	); err != nil {
		return err
	}

	return db.Transaction(r, func(ctx context.Context) error {
		if err := createOrUpdate(ctx, role, role.ID, db.Values{"slug": form.Slug, "name": form.Name}, func() {
			role.Slug, role.Name = form.Slug, form.Name
		}); err != nil {
			return err
		}
		_, err := model.Sync(ctx, role, "permissions", form.Permissions)

		return err
	})
}

// permissions is the permissions' pages.
func (a *Admin) permissions() section[Permission] {
	return section[Permission]{
		name:    "permissions",
		title:   "Permissions",
		headers: []string{"ID", "Slug", "Name", "Route", "Created At", "Updated At"},
		id:      func(p Permission) int64 { return p.ID },
		cells: func(p Permission) []gridCell {
			var routes []string
			for _, route := range p.routes() {
				routes = append(routes, cmp.Or(strings.Join(route.Methods, ","), "ANY")+" /"+a.cfg.Prefix+route.Path)
			}

			return []gridCell{
				textCell(p.ID), {Text: p.Slug}, {Text: p.Name}, tagsCell(routes),
				textCell(p.CreatedAt), textCell(p.UpdatedAt),
			}
		},
		fields: permissionFields,
		save:   savePermission,
		remove: func(ctx context.Context, p *Permission) error {
			if err := unlink(ctx, p.ID, map[string]string{"admin_role_permissions": "permission_id", "admin_user_permissions": "permission_id"}); err != nil {
				return err
			}

			return model.Delete(ctx, p)
		},
	}
}

func permissionFields(_ context.Context, p *Permission) ([]formField, error) {
	p = cmp.Or(p, &Permission{})
	methods := make([]Option, len(httpMethods))
	for i, method := range httpMethods {
		methods[i] = Option{Value: method, Label: method}
	}

	return []formField{
		{Name: "slug", Label: "Slug", Input: "text", Value: p.Slug, Required: true},
		{Name: "name", Label: "Name", Input: "text", Value: p.Name, Required: true},
		{
			Name: "http_method", Label: "HTTP method", Input: "checkboxes", Options: methods,
			Value: strings.Split(deref(p.HTTPMethod), ","), Help: "All methods when none is chosen.",
		},
		{
			Name: "http_path", Label: "HTTP path", Input: "textarea", Value: deref(p.HTTPPath), Required: true,
			Help: "One path per line, without the panel's prefix. * stands for any text, so /posts* covers every posts page. A line may start with its own methods: GET,POST:/posts*",
		},
	}, nil
}

// inputError is the error for one input of a form.
func inputError(field, problem string) error {
	return &web.InputError{Fields: validation.Errors{{Field: field, Messages: []string{problem}}}}
}

func savePermission(r *web.Request, p *Permission) error {
	var form struct {
		Slug       string   `json:"slug"`
		Name       string   `json:"name"`
		HTTPMethod []string `json:"http_method"`
		HTTPPath   string   `json:"http_path"`
	}
	if err := r.ValidateInto(&form,
		rule.Field(&form.Slug, rule.Required, rule.Max(50), model.Unique[Permission]().Ignore(p.ID)),
		rule.Field(&form.Name, rule.Required, rule.Max(50), model.Unique[Permission]().Ignore(p.ID)),
		rule.Field(&form.HTTPMethod, rule.Each(rule.In(httpMethods...))),
		// A permission with no path and no method allows everything.
		rule.Field(&form.HTTPPath, rule.Required),
	); err != nil {
		return err
	}
	path, problem := cleanPaths(form.HTTPPath)
	if problem != "" {
		return inputError("http_path", problem)
	}

	method := strings.Join(form.HTTPMethod, ",")
	values := db.Values{"slug": form.Slug, "name": form.Name, "http_method": method, "http_path": path}

	return createOrUpdate(r, p, p.ID, values, func() {
		p.Slug, p.Name, p.HTTPMethod, p.HTTPPath = form.Slug, form.Name, &method, &path
	})
}

// cleanPaths drops empty lines, which would allow the dashboard, and returns
// the problem with the first line that could never match, or "".
func cleanPaths(text string) (paths, problem string) {
	var lines []string
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		path := line
		if methods, rest, found := strings.Cut(line, ":"); found {
			path = rest
			for method := range strings.SplitSeq(methods, ",") {
				if !slices.Contains(httpMethods, strings.ToUpper(method)) {
					return "", fmt.Sprintf("%q isn't an HTTP method. Write a line such as GET,POST:/posts*", method)
				}
			}
		}
		if !strings.HasPrefix(path, "/") && !strings.HasPrefix(path, "*") {
			return "", fmt.Sprintf("The path %q must start with / or *.", path)
		}
		lines = append(lines, line)
	}

	return strings.Join(lines, "\r\n"), ""
}

// showSetting is the signed-in admin's own name and password.
func (a *Admin) showSetting(r *web.Request) *web.Response {
	user := CurrentUser(r)

	return viewPage(r, "setting", formPage{Title: "User setting", Fields: []formField{
		{Name: "name", Label: "Name", Input: "text", Value: user.Name, Required: true},
		a.avatarField(r, user),
		{Name: "current_password", Label: "Current password", Input: "password", Help: "Needed only to change the password."},
		{Name: "password", Label: "New password", Input: "password", Help: "Leave empty to keep the current password."},
		{Name: "password_confirmation", Label: "New password confirmation", Input: "password"},
	}})
}

func (a *Admin) saveSetting(r *web.Request) *web.Response {
	var form struct {
		Name                 string      `json:"name"`
		CurrentPassword      string      `json:"current_password"`
		Password             string      `json:"password"`
		PasswordConfirmation string      `json:"password_confirmation"`
		Avatar               *web.Upload `json:"avatar"`
		RemoveAvatar         bool        `json:"_remove_avatar"`
	}
	if err := r.ValidateInto(&form,
		rule.Field(&form.Name, rule.Required, rule.Max(255)),
		rule.Field(&form.Avatar, rule.Image),
		rule.Field(&form.Password, hash.Password, rule.Confirmed),
	); err != nil {
		return web.Fail(err)
	}

	user := CurrentUser(r)
	values := db.Values{"name": form.Name}
	if form.Password != "" {
		if !hash.Check(form.CurrentPassword, user.Password) {
			return web.Invalid("current_password", "The password is incorrect.")
		}
		hashed, err := hash.Make(r, form.Password)
		if err != nil {
			return web.Fail(err)
		}
		values["password"] = hashed
	}
	err := a.changeAvatar(r, user, avatarForm{form.Avatar, form.RemoveAvatar}, values, func(ctx context.Context) error {
		return model.Update(ctx, user, values)
	})
	if err != nil {
		return web.Fail(err)
	}
	if form.Password != "" {
		if err := keepLoggedIn(r, user.ID); err != nil {
			return web.Fail(err)
		}
	}

	return web.RedirectRoute("admin.setting").With("status", "User setting saved.")
}

// avatarForm is the part of a form that changes an account's picture.
type avatarForm struct {
	upload *web.Upload
	remove bool
}

func (a *Admin) avatarField(ctx context.Context, user *User) formField {
	return formField{
		Name: "avatar", Label: "Avatar", Input: "image", Removable: true,
		File: showFile(ctx, a.cfg.UploadDisk, deref(user.Avatar)),
	}
}

func (a *Admin) avatarURL(ctx context.Context, user *User) string {
	if user == nil {
		return ""
	}

	return fileURL(ctx, a.cfg.UploadDisk, deref(user.Avatar))
}

// changeAvatar runs save in a transaction, with the avatar's new path in
// values when the form changes it. It deletes the picture that isn't used in
// the end: the old one, or the new one when save fails.
func (a *Admin) changeAvatar(ctx context.Context, user *User, form avatarForm, values db.Values, save func(ctx context.Context) error) error {
	change := fileChange{
		disk: a.cfg.UploadDisk, directory: "images", old: deref(user.Avatar),
		upload: form.upload, remove: form.remove,
	}
	if change.changed() {
		if err := change.store(ctx); err != nil {
			return err
		}
		var path *string
		if change.stored != "" {
			path = &change.stored
		}
		values["avatar"] = path
	}
	if err := db.Transaction(ctx, save); err != nil {
		change.undo(ctx)
		return err
	}
	if change.changed() {
		removeUnused[User](ctx, change.disk, "avatar", change.old)
	}

	return nil
}

func roleOptions(ctx context.Context) ([]Option, error) {
	roles, err := model.Query[Role]().OrderBy("id").Get(ctx)
	options := make([]Option, len(roles))
	for i, role := range roles {
		options[i] = Option{Value: role.ID, Label: role.Name}
	}

	return options, err
}

func permissionOptions(ctx context.Context) ([]Option, error) {
	permissions, err := model.Query[Permission]().OrderBy("id").Get(ctx)
	options := make([]Option, len(permissions))
	for i, p := range permissions {
		options[i] = Option{Value: p.ID, Label: p.Name}
	}

	return options, err
}

func roleNames(roles []Role) []string {
	names := make([]string, len(roles))
	for i, role := range roles {
		names[i] = role.Name
	}

	return names
}

func roleIDs(roles []Role) []int64 {
	ids := make([]int64, len(roles))
	for i, role := range roles {
		ids[i] = role.ID
	}

	return ids
}

func permissionIDs(permissions []Permission) []int64 {
	ids := make([]int64, len(permissions))
	for i, p := range permissions {
		ids[i] = p.ID
	}

	return ids
}
