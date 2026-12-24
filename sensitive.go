package admin

import (
	"bytes"
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"go.laravel.com/str"
)

// filteredOut is what the operation log and the change history keep in place
// of a secret. It is the PHP edition's text.
const filteredOut = "*****-filtered-out-*****"

// secretName matches the names of the usual secrets, in snake case.
var secretName = regexp.MustCompile(`passw|passphrase|(^|_)pwd(_|$)|secret|recovery_code|token(_|$)|api_?key|(^|_)(private|access|encryption)_key(_|$)`)

// secretInput reports whether an input or a column holds a secret: one whose
// name says so, a password input, a field that is left out of JSON, or one of
// ADMIN_SENSITIVE_FIELDS.
func (a *Admin) secretInput(name string) bool {
	name = strings.TrimSuffix(name, "[]")

	return a.secrets[strings.ToLower(name)] || secretName.MatchString(strings.ToLower(name)) || secretName.MatchString(str.Snake(name))
}

// redact masks the secrets in a value called name, at any depth. codes is
// whether an input called code is a secret too, as on the pages of two-factor
// login.
func (a *Admin) redact(name string, value any, codes bool) any {
	if value != nil && value != "" && (a.secretInput(name) || codes && name == "code") {
		return filteredOut
	}
	switch value := value.(type) {
	case string:
		return a.redactText(value, codes)
	case []string:
		return cleanList(value, func(v string) any { return a.redact(name, v, codes) })
	case []any:
		return cleanList(value, func(v any) any { return a.redact(name, v, codes) })
	case map[string]any:
		cleaned := make(map[string]any, len(value))
		for key, v := range value {
			cleaned[key] = a.redact(key, v, codes)
		}
		a.redactPairs(value, cleaned)

		return cleaned
	}

	return value
}

// redactPairs masks a value that another entry names, as in
// {"name": "password", "value": "…"} and {"keys": ["token"], "values": ["…"]}.
func (a *Admin) redactPairs(value, cleaned map[string]any) {
	for _, key := range []string{"name", "key", "slug"} {
		named, ok := value[key].(string)
		if _, has := value["value"]; ok && has && value["value"] != nil && value["value"] != "" && a.secretInput(named) {
			cleaned["value"] = filteredOut
		}
	}
	keys, _ := value["keys"].([]any)
	values, _ := cleaned["values"].([]any)
	for i, key := range keys {
		if named, ok := key.(string); ok && i < len(values) && a.secretInput(named) {
			values[i] = filteredOut
		}
	}
}

// redactText masks the secrets in a text that is JSON.
func (a *Admin) redactText(text string, codes bool) string {
	trimmed := strings.TrimSpace(text)
	if !strings.HasPrefix(trimmed, "{") && !strings.HasPrefix(trimmed, "[") {
		return text
	}
	value, err := decodeJSON(trimmed)
	if err != nil {
		return text
	}
	before, _ := encodeJSON(value)
	after, err := encodeJSON(a.redact("", value, codes))
	if err != nil || before == after {
		return text
	}

	return after
}

// decodeJSON reads any JSON, and keeps large numbers exact.
func decodeJSON(text string) (any, error) {
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()
	var value any
	err := decoder.Decode(&value)

	return value, err
}

func encodeJSON(value any) (string, error) {
	var text bytes.Buffer
	encoder := json.NewEncoder(&text)
	encoder.SetEscapeHTML(false)
	err := encoder.Encode(value)

	return strings.TrimSpace(text.String()), err
}

func cleanList[T any](values []T, clean func(v T) any) []any {
	cleaned := make([]any, len(values))
	for i, value := range values {
		cleaned[i] = clean(value)
	}

	return cleaned
}

// sensitiveFields reads ADMIN_SENSITIVE_FIELDS.
func sensitiveFields(list string) []string {
	var names []string
	for name := range strings.SplitSeq(list, ",") {
		if name = strings.ToLower(strings.TrimSpace(name)); name != "" && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}

	return names
}
