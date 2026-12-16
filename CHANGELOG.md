# Changelog

## Unreleased

### Phase 7

- Extensions: `Admin.Extend` installs an `Extension`, which adds menu items, permissions, routes, resources, views, assets, stylesheets and scripts through a `Registrar`. Mistakes stop the application at startup.
- `admin:import` adds the menu items and permissions of the extensions. The page **Admin > Extensions** lists them and does the same with a button.
- `Page` responds with a widget in the panel's layout.
- Extension `extensions/logviewer`: reads, searches, downloads and deletes the files in `storage/logs`.
- Extension `extensions/scheduling`: lists the scheduled tasks with their next and last runs. `AllowRun` adds a button that runs a console command.
- `adminStyles` and `adminScripts` also return the files of the extensions.

### Phase 6

- Two-factor login with an authenticator app (TOTP), from the admin's name in the top bar. Each code works once, an account may try 5 codes and then one every 3 minutes, and 8 recovery codes replace a lost phone. The mode is off, optional or required.
- Turning two-factor login on or off ends the account's other sessions and "Remember me" logins.
- The Users list shows who uses two-factor login, and an admin can reset it for someone else.
- Operation log of every request of an admin, with a page to search, filter, export and delete. Passwords, tokens, two-factor codes, password inputs and `json:"-"` fields are left out.
- Templates: `Admin.Template` adds a look with its own stylesheets, scripts and views, which may extend another one. Admins switch under **Admin > Templates**. Mistakes stop the application at startup.
- Panel settings page for the panel's name, the two-factor mode and what the operation log records. The choices replace the environment's.
- `admin:two-factor`, `admin:template`, and `admin:menu`, which adds the resources and pages that the menu lacks. Run it after you upgrade.
- `ADMIN_TEMPLATE`, `ADMIN_TWO_FACTOR`, `ADMIN_TWO_FACTOR_ISSUER` and `ADMIN_OPERATION_LOG`.
- The view functions `adminStyles` and `adminScripts`.
- **Changed:** the admin's name in the top bar opens a menu with User setting, Two-factor login and Log out.
- **Changed:** `admin:install` also adds the operation log, the templates and the panel settings to a new menu.
- **Changed:** copies of the views `layout` and `login` need `adminStyles` to show a template's styles, and a copy of `partials.header` needs a link to the two-factor page.

### Phase 5

- Every row has a detail page at `/<slug>/{id}`, with a **View** button in the list and on the edit form. Without configuration it shows the fields of the list and the form, except password and hidden inputs.
- `ResourceOf.Show` configures the page: `Field` with the options of a list column, `Divider`, `Title`, `With`, `Tool`, `Content`, `DisableList`, `DisableEdit` and `DisableDelete`. Mistakes stop the application at startup.
- Related rows on the detail page: `One` shows one row as a panel, and `Many` shows several as a table that sorts and has pages.
- Widgets: `Box`, `InfoBox`, `Table`, `Tabs`, `Alert`, `Text`, `HTML`, `View`, `Row`, `Stack` and `Span`. They escape text, and an application can write its own with the `Widget` interface.
- `NewPage` adds a page of widgets to the panel, and `Admin.Dashboard` replaces the dashboard.
- `URL` returns the link to a path of the panel.
- **Changed:** the buttons of a list's rows are icons. Their names show on hover and are read by screen readers.
- **Changed:** an empty slug, or one that starts or ends with a slash, stops the application at startup.

### Phase 4

- `ResourceOf.Form` configures the create and edit pages: `Text`, `Textarea`, `Email`, `Password`, `Number`, `Decimal`, `Select`, `MultipleSelect`, `Radio`, `Checkbox`, `Switch`, `Date`, `Datetime`, `Hidden`, `Display`, `File`, `Image`, `BelongsTo` and `BelongsToMany`. Mistakes stop the application at startup.
- Options for each input: `Rules`, `RulesFor`, `Unique`, `Required`, `Optional`, `Default`, `Help`, `Placeholder`, `Options`, `OptionsFrom`, `Confirmed`, `Disk`, `Directory` and `Show`.
- Uploads to a storage disk. Files are deleted when they are replaced, removed, or their row is deleted, unless another row uses them.
- Avatars for admin accounts, on the Users and User setting pages.
- `ADMIN_UPLOAD_DISK` and `ADMIN_UPLOAD_LIMIT`.
- Fields of type `numeric.Decimal`, `date.Date`, `uuid.UUID` and `db.JSON` lists.
- `Column.Image` also shows a path on a storage disk, and `Column.File` links to a file.
- The form explains when the database refuses a row.
- **Changed:** the default list, its exports and the default form leave out fields tagged `json:"-"`. The default list also leaves out `Password`, and `Fields("Password")` stores the password hashed.
- **Changed:** a relative path in a `Column.Image` is a path on the upload disk, not on the website. Values that start with `/` or `https://` stay as they are.
- **Changed:** Go 1.27.1 is the minimum. Go 1.27.0 has a bug in `database/sql` that can make a page hang.
- Fixed: large floats showed as `1.5e+06`, and the sidebar broke initials outside ASCII.

### Phase 3

- `ResourceOf.Grid` configures the list page: columns with `Sortable`, `Searchable`, `Label`, `DateTime`, `Image`, `Link`, `Limit` and `Display`, relationship columns such as `User.Name`, `With`, `Query`, `OrderBy`, `OrderByDesc` and `PerPage`. Mistakes stop the application at startup.
- Filters `Like`, `Equal`, `In`, `Between`, `Gt` and `Lt`, with choices from `Select` or `SelectFrom`, and `Scope` tabs.
- Deleting selected rows in one transaction, at `DELETE /<slug>/selected`.
- CSV export of all rows, the page or the selected rows, with the list's search, filters and order.
- Lists without `Grid` can be sorted by every column and searched in their text columns.
- New, Edit and Delete buttons show only when the admin's permissions allow them. Views can ask with `adminCan`.
- Deleting a row returns to the list with its search, filters and page, and explains when another table still uses the row.
- Booleans show a check mark or a cross. Headings write ID and URL in capitals.
- Tested on MySQL.
- **Breaking:** for a copied `grid` view, `Headers` are now structs (`Label`, `SortURL`, `Sorted`) and the cells' `Tags` have `Text` and `Class`.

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
