# Changelog

## Unreleased

### Phase 2

- Permission checks on every page but login and logout, with the PHP edition's `http_method` and `http_path` rules. An account without a permission for a page gets status 403.
- **Breaking:** accounts without a role can't open any page. Run `admin:install` after you upgrade: when there are no roles yet, it creates the Administrator role and gives it to the existing accounts.
- Pages for users, roles, permissions and the menu, and a User setting page to change your own name and password.
- Menu items with roles or a permission show only to the admins who have them. The menu may have any number of levels.
- The dashboard shows only the resources the admin may open.
- `User.Can`, `User.InRoles` and `User.IsAdministrator`. `CurrentUser` has its roles and permissions loaded.
- The timestamps of `User`, `Role`, `Permission` and `Menu` are pointers, because the PHP edition's seeder leaves them NULL.
- Resources can't use the slug `auth`, which the panel's own pages use.

### Phase 1

- `admin:install` also creates the Administrator role and the default permissions, and adds the Admin group to the menu.
- `admin:create-user` and `admin:reset-password`.
- "Remember me", in the panel's own encrypted cookie. Logging out or changing the password ends it on every device.
- A limit of 5 failed logins a minute for each account and IP address.
- Sessions are signed with the application's key, so everyone has to log in again once after this upgrade.

### Fixed

- Date fields never saved, because browsers send a time without a time zone. The panel reads and shows it as UTC.
- Decimal numbers can be entered in float fields.
- An empty number field is an error instead of `0`, and a number that doesn't fit its Go type is refused.
- Text rules also apply to named string types.
- Boxes that were all unchecked stay unchecked when the form comes back with an error.

### Phase 0

- Phase 0 spike of Super Admin for Laravel Go, built on `go.laravel.com` v0.3.0.
- Admin login with its own session keys (`_super_admin.*`), separate from the application's `auth.Session` login. Logout, return to the requested page, and sessions that end when the password changes.
- Migrations for the PHP edition's tables (`admin_users`, `admin_roles`, `admin_permissions`, `admin_menu`, the pivot tables, `admin_operation_log`, `admin_settings` and the two-factor columns). Each skips tables that already exist.
- `admin:install` command: the first account (`admin` / `admin`) and the default menu.
- `admin.NewResource[T]`: list, create, edit and delete pages built from a model's struct fields, with `Columns` and `Fields`, startup checks of field names, and binding limited to the form's fields.
- Tailwind Light views, CSS, JavaScript and icon fonts, embedded in the module and served at `/vendor/admin/`.
- Settings `ADMIN_PREFIX` and `ADMIN_TITLE`.
