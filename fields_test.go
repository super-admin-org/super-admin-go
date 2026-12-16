package admin

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

type article struct {
	ID          int64
	Title       string
	Body        string
	Summary     *string
	Views       int64
	Published   bool
	PublishedAt *time.Time
	Rating      float64
	AuthorName  string    `db:"author"`
	Secret      string    `db:"-"`
	Tags        []string  `db:"tags"`
	Author      *struct{} `model:"belongs_to"`
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func TestModelFieldsReadsColumnsFromTheStruct(t *testing.T) {
	fields, err := modelFields(reflect.TypeFor[article]())
	if err != nil {
		t.Fatal(err)
	}

	got := map[string]string{}
	inputs := map[string]string{}
	for _, f := range fields {
		got[f.Name] = f.Column
		inputs[f.Name] = f.Input
	}

	want := map[string]string{
		"ID": "id", "Title": "title", "Body": "body", "Summary": "summary", "Views": "views",
		"Published": "published", "PublishedAt": "published_at", "Rating": "rating",
		"AuthorName": "author", "CreatedAt": "created_at", "UpdatedAt": "updated_at",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("columns = %v, want %v", got, want)
	}

	for name, input := range map[string]string{
		"Title": "text", "Body": "textarea", "Views": "number", "Rating": "number",
		"Published": "checkbox", "PublishedAt": "datetime",
	} {
		if inputs[name] != input {
			t.Errorf("%s input = %q, want %q", name, inputs[name], input)
		}
	}
}

func TestModelFieldsNeedsAStructWithAnID(t *testing.T) {
	if _, err := modelFields(reflect.TypeFor[string]()); err == nil {
		t.Error("a string was accepted as a model")
	}
	if _, err := modelFields(reflect.TypeFor[struct{ Name string }]()); err == nil {
		t.Error("a struct without ID was accepted as a model")
	}
}

func TestResourceDefaultsSkipKeysAndTimestampsInTheForm(t *testing.T) {
	res := NewResource[article]("articles", "Articles")
	if err := res.check(Config{}); err != nil {
		t.Fatal(err)
	}

	var form []string
	for _, ff := range res.form.fields {
		form = append(form, ff.field.Name)
	}
	if got := strings.Join(form, ","); got != "Title,Body,Summary,Views,Published,PublishedAt,Rating,AuthorName" {
		t.Fatalf("form fields = %s", got)
	}
	if len(res.grid.columns) != 11 {
		t.Fatalf("grid has %d columns, want 11", len(res.grid.columns))
	}
}

func TestResourceRejectsAMisspelledField(t *testing.T) {
	err := NewResource[article]("articles", "Articles").Columns("Titel").check(Config{})
	if err == nil || !strings.Contains(err.Error(), `"Titel"`) {
		t.Fatalf("err = %v, want a message naming Titel", err)
	}

	if err := NewResource[article]("articles", "Articles").Fields("Tags").check(Config{}); err == nil {
		t.Fatal("a []string field was accepted in the form")
	}
}

func TestDisplayFormatsValues(t *testing.T) {
	when := time.Date(2026, 12, 15, 9, 30, 0, 0, time.UTC)
	var none *string
	for _, c := range []struct {
		value any
		want  string
	}{
		{true, "Yes"},
		{false, "No"},
		{when, "2026-12-15 09:30"},
		{&when, "2026-12-15 09:30"},
		{time.Time{}, ""},
		{none, ""},
		{int64(42), "42"},
	} {
		if got := display(reflect.ValueOf(c.value)); got != c.want {
			t.Errorf("display(%v) = %q, want %q", c.value, got, c.want)
		}
	}
}
