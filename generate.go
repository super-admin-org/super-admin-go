package admin

import (
	"regexp"
	"strings"

	"go.laravel.com/str"

	"github.com/super-admin-org/super-admin-go/internal/gosource"
)

// panelDir is where the generators write resources, pages, and actions,
// relative to the application's base path.
const panelDir = gosource.PanelDir

// panelFile is a new panel/panel.go, with %s for its first entry.
const panelFile = gosource.PanelFile

var typeNamePattern = regexp.MustCompile(`^[A-Z][A-Za-z0-9]*$`)

// generator writes Go files below an application's base path.
type generator = gosource.Dir

// sentence turns a type name such as PublishPost into "Publish post".
func sentence(name string) string {
	words := strings.Fields(str.Headline(name))
	for i := 1; i < len(words); i++ {
		if strings.ToUpper(words[i]) != words[i] {
			words[i] = strings.ToLower(words[i])
		}
	}

	return strings.Join(words, " ")
}
