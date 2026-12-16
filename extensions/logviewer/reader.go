package logviewer

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// perPage is how many entries a page shows.
	perPage = 50
	// chunkSize is how much of a file is read at once.
	chunkSize = 256 << 10
	// scanLimit is how much of a file one request reads, so that a search in
	// a large file can't hold the server up.
	scanLimit = 16 << 20
	// shownLimit is how many characters of a value the page shows.
	shownLimit = 20_000
	// hidden stands in for a secret.
	hidden = "[hidden]"
)

var levels = []string{"error", "warning", "info", "debug"}

// secrets are the names of attributes whose value the page hides.
var secrets = []string{
	"password", "password_confirmation", "current_password", "token", "_token", "access_token", "refresh_token", "remember_token",
	"secret", "client_secret", "api_key", "apikey", "authorization", "cookie", "card_number", "cvv",
}

// entry is one line of a log file.
type entry struct {
	// Time is empty, as Level is, for a line that the framework's logger
	// didn't write.
	Time    string
	Level   string
	Message string
	Attrs   []attr
}

type attr struct {
	Key   string
	Value string
}

// Badge is the class of the level's color.
func (e entry) Badge() string {
	switch e.Level {
	case "error":
		return "bg-danger"
	case "warning":
		return "bg-warning"
	case "info":
		return "bg-info"
	}

	return "bg-secondary"
}

// filter chooses entries. Empty fields match all of them.
type filter struct {
	level  string
	search string
}

// result is a page of entries, the latest first.
type result struct {
	entries []entry
	// next is the offset that the entries before these end at, or 0 at the
	// start of the file.
	next int64
	// partly is whether scanLimit ended the page before it was full.
	partly bool
}

// read returns the entries that end before an offset, or the last ones of the
// file when the offset is negative. New entries go to the end of the file, so
// an offset stays right while the application writes.
func (v *viewer) read(name string, before int64, choose filter) (result, error) {
	file, err := os.Open(filepath.Join(v.dir, name))
	if err != nil {
		return result{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return result{}, err
	}
	if before < 0 || before > info.Size() {
		before = info.Size()
	}

	return readBack(file, before, choose, perPage, scanLimit)
}

// readBack reads lines from the offset before towards the start of the file.
func readBack(file io.ReaderAt, before int64, choose filter, page int, limit int64) (result, error) {
	var found result
	search := bytes.ToLower([]byte(choose.search))
	take := func(line []byte) {
		line = bytes.TrimRight(line, "\r\n")
		if len(line) == 0 || !bytes.Contains(bytes.ToLower(line), search) {
			return
		}
		if e := parse(line); choose.level == "" || e.Level == choose.level {
			found.entries = append(found.entries, e)
		}
	}

	// block holds what was read but isn't taken yet, and starts at pos.
	var block []byte
	pos := before
	for pos > 0 {
		size := min(chunkSize, pos)
		next := make([]byte, size, size+int64(len(block)))
		if _, err := file.ReadAt(next, pos-size); err != nil && err != io.EOF {
			return found, err
		}
		pos -= size
		block = append(next, block...)

		for len(block) > 0 {
			start := bytes.LastIndexByte(block[:len(block)-1], '\n') + 1
			// A line whose start wasn't read yet waits for the next chunk,
			// unless it alone is longer than the limit.
			endless := int64(len(block)) >= limit
			if start == 0 && pos > 0 && !endless {
				break
			}
			take(block[start:])
			block = block[:start]
			if len(found.entries) == page {
				found.next = pos + int64(start)

				return found, nil
			}
		}
		if before-pos >= limit {
			found.next = pos + int64(len(block))
			found.partly = found.next > 0

			return found, nil
		}
	}

	return found, nil
}

// parse reads a line of the framework's logger, which writes text or JSON.
// Any other line becomes a message as it is, and the first line of a crash an
// error.
func parse(line []byte) entry {
	if e, ok := parseJSON(line); ok {
		return e
	}
	if e, ok := parseText(string(line)); ok {
		return e
	}

	e := entry{Message: shorten(strings.ToValidUTF8(string(line), "�"))}
	if isCrash(e.Message) {
		e.Level = "error"
	}

	return e
}

// isCrash reports whether Go itself wrote the line, because the application
// stopped. Such a line is in a file that standard error goes to.
func isCrash(line string) bool {
	return strings.HasPrefix(line, "panic: ") || strings.HasPrefix(line, "fatal error: ")
}

func parseJSON(line []byte) (entry, bool) {
	if line[0] != '{' {
		return entry{}, false
	}
	var fields map[string]any
	decoder := json.NewDecoder(bytes.NewReader(line))
	decoder.UseNumber()
	if decoder.Decode(&fields) != nil {
		return entry{}, false
	}
	written, _ := fields["time"].(string)
	level, _ := fields["level"].(string)
	message, ok := fields["message"].(string)
	if !ok || level == "" {
		return entry{}, false
	}

	e := entry{Time: timeOf(written), Level: levelOf(level), Message: shorten(message)}
	for key, value := range fields {
		switch context, isMap := value.(map[string]any); {
		case key == "time" || key == "level" || key == "message":
		case key == "context" && isMap:
			for key, value := range context {
				e.Attrs = append(e.Attrs, attr{key, jsonText(hide(key, value))})
			}
		default:
			e.Attrs = append(e.Attrs, attr{key, jsonText(hide(key, value))})
		}
	}
	// The order of a JSON object's keys is lost.
	slices.SortFunc(e.Attrs, func(a, b attr) int { return strings.Compare(a.Key, b.Key) })

	return e, true
}

// hide replaces the value of a secret, also inside an object.
func hide(key string, value any) any {
	if isSecret(key) {
		return hidden
	}
	switch value := value.(type) {
	case map[string]any:
		for key, inner := range value {
			value[key] = hide(key, inner)
		}
	case []any:
		for i, inner := range value {
			value[i] = hide("", inner)
		}
	}

	return value
}

// isSecret compares the last part of a key, since slog writes the attributes
// of a group as group.key.
func isSecret(key string) bool {
	return slices.Contains(secrets, strings.ToLower(key[strings.LastIndexByte(key, '.')+1:]))
}

func jsonText(value any) string {
	if text, ok := value.(string); ok {
		return shorten(text)
	}
	text, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Sprint(value)
	}

	return shorten(string(text))
}

// parseText reads a line such as
// time=2026-12-16T10:00:00Z level=INFO msg="User created." id=7.
func parseText(line string) (entry, bool) {
	if !strings.HasPrefix(line, "time=") {
		return entry{}, false
	}
	var e entry
	var level, message bool
	for line != "" {
		key, rest, ok := nextToken(line, "=")
		if !ok || !strings.HasPrefix(rest, "=") {
			return entry{}, false
		}
		value, rest, ok := nextToken(rest[1:], " ")
		if !ok || rest != "" && rest[0] != ' ' {
			return entry{}, false
		}
		line = strings.TrimPrefix(rest, " ")

		switch {
		case key == "time" && e.Time == "":
			e.Time = timeOf(value)
		case key == "level" && !level:
			e.Level, level = levelOf(value), true
		case key == "msg" && !message:
			e.Message, message = shorten(value), true
		default:
			if isSecret(key) {
				value = hidden
			}
			e.Attrs = append(e.Attrs, attr{key, shorten(value)})
		}
	}

	return e, level && message
}

// nextToken returns the text before the end character, or the quoted text at
// the start, and what follows it.
func nextToken(text, end string) (token, rest string, ok bool) {
	if !strings.HasPrefix(text, `"`) {
		i := strings.Index(text, end)
		if i < 0 {
			return text, "", true
		}

		return text[:i], text[i:], true
	}
	quoted, err := strconv.QuotedPrefix(text)
	if err != nil {
		return "", "", false
	}
	token, err = strconv.Unquote(quoted)

	return token, text[len(quoted):], err == nil
}

// timeOf keeps the offset that the time was written with.
func timeOf(text string) string {
	t, err := time.Parse(time.RFC3339Nano, text)
	if err != nil {
		return text
	}

	return t.Format("2006-01-02 15:04:05 Z07:00")
}

// levelOf returns one of levels. The text format writes ERROR, and a level
// between two of slog's as WARN+2. Other loggers have more names.
func levelOf(text string) string {
	name, _, _ := strings.Cut(strings.ToLower(text), "+")
	name, _, _ = strings.Cut(name, "-")
	switch name {
	case "warn":
		return "warning"
	case "critical", "alert", "emergency", "fatal", "panic":
		return "error"
	case "notice":
		return "info"
	}

	return name
}

func shorten(text string) string {
	if utf8.RuneCountInString(text) <= shownLimit {
		return text
	}

	return string([]rune(text)[:shownLimit]) + "… (download the file for the rest)"
}
