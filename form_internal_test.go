package admin

import (
	"reflect"
	"strings"
	"testing"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/numeric"
)

type writer struct {
	ID   int64
	Name string
}

// Alive is the scope of book.Living.
func (writer) Alive(q *db.Query) *db.Query { return q.WhereNotNull("name") }

type book struct {
	ID        int64
	Title     string
	Password  string
	Token     string `json:"-"`
	Pages     int64
	Price     numeric.Decimal
	Printed   date.Date
	Public    bool
	Tags      db.JSON[[]string]
	Settings  db.JSON[map[string]string]
	Cover     *string
	WriterID  *int64
	EditorKey int64 `db:"editor"`

	Writer  *writer  `model:"belongs_to"`
	Editor  *writer  `model:"belongs_to,foreign_key=editor"`
	Checker *writer  `model:"belongs_to"`
	Fans    []writer `model:"belongs_to_many"`
	Living  []writer `model:"belongs_to_many,scope=Alive"`
	Sellers []writer `model:"has_many"`
	Lines   []line   `model:"has_many"`
	Specs   db.JSON[[]spec]
	Info    db.JSON[spec]
}

// line is a row of book.Lines.
type line struct {
	ID     int64
	BookID int64
	Note   string
}

// spec is a row of book.Specs, and book.Info.
type spec struct {
	Name string
	Size int64
}

func TestFormMistakesStopTheApplication(t *testing.T) {
	choice := Choice("a", "A")
	for want, build := range map[string]func(f *Form[book]){
		`no field "Titel"`:                  func(f *Form[book]) { f.Text("Titel") },
		"which the input text can't edit":   func(f *Form[book]) { f.Text("Pages") },
		"which the input date can't edit":   func(f *Form[book]) { f.Date("Title") },
		"holds whole numbers":               func(f *Form[book]) { f.Decimal("Pages") },
		"can't write the ID":                func(f *Form[book]) { f.Number("ID") },
		"has no fields":                     func(*Form[book]) {},
		`two fields write "title"`:          func(f *Form[book]) { f.Text("Title"); f.Textarea("Title") },
		"needs Options":                     func(f *Form[book]) { f.Select("Title") },
		"has no choices":                    func(f *Form[book]) { f.Text("Title").Options(choice) },
		`"a" of "pages" isn't a int64`:      func(f *Form[book]) { f.Select("Pages").Options(choice) },
		"a choice of \"title\" is empty":    func(f *Form[book]) { f.Radio("Title").Options(Choice("", "None")) },
		"can't be Optional":                 func(f *Form[book]) { f.Number("Pages").Optional() },
		"can't have a Default":              func(f *Form[book]) { f.Image("Cover").Default("x.png") },
		"can't be Unique":                   func(f *Form[book]) { f.Image("Cover").Unique() },
		"can't be Confirmed":                func(f *Form[book]) { f.Text("Title").Confirmed() },
		"can't Show a value":                func(f *Form[book]) { f.Text("Title").Show(func(book) any { return 1 }) },
		"it has no Disk":                    func(f *Form[book]) { f.Text("Title").Disk("s3") },
		`no relationship "Author"`:          func(f *Form[book]) { f.BelongsTo("Author", "Name") },
		"is a belongs_to_many":              func(f *Form[book]) { f.BelongsTo("Fans", "Name") },
		"is a has_many":                     func(f *Form[book]) { f.BelongsToMany("Sellers", "Name") },
		`no field "Nick"`:                   func(f *Form[book]) { f.BelongsTo("Writer", "Nick") },
		`writes the column "checker_id"`:    func(f *Form[book]) { f.BelongsTo("Checker", "Name") },
		`"living" needs Options`:            func(f *Form[book]) { f.BelongsToMany("Living", "Name") },
		`no field "Nothing"`:                func(f *Form[book]) { f.Display("Nothing") },
		"the model has no field \"Extras\"": func(f *Form[book]) { f.Checkbox("Extras") },
		"so it has no Buttons":              func(f *Form[book]) { f.Text("Title").Buttons() },
		"so it has no Range":                func(f *Form[book]) { f.Text("Title").Range(1, 2) },
		"minimum is above its maximum":      func(f *Form[book]) { f.Slider("Pages").Range(9, 1) },
		"needs a Step above 0":              func(f *Form[book]) { f.Number("Pages").Step(0) },
		"can't Prepend a text":              func(f *Form[book]) { f.Textarea("Title").Prepend("x") },
		"it can't be Collapsed":             func(f *Form[book]) { f.Text("Title").Collapsed() },
		`fieldset "Empty" has no fields`:    func(f *Form[book]) { f.Fieldset("Empty", func(*Form[book]) {}) },
		"which the input keyvalue can't":    func(f *Form[book]) { f.KeyValue("Tags") },
		"which the input tags can't":        func(f *Form[book]) { f.Tags("Settings") },
		"holds decimals":                    func(f *Form[book]) { f.Year("Price") },
		`refers to the column "book_id"`:    func(f *Form[book]) { HasMany(f, "Sellers", func(f *Form[writer]) { f.Text("Name") }) },
		"needs a has_many":                  func(f *Form[book]) { HasMany(f, "Writer", func(f *Form[writer]) { f.Text("Name") }) },
		"and its form is for admin.writer":  func(f *Form[book]) { HasMany(f, "Lines", func(f *Form[writer]) { f.Text("Name") }) },
		"can't hold the input radio":        func(f *Form[book]) { HasMany(f, "Lines", func(f *Form[line]) { f.Radio("Note").Options(choice) }) },
		"is its foreign key":                func(f *Form[book]) { HasMany(f, "Lines", func(f *Form[line]) { f.Number("BookID") }) },
		`HasMany("Lines") has no fields`:    func(f *Form[book]) { HasMany(f, "Lines", func(*Form[line]) {}) },
		"needs a field of the type":         func(f *Form[book]) { Rows(f, "Info", func(f *Form[spec]) { f.Text("Name") }) },
		"can't hold the input fieldset": func(f *Form[book]) {
			Embeds(f, "Info", func(f *Form[spec]) { f.Fieldset("Set", func(f *Form[spec]) { f.Text("Name") }) })
		},
		"takes no Default": func(f *Form[book]) {
			HasMany(f, "Lines", func(f *Form[line]) { f.Text("Note") }).Default("x")
		},
		"can't be Readonly, disabled": func(f *Form[book]) {
			Rows(f, "Specs", func(f *Form[spec]) { f.Text("Name").Readonly() })
		},
		`"specs" has no value`: func(f *Form[book]) {
			Rows(f, "Specs", func(f *Form[spec]) { f.Text("Name") }).When("x", func(f *Form[book]) { f.Text("Title") })
		},
		"a Row has 1 fields": func(f *Form[book]) { f.Row(func(f *Form[book]) { f.Text("Title") }) },
		"a Row has 5 fields": func(f *Form[book]) {
			f.Row(func(f *Form[book]) {
				f.Text("Title")
				f.Number("Pages")
				f.Decimal("Price")
				f.Date("Printed")
				f.Switch("Public")
			})
		},
		`the tab "Empty" has no fields`: func(f *Form[book]) { f.Tab("Empty", func(*Form[book]) {}) },
		"can't be Readonly":             func(f *Form[book]) { f.Fieldset("Set", func(f *Form[book]) { f.Text("Title") }).Readonly() },
		"can't be Disable":              func(f *Form[book]) { f.Display("Title").Disable() },
		"has no value, so it can't have": func(f *Form[book]) {
			f.Fieldset("Set", func(f *Form[book]) { f.Text("Title") }).When("x", func(f *Form[book]) { f.Number("Pages") })
		},
		"so its When can't change":  func(f *Form[book]) { f.Switch("Public").Readonly().When(true, func(f *Form[book]) { f.Text("Title") }) },
		`the when "" has no fields`: func(f *Form[book]) { f.Switch("Public").When(true, func(*Form[book]) {}) },
	} {
		err := NewResource[book]("books", "Books").Form(build).check(Config{})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want %q", err, want)
		}
	}

	if err := NewResource[book]("books", "Books").Fields("Title").Form(func(f *Form[book]) { f.Text("Title") }).check(Config{}); err == nil {
		t.Error("Fields and Form were accepted together")
	}
	if err := NewResource[book]("books", "Books").Fields("Tags").check(Config{}); err == nil || !strings.Contains(err.Error(), "needs choices") {
		t.Errorf("err = %v, want a hint to use Form", err)
	}
}

func TestDefaultPagesLeaveOutSecrets(t *testing.T) {
	res := NewResource[book]("books", "Books")
	if err := res.check(Config{}); err != nil {
		t.Fatal(err)
	}

	var columns, inputs []string
	for _, c := range res.grid.columns {
		columns = append(columns, c.name)
	}
	for _, ff := range res.form.fields {
		inputs = append(inputs, ff.field.Name+":"+ff.input)
	}
	if got := strings.Join(columns, " "); got != "ID Title Pages Price Printed Public Tags Settings Cover WriterID EditorKey" {
		t.Errorf("columns = %s", got)
	}
	if got := strings.Join(inputs, " "); got != "Title:text Password:password Pages:number Price:number Printed:date Public:checkbox Settings:keyvalue Cover:text WriterID:number EditorKey:number" {
		t.Errorf("inputs = %s", got)
	}
}

func TestInitialKeepsWholeLetters(t *testing.T) {
	for name, want := range map[string]string{"ada": "A", "আলী": "আ", "": ""} {
		if got := initial(&User{Name: name}); got != want {
			t.Errorf("initial(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestBelongsToFindsItsForeignKey(t *testing.T) {
	f := newForm[book](must(modelFields(reflect.TypeFor[book]())), "")
	f.BelongsTo("Writer", "Name")
	f.BelongsTo("Editor", "Name", "Edited by")
	if err := f.check(); err != nil {
		t.Fatal(err)
	}
	if got := f.fields[0].name + " " + f.fields[1].name + " " + f.fields[1].label; got != "writer_id editor Edited by" {
		t.Errorf("foreign keys = %s", got)
	}
}

func must[T any](value T, err error) T {
	if err != nil {
		panic(err)
	}

	return value
}

func TestValueTextAndTextValueAreOpposites(t *testing.T) {
	for _, value := range []any{"a", true, false, int8(-5), uint32(7), 1500000.25, float32(0.1), numeric.MustParse("19.90"), must(date.Parse("2026-12-16"))} {
		v := reflect.ValueOf(value)
		back, err := textValue(v.Type(), valueText(v))
		if err != nil || !reflect.DeepEqual(back.Interface(), value) {
			t.Errorf("%T %v became %v, %v", value, value, back, err)
		}
	}
	if got := display(reflect.ValueOf(1500000.25)); got != "1500000.25" {
		t.Errorf("display = %s", got)
	}
}
