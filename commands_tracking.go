package admin

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/console"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/schema"
)

// requireTracking checks that the tables of version 0.5.0 are there.
func requireTracking(ctx context.Context) error {
	if err := requireTables(ctx); err != nil {
		return err
	}
	exists, err := schema.HasTable(ctx, "admin_change_history")
	if err == nil && !exists {
		err = errors.New("the change history table is missing: run `laravel migrate` first")
	}

	return err
}

// HierarchyCommand shows and changes the switches of the user hierarchy.
type HierarchyCommand struct {
	admin                    *Admin
	enable, disable          bool
	permissions, rows, users string
}

// Name returns the command's name.
func (*HierarchyCommand) Name() string { return "admin:hierarchy" }

// Description returns the command's summary.
func (*HierarchyCommand) Description() string { return "Show or change the user hierarchy switches" }

// Flags adds the command's options.
func (c *HierarchyCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&c.enable, "enable", false, "Turn the user hierarchy on")
	flags.BoolVar(&c.disable, "disable", false, "Turn the user hierarchy off")
	flags.StringVar(&c.permissions, "permissions", "", "Default for inheriting permissions: `on or off`")
	flags.StringVar(&c.rows, "rows", "", "Default for inheriting list rows: `on or off`")
	flags.StringVar(&c.users, "users", "", "Default for limiting the users page: `on or off`")
}

// Run changes the switches that the options name, and shows them all.
func (c *HierarchyCommand) Run(ctx context.Context, out *console.Console) error {
	if err := requireTracking(ctx); err != nil {
		return err
	}
	if c.enable && c.disable {
		return errors.New("give --enable or --disable, not both")
	}
	values := map[string]string{}
	if c.enable || c.disable {
		values["enable"] = switchValue(c.enable)
	}
	for name, value := range map[string]string{"permissions": c.permissions, "rows": c.rows, "users": c.users} {
		if value == "" {
			continue
		}
		if value != "on" && value != "off" {
			return fmt.Errorf("give --%s the value on or off", name)
		}
		values[name] = switchValue(value == "on")
	}
	if err := db.Transaction(ctx, func(ctx context.Context) error { return saveSwitches(ctx, values) }); err != nil {
		return err
	}

	settings, err := c.admin.hierarchySettings(ctx)
	if err != nil {
		return err
	}
	tree, err := loadUserTree(ctx)
	if err != nil {
		return err
	}
	rows := make([][]string, 0, len(hierarchySwitches)+2)
	for _, s := range hierarchySwitches {
		rows = append(rows, []string{s.name, switchText(settings[s.name])})
	}
	top := "-"
	if root := tree.root(c.admin.cfg.HierarchyRoot); root != 0 {
		top = strconv.FormatInt(root, 10)
	}
	out.Table([]string{"Switch", "Value"}, append(rows, []string{"Top user", top}, []string{"Users", strconv.Itoa(len(tree.ids))}))

	return nil
}

// HistoryCommand shows the change history and deletes old entries.
type HistoryCommand struct {
	admin *Admin
	prune int
	force bool
}

// Name returns the command's name.
func (*HistoryCommand) Name() string { return "admin:history" }

// Description returns the command's summary.
func (*HistoryCommand) Description() string {
	return "Show the change history's size, or delete its old entries"
}

// Flags adds the command's options.
func (c *HistoryCommand) Flags(flags *flag.FlagSet) {
	flags.IntVar(&c.prune, "prune", -1, "Delete the entries older than this many `days`, with their files in the trash")
	flags.BoolVar(&c.force, "force", false, "Delete without asking")
}

// Run shows the history unless --prune is given.
func (c *HistoryCommand) Run(ctx context.Context, out *console.Console) error {
	if err := requireTracking(ctx); err != nil {
		return err
	}
	if c.prune >= 0 {
		before := date.Now(ctx).AddDate(0, 0, -c.prune)
		if !c.force {
			sure, err := out.Confirm(ctx, fmt.Sprintf("Delete the history older than %d days? Those changes can't be rolled back any more.", c.prune), false)
			if err != nil || !sure {
				return err
			}
		}
		deleted, err := pruneHistory(ctx, before)
		if err != nil {
			return err
		}
		out.Successf("%d history entries deleted.", deleted)

		return nil
	}

	count, err := model.Query[ChangeRecord]().Count(ctx)
	if err != nil {
		return err
	}
	oldest := "-"
	first, err := model.Query[ChangeRecord]().OrderBy("id").First(ctx)
	if err == nil && first.CreatedAt != nil {
		oldest = first.CreatedAt.UTC().Format(time.DateTime)
	}
	if err != nil && !db.IsNotFound(err) {
		return err
	}
	out.Table([]string{"Change history", "Value"}, [][]string{
		{"Recording", switchText(c.admin.cfg.History)}, {"Entries", strconv.Itoa(count)}, {"Oldest", oldest},
	})

	return nil
}

// ManualCommand shows and changes which pages have a user manual.
type ManualCommand struct {
	admin                         *Admin
	superAdmin, project, language string
}

// Name returns the command's name.
func (*ManualCommand) Name() string { return "admin:manual" }

// Description returns the command's summary.
func (*ManualCommand) Description() string { return "Show or change which pages have a user manual" }

// Flags adds the command's options.
func (c *ManualCommand) Flags(flags *flag.FlagSet) {
	flags.StringVar(&c.superAdmin, "super-admin", "", "The manuals of the panel's own pages: `show or hide`")
	flags.StringVar(&c.project, "project", "", "The manuals of the application's pages: `show or hide`")
	flags.StringVar(&c.language, "language", "", "The language: `english, bangla or both`")
}

// Run changes what the options name, and shows the settings.
func (c *ManualCommand) Run(ctx context.Context, out *console.Console) error {
	if err := requireTables(ctx); err != nil {
		return err
	}
	for _, option := range []struct {
		choice      choice
		name, value string
		stored      string
	}{
		{manualSuperAdminChoice, "super-admin", c.superAdmin, storedSwitch(c.superAdmin)},
		{manualProjectChoice, "project", c.project, storedSwitch(c.project)},
		{manualLanguageChoice, "language", c.language, c.language},
	} {
		if option.value == "" {
			continue
		}
		if !option.choice.has(option.value) {
			return fmt.Errorf("give --%s one of: %s", option.name, strings.Join(option.choice.values(), ", "))
		}
		if err := saveSetting(ctx, option.choice.key, option.stored); err != nil {
			return err
		}
	}

	settings, err := loadSettings(ctx)
	if err != nil {
		return err
	}
	cfg := c.admin.cfg
	shown := func(choice choice, stored, fallback string) string {
		if choice.has(stored) {
			return stored
		}

		return fallback
	}
	out.Table([]string{"User manual", "Value"}, [][]string{
		{"All manuals", shown(manualChoice, settings[manualSetting], cfg.Manual)},
		{"Panel's own pages", shown(manualSuperAdminChoice, readSwitch(settings[manualSuperAdminSetting]), cfg.ManualSuperAdmin)},
		{"Application's pages", shown(manualProjectChoice, readSwitch(settings[manualProjectSetting]), cfg.ManualProject)},
		{"Language", shown(manualLanguageChoice, settings[manualLanguageSetting], cfg.ManualLanguage)},
	})

	return nil
}

// RedactLogCommand masks the secrets that older versions kept in the operation
// log.
type RedactLogCommand struct {
	admin  *Admin
	dryRun bool
}

// Name returns the command's name.
func (*RedactLogCommand) Name() string { return "admin:redact-log" }

// Description returns the command's summary.
func (*RedactLogCommand) Description() string {
	return "Mask passwords and other secrets in the operation log's old entries"
}

// Flags adds the command's options.
func (c *RedactLogCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&c.dryRun, "dry-run", false, "Count the entries that hold a secret, and change none")
}

var secretText = regexp.MustCompile(`(?i)passw|secret|token|recovery_code`)

// Run goes through the whole log. Running it again changes nothing.
func (c *RedactLogCommand) Run(ctx context.Context, out *console.Console) error {
	if err := requireTables(ctx); err != nil {
		return err
	}
	found, last := 0, int64(0)
	for {
		rows, err := model.Query[OperationLog]().WhereGt("id", last).OrderBy("id").Limit(500).Get(ctx)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			break
		}
		last = rows[len(rows)-1].ID
		for _, row := range rows {
			masked := c.admin.redactInput(row)
			if masked == row.Input {
				continue
			}
			found++
			if c.dryRun {
				continue
			}
			if _, err := db.Table("admin_operation_log").Where("id", "=", row.ID).Update(ctx, db.Values{"input": masked}); err != nil {
				return err
			}
		}
	}
	if c.dryRun {
		out.Infof("%d operation log entries hold a secret.", found)

		return nil
	}
	out.Successf("%d operation log entries masked.", found)

	return nil
}

// redactInput returns the input of a log entry without secrets.
func (a *Admin) redactInput(row OperationLog) string {
	value, err := decodeJSON(row.Input)
	if err != nil {
		if secretText.MatchString(row.Input) {
			return `{"input":"` + filteredOut + `"}`
		}

		return row.Input
	}
	before, _ := encodeJSON(value)
	after, err := encodeJSON(a.redact("", value, strings.Contains(row.Path, "auth/two-factor")))
	if err != nil || before == after {
		return row.Input
	}

	return after
}
