# Changelog

This package follows [semantic versioning](https://semver.org). While it is at `0.x`, a minor version may change the API, and this file lists every such change under **Breaking**.

## 0.1.1

- pkg.go.dev finds the package with the search words `super-admin` and `superadmin` too. Nothing else changed.

## 0.1.0

The first release, for Laravel for Go 0.3 (`go.laravel.com v0.3.0`) and Go 1.27.1 or later. Tested on SQLite, PostgreSQL and MySQL.

### Resources

- `NewResource` builds list, create, edit, detail and delete pages from a model's struct fields, with `Columns` and `Fields` to choose them. Fields tagged `json:"-"` stay out of the lists, the exports and the forms.
- `ResourceOf.Grid` configures the list: columns with `Sortable`, `Searchable`, `Label`, `DateTime`, `Image`, `File`, `Link`, `Limit` and `Display`, relationship columns, filters, `Scope` tabs, and the query, order and page size. Admins can delete several rows at once and export a CSV file.
- `ResourceOf.Form` configures the create and edit pages with 19 inputs, including relationships and uploads to a storage disk, and the rules, defaults, help and choices of each.
- `ResourceOf.Show` configures the detail page: fields, dividers, buttons, your own content, and related rows with `One` and `Many`.
- A mistake in the configuration, such as a misspelled field, stops the application at startup.

### Pages and widgets

- `NewPage` adds a page to the panel, and `Admin.Dashboard` replaces the dashboard.
- Widgets `Box`, `InfoBox`, `Table`, `Tabs`, `Alert`, `Text`, `HTML`, `View`, `Row` and `Stack`, and `Span` for their width. An application can write its own with the `Widget` interface.

### Accounts and security

- Admin login with its own accounts and session keys, separate from the application's login, with "Remember me" and a limit on failed logins. Changing the password ends the account's other sessions.
- Pages for users, roles, permissions and the menu. Permissions decide which pages an account opens, with the same rules as the PHP edition, and the menu and the buttons show only what the admin may use.
- The menu page shows the menu as a tree. Admins drag items to another place or below another item, and choose icons from a list.
- Two-factor login with an authenticator app and recovery codes: off, optional, or required for everyone.
- Operation log of the admins' requests, with search, filters and export. Passwords, tokens and other secrets are left out.

### Look

- The Tailwind Light look, embedded in the module with its scripts and icon fonts.
- `Admin.Template` adds another look, with its own styles, scripts and views. Admins switch under **Admin > Templates**.
- `vendor:publish` copies a view into the application to change it.

### Extensions

- `Admin.Extend` installs an `Extension`, which adds menu items, permissions, routes, resources, views and assets.
- `extensions/logviewer` reads, searches, downloads and deletes the application's log files. Its summary counts the levels, puts equal errors together, and suggests how to solve them. `Suggest` adds your own advice.
- `extensions/scheduling` lists the scheduled tasks with their next and last runs. `AllowRun` adds a button that runs a console command.

### Commands and settings

- `admin:install`, `admin:create-user`, `admin:reset-password`, `admin:menu`, `admin:import`, `admin:two-factor` and `admin:template`.
- `ADMIN_PREFIX`, `ADMIN_TITLE`, `ADMIN_TEMPLATE`, `ADMIN_TWO_FACTOR`, `ADMIN_TWO_FACTOR_ISSUER`, `ADMIN_OPERATION_LOG`, `ADMIN_UPLOAD_DISK` and `ADMIN_UPLOAD_LIMIT`. The **Panel settings** page can replace some of them.

### Database

- Migrations for the same tables as the PHP edition. Each skips a table that already exists. Sharing a database with the PHP edition is intended, but not tested yet.
