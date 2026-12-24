package admin

import (
	"net/http"
	"slices"
	"strings"

	"go.laravel.com/web"
)

// httpMethods are the methods a permission can name, as in the PHP edition.
var httpMethods = []string{"GET", "POST", "PUT", "DELETE", "PATCH", "OPTIONS", "HEAD"}

// InRoles reports whether the admin has one of the roles, by slug.
func (u *User) InRoles(slugs ...string) bool {
	return u != nil && slices.ContainsFunc(u.Roles, func(role Role) bool { return slices.Contains(slugs, role.Slug) })
}

// IsAdministrator reports whether the admin has the Administrator role.
func (u *User) IsAdministrator() bool { return u.InRoles(administratorSlug) }

// Can reports whether the admin has the permission, by slug, directly or
// through a role. Administrators have every permission.
func (u *User) Can(slug string) bool {
	if u == nil {
		return false
	}

	return u.IsAdministrator() || slices.ContainsFunc(u.allPermissions(), func(p Permission) bool { return p.Slug == slug })
}

// allPermissions are those of the account and its roles, and those of the
// accounts below it that the user hierarchy gives it.
func (u *User) allPermissions() []Permission {
	permissions := slices.Clone(u.Permissions)
	for _, role := range u.Roles {
		permissions = append(permissions, role.Permissions...)
	}
	for _, p := range u.inherited.permissions {
		permissions = append(permissions, p.Permission)
	}

	return permissions
}

// mayOpen reports whether one of the admin's permissions allows the method on
// the URL path. The Administrator role gets no shortcut here, as in the PHP
// edition: it opens every page through its "All permission" permission.
func (a *Admin) mayOpen(user *User, method, path string) bool {
	return user != nil && slices.ContainsFunc(user.allPermissions(), func(p Permission) bool {
		return p.allows(a.cfg.Prefix, method, path)
	})
}

// permissionRoute is one line of a permission's HTTPPath.
type permissionRoute struct {
	// Methods is empty when every method is allowed.
	Methods []string
	Path    string
}

// routes reads HTTPPath. A line may start with its own methods, as in
// "GET,POST:/posts*", which replace the permission's HTTPMethod.
func (p Permission) routes() []permissionRoute {
	var routes []permissionRoute
	for line := range strings.SplitSeq(strings.ReplaceAll(deref(p.HTTPPath), "\r\n", "\n"), "\n") {
		methods, path := deref(p.HTTPMethod), line
		if parts := strings.Split(line, ":"); len(parts) > 1 {
			methods, path = parts[0], parts[1]
		}
		route := permissionRoute{Path: path}
		for method := range strings.SplitSeq(methods, ",") {
			if method != "" {
				route.Methods = append(route.Methods, strings.ToUpper(method))
			}
		}
		routes = append(routes, route)
	}

	return routes
}

// allows matches a request as the PHP edition's Permission::shouldPassThrough
// does, so the same rows give the same access in both editions. That includes
// its rule that a permission with no method and no path allows everything.
func (p Permission) allows(prefix, method, path string) bool {
	if deref(p.HTTPMethod) == "" && deref(p.HTTPPath) == "" {
		return true
	}

	return slices.ContainsFunc(p.routes(), func(route permissionRoute) bool {
		return pathMatches(strings.Trim(prefix+route.Path, "/"), strings.Trim(path, "/")) &&
			(len(route.Methods) == 0 || slices.Contains(route.Methods, method))
	})
}

// pathMatches compares a path with a pattern where "*" stands for any text,
// slashes included.
func pathMatches(pattern, path string) bool {
	parts := strings.Split(pattern, "*")
	if len(parts) == 1 {
		return pattern == path
	}
	path, ok := strings.CutPrefix(path, parts[0])
	if !ok {
		return false
	}
	last := len(parts) - 1
	for _, part := range parts[1:last] {
		if _, path, ok = strings.Cut(path, part); !ok {
			return false
		}
	}

	return strings.HasSuffix(path, parts[last])
}

// authorize lets a request through when the admin's permissions allow it.
func (a *Admin) authorize(r *web.Request, next web.Next) *web.Response {
	if a.mayOpen(CurrentUser(r), r.Method, r.URL.Path) {
		return next(r)
	}

	return denied(r, "")
}

// denied is the page for an admin who may not do something. reason replaces
// its usual text.
func denied(r *web.Request, reason string) *web.Response {
	if r.ExpectsJSON() {
		return web.Abort(http.StatusForbidden)
	}

	return viewPage(r, "denied", reason).WithStatus(http.StatusForbidden)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}

	return *s
}
