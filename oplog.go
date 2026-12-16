package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"go.laravel.com/model"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// OperationLog is one request of an admin, in admin_operation_log.
type OperationLog struct {
	ID     int64 `json:"id"`
	UserID int64 `json:"user_id"`
	// Path has no slash at its start, as in the PHP edition.
	Path   string `json:"path"`
	Method string `json:"method"`
	IP     string `json:"ip" db:"ip"`
	// Input is the query and the form as JSON, without secrets.
	Input     string     `json:"input"`
	CreatedAt *time.Time `json:"created_at"`
	UpdatedAt *time.Time `json:"updated_at"`

	User *User `json:"user,omitzero" model:"belongs_to"`
}

// TableName keeps the table name the PHP edition uses.
func (OperationLog) TableName() string { return "admin_operation_log" }

const (
	filteredOut = "*****"
	// The table's column holds 64 KB on MySQL.
	longestValue = 1000
	longestInput = 60_000
)

// logOperation records the request before it runs. A log that can't be written
// is reported, and the request goes on.
func (a *Admin) logOperation(r *web.Request, next web.Next) *web.Response {
	if err := a.record(r); err != nil {
		r.Report(err)
	}

	return next(r)
}

func (a *Admin) record(r *web.Request) error {
	// Without the setting, the default applies.
	mode, _ := logChoice.current(r, a.cfg.OperationLog)
	reads := r.Method == http.MethodGet || r.Method == http.MethodHead
	path := strings.Trim(r.URL.Path, "/")
	logs := strings.Trim(a.url("auth/logs"), "/")
	if mode == "off" || reads && (mode == "changes" || path == logs || strings.HasPrefix(path, logs+"/")) {
		return nil
	}

	input, err := a.loggedInput(r)
	if err != nil {
		return err
	}

	// The log keeps a request that its sender canceled.
	return model.Create(context.WithoutCancel(r.Context()), &OperationLog{
		UserID: CurrentUser(r).ID, Path: shorten(storable(path), 255), Method: r.Method, IP: r.IP(), Input: input,
	})
}

// loggedInput returns the query and the form as JSON.
func (a *Admin) loggedInput(r *web.Request) (string, error) {
	input := map[string]any{}
	for name, values := range r.URL.Query() {
		input[name] = values[0]
		if len(values) > 1 || strings.HasSuffix(name, "[]") {
			input[name] = values
		}
	}
	// The handler answers a form that can't be read.
	if form, err := r.Bind[map[string]any](); err == nil {
		for name, value := range form {
			input[name] = value
		}
	}
	delete(input, "_token")
	delete(input, "_method")

	// A code for two-factor login is a secret too, though a model's code isn't.
	codes := strings.HasPrefix(r.URL.Path, a.url("auth/two-factor"))
	var clean func(name string, value any) any
	clean = func(name string, value any) any {
		if value != nil && value != "" && (a.secretInput(name) || codes && name == "code") {
			return filteredOut
		}
		switch value := value.(type) {
		case string:
			return shorten(value, longestValue)
		case []string:
			return cleanList(value, func(v string) any { return clean(name, v) })
		case []any:
			return cleanList(value, func(v any) any { return clean(name, v) })
		case map[string]any:
			cleaned := make(map[string]any, len(value))
			for key, v := range value {
				cleaned[key] = clean(key, v)
			}

			return cleaned
		}

		return value
	}

	var text bytes.Buffer
	encoder := json.NewEncoder(&text)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(clean("", input)); err != nil {
		return "", err
	}
	if text.Len() > longestInput {
		return `{"_":"The input was too long for the log."}`, nil
	}

	return strings.TrimSpace(text.String()), nil
}

func cleanList[T any](values []T, clean func(v T) any) []any {
	cleaned := make([]any, len(values))
	for i, value := range values {
		cleaned[i] = clean(value)
	}

	return cleaned
}

// secretInput reports whether an input holds a secret: one whose name says so,
// a password input, or a field that is left out of JSON.
func (a *Admin) secretInput(name string) bool {
	name = strings.ToLower(name)

	return a.secrets[strings.TrimSuffix(name, "[]")] || slices.ContainsFunc(
		[]string{"password", "passwd", "secret", "token", "api_key", "apikey", "recovery_code"},
		func(word string) bool { return strings.Contains(name, word) },
	)
}

// storable removes what a text column of PostgreSQL refuses.
func storable(text string) string {
	return strings.ReplaceAll(strings.ToValidUTF8(text, "�"), "\x00", "")
}

// shorten cuts a text after some characters.
func shorten(text string, characters int) string {
	if utf8.RuneCountInString(text) <= characters {
		return text
	}

	return string([]rune(text)[:characters-1]) + "…"
}

var methodColors = map[string]string{"GET": "success", "POST": "primary", "PUT": "info", "PATCH": "info", "DELETE": "danger"}

// logs is the pages of the operation log.
func (a *Admin) logs() *ResourceOf[OperationLog] {
	// The date doesn't break over lines.
	const when = "2\u00a0Jan\u00a02006 15:04:05"
	methods := make([]Option, len(httpMethods))
	for i, method := range httpMethods {
		methods[i] = Choice(method, method)
	}

	res := NewResource[OperationLog]("logs", "Operation log").
		Grid(func(g *Grid[OperationLog]) {
			g.Column("ID").Sortable()
			g.Column("User.Name", "User")
			g.Column("Method").Label(methodColors)
			g.Column("Path").Searchable().Limit(40)
			g.Column("IP").Searchable()
			g.Column("Input").Limit(30)
			g.Column("CreatedAt", "Time").Sortable().DateTime(when)
			g.Filter(func(f *Filter[OperationLog]) {
				f.Equal("UserID", "User").SelectFrom(accountOptions)
				f.Equal("Method").Select(methods...)
				f.Like("Path")
				f.Equal("IP")
				f.Between("CreatedAt", "Time")
			})
		}).
		Show(func(s *Show[OperationLog]) {
			s.Field("User.Name", "User")
			s.Field("Method").Label(methodColors)
			s.Field("Path")
			s.Field("IP")
			s.Field("CreatedAt", "Time").DateTime(when)
			s.Field("Input").Display(func(row OperationLog) any {
				var text bytes.Buffer
				if json.Indent(&text, []byte(row.Input), "", "  ") != nil {
					return row.Input
				}

				return text.String()
			})
		})
	res.name, res.readOnly = "auth.logs", true

	return res
}

func (a *Admin) logRoutes(route *routing.Router) {
	route.Prefix("/auth").Name("auth.").Group(a.log.routes)
}

func accountOptions(ctx context.Context) ([]Option, error) {
	users, err := model.Query[User]().OrderBy("name").Get(ctx)
	options := make([]Option, len(users))
	for i, user := range users {
		options[i] = Choice(user.ID, user.Name)
	}

	return options, err
}
