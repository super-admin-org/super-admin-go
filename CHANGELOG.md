# Changelog

This package follows [semantic versioning](https://semver.org). While it is at `0.x`, a minor version may change the API, and this file lists every such change under **Breaking**.

## 0.6.0 (2026-12-29)

- New extension `extensions/appconfig`: the page Config keeps settings of the application, which admins change in the panel and the code reads with `appconfig.Get(ctx, "site.title", "My site")`. Install it with `Extend(appconfig.New())`, then run `migrate` and `admin:import`. A value whose name looks like a secret, such as `mail.password`, shows only in the form. Lists, detail pages, exports, the operation log and the change history mask it.
- The change history masks a value whose row is named like a secret, such as a row with the name `mail.password` and a column `value`. It kept those values as they were. Entries that exist don't change: `admin:history --prune=<days>` deletes the ones that are older.
- `Column.Copyable` takes a function, for a button that copies another text than the value.
- `Registrar.Secret` tells an extension whether a name is one of a secret.

## 0.5.0 (2026-12-24)

The features of the PHP edition's 2.2.0 and 2.2.1. After the update:

1. Run the application's `migrate` command. It adds the change history table and the columns of the user hierarchy, and the panel doesn't open without them.
2. Run `admin:menu` to add the page Change history to the menu.
3. Run `admin:redact-log` once. It masks the secrets that older versions kept in the operation log.

### User hierarchy

- Admin accounts form a tree, and permissions and list rows flow up it: an admin also has the permissions of the users below them, and sees their rows. The Administrator role never flows up.
- Roles have a level. While the hierarchy is on, nobody but an administrator changes a user, or gives a role, above their own level, gives a permission they don't have, or manages users who aren't below them.
- `ResourceOf.OwnedBy` names the field with the admin who owns a row. Lists, exports, forms, detail pages, deletes and actions then reach only the rows of the admin and of the users below them. `Owned` applies the same limit to your own queries.
- Administrators find the switches and the tree above Admin > Users, and the command `admin:hierarchy` changes them. Each user can have values of their own. A new panel starts with the hierarchy on. A panel that has accounts keeps it off until you turn it on.

### Change history

- Admin > Change history keeps the old and new values of what admins create, change and delete in the panel, the links of a row, and the uploads they delete. Only administrators open it.
- One change, or everything of the same request, can be rolled back. The page asks before a rollback overwrites newer values, and a rollback can be rolled back too. Deleted uploads wait in the private disk `local`, in the folder `admin-trash`.
- The models of the resources are kept without configuration. `ResourceOf.Untracked` leaves one out, and `Admin.Track` adds a model that has no resource. `ADMIN_HISTORY=off` stops recording.
- `admin:history` shows how much is kept, and `admin:history --prune=90` deletes what is older than 90 days.

### Secrets

- The operation log and the history mask secrets by name at any depth, in JSON texts and in pairs of a name and a value too. `ADMIN_SENSITIVE_FIELDS` adds names. The mask is `*****-filtered-out-*****`, as in the PHP edition; it was `*****`.
- A secret that was typed into a form no longer stays in the session when the form has an error.

### User manuals

- The panel's own pages and the application's pages have a switch each, in Admin > Panel settings, in `ADMIN_MANUAL_SUPER_ADMIN` and `ADMIN_MANUAL_PROJECT`, and in the command `admin:manual`.
- **Breaking:** the manuals of the application's pages are hidden by default. `ADMIN_MANUAL_PROJECT=show` or `admin:manual --project=show` brings them back.

## 0.4.0 (2026-12-21)

Run the application's `migrate` command after the update: the menu table gets the column `is_visible`, and the panel doesn't open without it.

- Admin > Menu has a switch on each item. Switched off, the item and everything inside it leave the sidebar of every admin, administrators too, and a group whose items are all hidden goes with them. The switch saves at once. The page itself still opens for those who may open it: permissions protect it, not the switch.
- `Menu.Hidden` holds the switch in code, and `admin:export-seed` keeps it. The column is the one of the PHP edition's 2.1.0, so both editions can share a database.
- Fixed: the sidebar of the light template marks the page you are on, and the page behind an open dialog is darkened. The styles of both were missing from the built stylesheet.

## 0.3.0 (2026-12-20)

- Every page shows a user manual under its content: what the page is for, the pages to fill in before it (such as the permissions before the roles), and its numbered steps. The button "Show the steps on the page" puts each step's number on its part of the page, and a link opens the full manual with pictures on super-admin.org.
- The manuals are in English and Bangla. Admin > Panel settings chooses the language (English, Bangla, or both), hides every manual, or hides the manual of chosen pages. `ADMIN_MANUAL` and `ADMIN_MANUAL_LANGUAGE` set the defaults.
- The application's resources get the manuals of lists, forms and detail pages. `Admin.Manual` writes the manual of one of the application's pages, and `Registrar.Manual` that of an extension's page. The extensions Log viewer, Scheduling and Helpers have manuals for their pages.
- The footer and the login pages link to https://super-admin.org/.
- The panel's footer and the `admin` command show the right version. 0.2.1 showed 0.1.1.

## 0.2.1 (2026-12-20)

The first release with the changes below. The tag `v0.2.0` points at the code of 0.1.1 by mistake, so use 0.2.1.

### Forms

- 21 more inputs: `URL`, `IP`, `Phone`, `Color`, `Time`, `Month`, `Year`, `Currency`, `Rate`, `Slider`, `Icon`, `Timezone`, `Listbox`, `Tags`, `List`, `KeyValue`, `MultipleFile`, `MultipleImage`, `DateRange`, `DatetimeRange` and `TimeRange`.
- `Divider`, `HTML` and `Fieldset` arrange a form. A fieldset can start `Collapsed`.
- Options `Buttons` and `Cards` for `Radio` and `Checkbox`, `Prepend`, `Append` and `Symbol` for text and number inputs, and `Range` and `Step` for numbers and sliders.
- Errors of the items of a list show under the list.
- `Tab` and `Row` arrange fields, and `When` shows fields only while another input has a value. A request neither checks nor writes the hidden ones.
- `HasMany` edits the rows of a `has_many` relationship in a table. `Rows` edits a `db.JSON[[]T]` column as a table, and `Embeds` a `db.JSON[T]` column as a group of inputs.
- `Readonly` and `Disable` show a value that the admin can't change.
- The footer asks where to go after saving: the list, the detail page, the edit page or a new create page.

### Lists

- Column options `Prefix`, `Suffix`, `Copyable`, `Secret`, `ProgressBar`, `Downloadable`, `Carousel`, `Table`, `QRCode`, `Expand`, `Modal`, `Help` and `Hide`.
- Edit in the list with `Editable`, `Textarea`, `Switch`, `Select`, `Radio`, `Checkbox` and `Grid.SwitchGroup`. The form's rules check the change, and the hooks run. `Orderable` moves rows up and down.
- Filters `NotEqual`, `NotIn`, `StartsWith`, `EndsWith`, `Day`, `Month`, `Year`, `Time`, `Group` and `Where`, with the options `Help`, `Hidden` and `Selector`. `Column.Filter` puts a filter in a column's heading.
- A column menu, `TotalRow`, `Header`, `Footer`, `FixHeader`, `FixColumns`, `DoubleClick`, `HotKeys` and `QuickCreate`.
- `RowAction`, `BatchAction` and `GridAction` run your code on rows, with a form of their own when they need input. `BatchEdit` opens the edit pages of the checked rows one after another.
- Exports as Excel workbooks, besides CSV.
- Column options `Using`, `JSON`, `HTML` and `FileSize`, which detail pages use too.
- Action options `Detail`, which shows a row action on the detail page too, `Then`, which opens another page after it, and `Alert`. An action's message shows in a note that goes away by itself, or with `Alert` in a dialog.
- `Grid.Sortable` lets the admin drag the rows into order by a handle, or move them with the arrow keys, and save the order with **Save order**. A whole-number field keeps the order.

### Pages and widgets

- `NewForm` adds a page with a form whose input is a struct of your own, and `NewSteps` a page of forms that the admin fills in one after another.
- Widgets `Callout`, `Carousel` and `Collapse`.
- `Admin.Navbar` adds widgets to the top bar.
- The operation log leaves out the passwords of action forms too.

### Commands

- `admin` lists the panel's commands.
- `admin:permissions` adds permissions for the resources and pages: list, view, create, edit, delete, and the actions of a list.
- `admin:menu --dry-run` shows the items that the command would add.
- `admin:export-seed` writes the menu, roles and permissions, and with `--users` the accounts, to a seeder of the application. `RestoreTables` puts them back.
- `admin:make`, `admin:action`, `admin:form` and `admin:extend` write a resource built from a model's fields, an action, a form page and an extension to the application.

### Extensions

- The **Helpers** extension: a scaffold that writes a model, a migration and a resource from a form or from an existing table, a database terminal, a page that runs the application's commands, and a list of the routes.
- `Registrar.MenuGroup` and `SubMenu` put an extension's menu items in a group.

### Look

- The package comes with a second template, **Bootstrap Classic**: the look of the PHP package's template of the same name, with its own login and two-factor pages, over the same pages and scripts as Tailwind Light. Choose it under **Admin > Templates**, or with `ADMIN_TEMPLATE=bootstrap-classic`. An application's template may extend it.

### Resources

- Hooks `Saving`, `Saved`, `Deleting` and `Deleted` run in the transaction of the save or the delete. `Refuse` stops it with a message for the admin.
- `Tree` shows the rows as a tree that the admin orders by dragging, with `MaxDepth`, `Branch` and `Query`. `Form.TreeParent` chooses a row's parent. Deleting a row of a tree deletes the rows below it too.

### Breaking

- A `db.JSON[map[string]string]` field now shows on the default pages, with a `KeyValue` input on the forms. Before, the panel left it out. List the fields with `Columns` and `Fields`, or use `Form`, to leave it out again.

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

### Extensions

- The **Helpers** extension: a scaffold that writes a model, a migration and a resource from a form or from an existing table, a database terminal, a page that runs the application's commands, and a list of the routes.
- `Registrar.MenuGroup` and `SubMenu` put an extension's menu items in a group.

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
