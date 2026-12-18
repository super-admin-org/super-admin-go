package helpers

import (
	"strings"
	"testing"

	"go.laravel.com/db"
)

func TestSplittingACommandLine(t *testing.T) {
	for line, want := range map[string]string{
		`migrate:status`:                 "migrate:status",
		`  make:model  Post --all `:      "make:model|Post|--all",
		`db:seed --class "Big Seeder"`:   "db:seed|--class|Big Seeder",
		`say 'it''s' ""`:                 "say|its|",
		`tinker --execute="echo 'x'"`:    "tinker|--execute=echo 'x'",
		`about`:                          "about",
		`cache:clear --tags=a,b "" next`: "cache:clear|--tags=a,b||next",
	} {
		args, err := splitArgs(line)
		if err != nil || strings.Join(args, "|") != want {
			t.Errorf("splitArgs(%q) = %q, %v; want %q", line, args, err, want)
		}
	}
	if _, err := splitArgs(`say "open`); err == nil {
		t.Error("an open quote was accepted")
	}
}

func TestReadingTheListOfCommands(t *testing.T) {
	groups := parseListing("Usage:\n  command\n\nCommands:\n  about  Show it\n admin\n  admin:make   Write a resource\n  admin:user\n")
	if len(groups) != 2 || groups[0].Name != "" || groups[1].Name != "admin" ||
		groups[1].Commands[0] != (commandInfo{"admin:make", "Write a resource"}) || groups[1].Commands[1] != (commandInfo{"admin:user", ""}) {
		t.Errorf("groups = %+v", groups)
	}
	if groups := parseListing("no commands"); groups != nil {
		t.Errorf("groups = %+v", groups)
	}
}

func TestTheTypesOfColumns(t *testing.T) {
	for column, want := range map[string]string{
		"character varying(255)": "string", "varchar": "string", "char(36)": "char", "bpchar": "char",
		"tinyint(1)": "boolean", "boolean": "boolean", "bigint unsigned": "bigInteger", "int8": "bigInteger",
		"integer": "integer", "int(11)": "integer", "smallint": "smallInteger", "numeric(8,2)": "decimal",
		"double precision": "double", "float": "float", "timestamp(0) without time zone": "timestamp",
		"datetime": "dateTime", "date": "date", "time": "time", "longtext": "longText", "text": "text",
		"jsonb": "json", "uuid": "uuid", "bytea": "binary", "blob": "binary", "inet": "ipAddress",
	} {
		if got := typeOfColumn(db.ColumnInfo{Name: "x", Type: column}); got != want {
			t.Errorf("typeOfColumn(%q) = %s, want %s", column, got, want)
		}
	}
	if got := typeOfColumn(db.ColumnInfo{Name: "user_id", Type: "integer"}); got != "foreignId" {
		t.Errorf("user_id is a %s", got)
	}

	for value, want := range map[string]string{
		"'draft'::character varying": "draft", "'it''s'": "it's", "0": "0", "('1.5')": "1.5", "false": "false",
		"nextval('posts_id_seq'::regclass)": "", "CURRENT_TIMESTAMP": "",
	} {
		got := defaultOf(&value)
		if text(got) != want || (got == nil) != (want == "") {
			t.Errorf("defaultOf(%q) = %v, want %q", value, got, want)
		}
	}
}

func TestGoNamesOfColumns(t *testing.T) {
	for column, want := range map[string]string{
		"title": "Title", "author_id": "AuthorID", "home_url": "HomeURL", "ip_address": "IPAddress", "created__at": "CreatedAt",
	} {
		if got := goName(column); got != want {
			t.Errorf("goName(%q) = %s, want %s", column, got, want)
		}
	}
}
