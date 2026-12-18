package helpers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/process"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	admin "github.com/super-admin-org/super-admin-go"
)

const (
	// rowLimit is how many rows of a query the page shows.
	rowLimit = 1000
	// queryLimit is how long a query may take.
	queryLimit = 30 * time.Second
	// outputLimit is how many characters of a command's output the page
	// shows: its end.
	outputLimit = 100_000
)

// terminal answers the requests of the database terminal, the commands, and
// the routes.
type terminal struct {
	base    string
	program *binary
	timeout time.Duration
	cfg     *config.Config
}

// readWords start the statements that return rows.
var readWords = []string{"select", "with", "show", "pragma", "explain", "describe", "desc", "values", "table"}

// sqlPage is what the database terminal shows.
type sqlPage struct {
	Connections []string
	Connection  string
	Query       string
	// Ran is whether the page shows a result: Error, or the rows or the
	// count of changed rows.
	Ran   bool
	Error string
	sqlResult
}

type sqlResult struct {
	Columns []string
	Rows    [][]sqlCell
	// Vertical shows each row as a list of its columns, as \G asks.
	Vertical bool
	// More is whether the query returned more rows than the page shows.
	More bool
	// Changed is how many rows a statement changed, or -1 for a query.
	Changed int64
	Took    string
}

// RowNumber numbers the rows from 1, for the rows shown as lists.
func (sqlResult) RowNumber(i int) int { return i + 1 }

type sqlCell struct {
	Text string
	Null bool
}

// connections returns the names of the database connections: default, then
// the named ones.
func (t *terminal) connections() []string {
	return append([]string{"default"}, slices.Sorted(maps.Keys(t.cfg.Database.Connections))...)
}

func (t *terminal) database(r *web.Request) *web.Response {
	return t.sqlPage(r, sqlPage{Connection: "default"})
}

func (t *terminal) sqlPage(r *web.Request, page sqlPage) *web.Response {
	page.Connections = t.connections()

	return admin.Page(r, "Database terminal", admin.View{Name: "admin-ext-helpers::database", Data: page})
}

// runDatabase runs the query and shows its result under it.
func (t *terminal) runDatabase(r *web.Request) *web.Response {
	var in struct {
		Connection string `json:"connection"`
		Query      string `json:"query"`
	}
	err := r.ValidateInto(&in,
		rule.Field(&in.Connection, rule.Required, rule.In(t.connections()...)),
		rule.Field(&in.Query, rule.Required),
	)
	if err != nil {
		return web.Fail(err)
	}

	page := sqlPage{Connection: in.Connection, Query: in.Query, Ran: true}
	ctx := context.Context(r)
	if in.Connection != "default" {
		ctx = db.Connection(ctx, in.Connection)
	}
	ctx, cancel := context.WithTimeout(ctx, queryLimit)
	defer cancel()
	result, err := runSQL(ctx, in.Query)
	if err != nil {
		page.Error = err.Error()
	}
	page.sqlResult = result

	return t.sqlPage(r, page)
}

// runSQL runs one statement. A query that ends with \G shows each row as a
// list, as the MySQL client does.
func runSQL(ctx context.Context, query string) (result sqlResult, err error) {
	query = strings.TrimSpace(query)
	result = sqlResult{Changed: -1}
	if trimmed, ok := strings.CutSuffix(query, `\G`); ok {
		query, result.Vertical = trimmed, true
	}
	query = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(query), ";"))
	first, _, _ := strings.Cut(strings.ToLower(strings.TrimLeft(query, "( \t\r\n")), " ")
	conn := db.From(ctx)
	started := time.Now()
	defer func() { result.Took = took(time.Since(started)) }()

	if !slices.Contains(readWords, strings.TrimSpace(first)) {
		done, err := conn.ExecContext(ctx, query)
		if err != nil {
			return result, err
		}
		result.Changed, _ = done.RowsAffected()

		return result, nil
	}

	rows, err := conn.QueryContext(ctx, query)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	if result.Columns, err = rows.Columns(); err != nil {
		return result, err
	}
	for rows.Next() {
		if len(result.Rows) == rowLimit {
			result.More = true

			break
		}
		values := make([]any, len(result.Columns))
		targets := make([]any, len(values))
		for i := range values {
			targets[i] = &values[i]
		}
		if err := rows.Scan(targets...); err != nil {
			return result, err
		}
		row := make([]sqlCell, len(values))
		for i, value := range values {
			row[i] = cellOf(value)
		}
		result.Rows = append(result.Rows, row)
	}

	return result, rows.Err()
}

func cellOf(value any) sqlCell {
	switch value := value.(type) {
	case nil:
		return sqlCell{Text: "NULL", Null: true}
	case []byte:
		return sqlCell{Text: string(value)}
	case time.Time:
		return sqlCell{Text: value.Format("2006-01-02 15:04:05")}
	case sql.RawBytes:
		return sqlCell{Text: string(value)}
	}

	return sqlCell{Text: fmt.Sprint(value)}
}

func took(d time.Duration) string { return fmt.Sprintf("%.2f sec", d.Seconds()) }

// commandsPage is what the Commands page shows.
type commandsPage struct {
	Groups []commandGroup
	// Problem is why the commands couldn't be listed.
	Problem string
	Command string
	Ran     bool
	Output  string
	// Cut is whether Output is only the end of what the command printed.
	Cut      bool
	ExitCode int
	Error    string
	Took     string
}

type commandGroup struct {
	Name     string
	Commands []commandInfo
}

type commandInfo struct{ Name, Description string }

func (t *terminal) commands(r *web.Request) *web.Response {
	return t.commandsPage(r, commandsPage{Command: r.URL.Query().Get("command")})
}

func (t *terminal) commandsPage(r *web.Request, page commandsPage) *web.Response {
	listing, err := t.program.output(r, t.base, "list")
	if err != nil {
		page.Problem = err.Error()
	}
	page.Groups = parseListing(listing)

	return admin.Page(r, "Commands", admin.View{Name: "admin-ext-helpers::commands", Data: page})
}

// parseListing reads the commands from what the list command prints: those
// without a namespace, then each namespace under its name.
func parseListing(listing string) []commandGroup {
	var groups []commandGroup
	_, after, found := strings.Cut(listing, "Commands:")
	if !found {
		return nil
	}
	for line := range strings.SplitSeq(after, "\n") {
		line = strings.TrimRight(line, " \r")
		switch {
		case strings.TrimSpace(line) == "":
		case strings.HasPrefix(line, "  "):
			name, description, _ := strings.Cut(strings.TrimSpace(line), " ")
			if len(groups) == 0 {
				groups = append(groups, commandGroup{})
			}
			last := &groups[len(groups)-1]
			last.Commands = append(last.Commands, commandInfo{name, strings.TrimSpace(description)})
		default:
			groups = append(groups, commandGroup{Name: strings.TrimSpace(line)})
		}
	}

	return groups
}

// runCommand runs a command line in a process of its own and shows what it
// printed.
func (t *terminal) runCommand(r *web.Request) *web.Response {
	var in struct {
		Command string `json:"command"`
	}
	if err := r.ValidateInto(&in, rule.Field(&in.Command, rule.Required)); err != nil {
		return web.Fail(err)
	}
	args, err := splitArgs(in.Command)
	if err != nil {
		return web.Invalid("command", "The command can't be read: "+err.Error()+".")
	}
	if len(args) > 0 && args[0] == "laravel" {
		args = args[1:]
	}
	if len(args) == 0 {
		return web.Invalid("command", "Type a command, such as migrate:status.")
	}
	if name := args[0]; name == "serve" || strings.HasSuffix(name, ":work") || strings.HasSuffix(name, ":listen") || strings.HasSuffix(name, ":start") {
		return web.Invalid("command", name+" runs until it is stopped, so it can't run here.")
	}

	program, err := os.Executable()
	if err != nil {
		return web.Fail(err)
	}
	page := commandsPage{Command: in.Command, Ran: true}
	started := time.Now()
	result, err := process.Dir(t.base).Timeout(t.timeout).Run(r, program, slices.Concat(args[:1], []string{"--no-interaction"}, args[1:])...)
	page.Took = took(time.Since(started))
	if timeout, ok := errors.AsType[*process.TimeoutError](err); ok {
		result, err = timeout.Result, nil
		page.Error = fmt.Sprintf("The command was stopped after %s.", t.timeout)
	}
	if result != nil {
		page.ExitCode = result.ExitCode
		page.Output = strings.TrimSpace(strings.TrimSpace(result.Output) + "\n" + strings.TrimSpace(result.ErrorOutput))
		if len(page.Output) > outputLimit {
			page.Output, page.Cut = page.Output[len(page.Output)-outputLimit:], true
		}
	}
	if err != nil {
		page.Error = err.Error()
	}

	return t.commandsPage(r, page)
}

// routesPage is what the Routes page shows.
type routesPage struct {
	Routes  []routeRow
	Total   int
	Problem string
	// URI, Name, Handler and Method filter the routes, and Sort is "uri",
	// "-uri", or "".
	URI, Name, Handler, Method string
	Sort                       string
	SortURL                    string
}

type routeRow struct {
	Domain     string   `json:"domain"`
	Methods    []string `json:"methods"`
	URI        string   `json:"uri"`
	Name       string   `json:"name"`
	Handler    string   `json:"handler"`
	Middleware []string `json:"middleware"`
}

// uriPart is a piece of a route's URI: text, or a parameter in braces.
type uriPart struct {
	Text  string
	Param bool
}

// Parts splits the URI into its text and its parameters.
func (row routeRow) Parts() []uriPart {
	var parts []uriPart
	rest := row.URI
	for rest != "" {
		start := strings.Index(rest, "{")
		end := strings.Index(rest, "}")
		if start < 0 || end < start {
			parts = append(parts, uriPart{Text: rest})

			break
		}
		if start > 0 {
			parts = append(parts, uriPart{Text: rest[:start]})
		}
		parts = append(parts, uriPart{Text: rest[start : end+1], Param: true})
		rest = rest[end+1:]
	}

	return parts
}

// Color returns the class of a method's badge.
func (routeRow) Color(method string) string {
	switch method {
	case "GET":
		return "bg-success"
	case "POST":
		return "bg-primary"
	case "PUT":
		return "bg-warning"
	case "PATCH":
		return "bg-info"
	case "DELETE":
		return "bg-danger"
	}

	return "bg-secondary"
}

func (t *terminal) routes(r *web.Request) *web.Response {
	query := r.URL.Query()
	page := routesPage{
		URI: strings.TrimSpace(query.Get("uri")), Name: strings.TrimSpace(query.Get("name")),
		Handler: strings.TrimSpace(query.Get("handler")), Method: strings.ToUpper(strings.TrimSpace(query.Get("method"))),
		Sort: query.Get("sort"),
	}
	var all []routeRow
	out, err := t.program.output(r, t.base, "route:list", "--json")
	if err == nil {
		err = json.Unmarshal([]byte(out), &all)
	}
	if err != nil {
		page.Problem = err.Error()
	}
	page.Total = len(all)
	for _, route := range all {
		answers := page.Method == "" || len(route.Methods) == 0 || slices.Contains(route.Methods, page.Method)
		if answers && contains(route.URI, page.URI) && contains(route.Name, page.Name) && contains(route.Handler, page.Handler) {
			page.Routes = append(page.Routes, route)
		}
	}
	switch page.Sort {
	case "uri":
		slices.SortStableFunc(page.Routes, func(a, b routeRow) int { return strings.Compare(a.URI, b.URI) })
	case "-uri":
		slices.SortStableFunc(page.Routes, func(a, b routeRow) int { return strings.Compare(b.URI, a.URI) })
	default:
		page.Sort = ""
	}
	next := map[string]string{"": "uri", "uri": "-uri", "-uri": ""}[page.Sort]
	sorted := r.URL.Query()
	sorted.Set("sort", next)
	if next == "" {
		sorted.Del("sort")
	}
	page.SortURL = "?" + sorted.Encode()

	return admin.Page(r, "Routes", admin.View{Name: "admin-ext-helpers::routes", Data: page})
}

// contains reports whether text contains part, in any case.
func contains(text, part string) bool {
	return strings.Contains(strings.ToLower(text), strings.ToLower(part))
}
