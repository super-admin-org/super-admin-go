// Package gosource reads and writes the Go source of an application: the
// generators of the panel and of its extensions use it.
package gosource

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
)

// PanelDir is where the generators write resources, pages, and actions,
// relative to the application's base path.
const PanelDir = "panel"

// PanelFile is a new panel/panel.go, with %s for its first entry.
const PanelFile = `// Package panel holds the admin panel's resources and pages. Add them in
// bootstrap/app.go:
//
//	admin.New(panel.Resources...)
package panel

import admin "github.com/super-admin-org/super-admin-go"

// Resources are the panel's resources and pages, in the order of the menu.
var Resources = []admin.Resource{
	%s
}
`

// Dir writes Go files below an application's base path.
type Dir struct {
	Base string
}

// Path returns the absolute path of rel, a slash-separated path below the
// base path.
func (g Dir) Path(rel string) string { return filepath.Join(g.Base, filepath.FromSlash(rel)) }

// Module returns the module path in the application's go.mod.
func (g Dir) Module() (string, error) {
	data, err := os.ReadFile(g.Path("go.mod"))
	if err != nil {
		return "", fmt.Errorf("the application has no go.mod at %s: run the command in the application's folder", g.Base)
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "module "); ok {
			return strings.Trim(strings.TrimSpace(rest), `"`), nil
		}
	}

	return "", errors.New("the application's go.mod names no module")
}

// Create writes a new Go file at rel, formatted. It refuses to replace one.
func (g Dir) Create(rel, source string) error {
	data, err := format.Source([]byte(source))
	if err != nil {
		return fmt.Errorf("super admin made Go code that doesn't compile in %s: %w", rel, err)
	}
	if err := os.MkdirAll(filepath.Dir(g.Path(rel)), 0o755); err != nil {
		return err
	}
	file, err := os.OpenFile(g.Path(rel), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%s exists already", rel)
	}
	if err != nil {
		return err
	}
	_, err = file.Write(data)

	return errors.Join(err, file.Close())
}

// Write writes the Go file at rel, formatted, in place of the one there.
func (g Dir) Write(rel, source string) error {
	data, err := format.Source([]byte(source))
	if err != nil {
		return fmt.Errorf("super admin made Go code that doesn't compile in %s: %w", rel, err)
	}
	if err := os.MkdirAll(filepath.Dir(g.Path(rel)), 0o755); err != nil {
		return err
	}

	return os.WriteFile(g.Path(rel), data, 0o644)
}

// List is a change to a Go file that holds a slice, such as panel.Resources.
// Created is whether the file is new.
type List struct {
	Rel      string
	Contents []byte
	Created  bool
}

// AddTo adds entry to the end of the slice that the variable name holds in the
// file at rel, or makes the file from newFile when there is none. It changes
// nothing on disk: Save writes the result.
func (g Dir) AddTo(rel, name, entry, newFile string) (List, error) {
	data, err := os.ReadFile(g.Path(rel))
	if errors.Is(err, fs.ErrNotExist) {
		data, err := format.Source(fmt.Appendf(nil, newFile, entry))

		return List{Rel: rel, Contents: data, Created: true}, err
	}
	if err != nil {
		return List{}, err
	}

	literal, offset, err := findList(rel, name, data)
	if err != nil {
		return List{}, err
	}
	for _, element := range literal.Elts {
		if string(data[offset(element.Pos()):offset(element.End())])+"," == entry {
			return List{Rel: rel, Contents: data}, nil
		}
	}

	at := offset(literal.Rbrace)
	var source bytes.Buffer
	source.Write(data[:at])
	if len(literal.Elts) > 0 && !strings.HasSuffix(strings.TrimRight(string(data[:at]), " \t\n"), ",") {
		source.WriteString(",")
	}
	if !strings.HasSuffix(string(data[:at]), "\n") {
		source.WriteString("\n")
	}
	source.WriteString(entry + "\n")
	source.Write(data[at:])
	formatted, err := format.Source(source.Bytes())
	if err != nil {
		return List{}, fmt.Errorf("adding %s to %s: %w", entry, rel, err)
	}

	return List{Rel: rel, Contents: formatted}, nil
}

// RemoveFrom removes entry, as AddTo adds it, from the slice that the variable
// name holds in the file at rel. found is false when the file doesn't have
// it. It changes nothing on disk: Save writes the result.
func (g Dir) RemoveFrom(rel, name, entry string) (l List, found bool, err error) {
	data, err := os.ReadFile(g.Path(rel))
	if errors.Is(err, fs.ErrNotExist) {
		return List{Rel: rel}, false, nil
	}
	if err != nil {
		return List{}, false, err
	}
	literal, offset, err := findList(rel, name, data)
	if err != nil {
		return List{}, false, err
	}
	for i, element := range literal.Elts {
		start, end := offset(element.Pos()), offset(element.End())
		if string(data[start:end])+"," != entry {
			continue
		}
		// The element goes with its comma and the line it is on.
		if i+1 < len(literal.Elts) {
			end = offset(literal.Elts[i+1].Pos())
		} else {
			end = offset(literal.Rbrace)
		}
		for start > 0 && (data[start-1] == ' ' || data[start-1] == '\t') {
			start--
		}
		var source bytes.Buffer
		source.Write(data[:start])
		source.Write(data[end:])
		formatted, err := format.Source(source.Bytes())
		if err != nil {
			return List{}, false, fmt.Errorf("removing %s from %s: %w", entry, rel, err)
		}

		return List{Rel: rel, Contents: formatted}, true, nil
	}

	return List{Rel: rel, Contents: data}, false, nil
}

// findList finds the composite literal that the variable name holds in the
// Go file data, and returns it with a function that turns its positions into
// offsets in data.
func findList(rel, name string, data []byte) (*ast.CompositeLit, func(token.Pos) int, error) {
	file, err := parser.ParseFile(token.NewFileSet(), rel, data, parser.ParseComments)
	if err != nil {
		return nil, nil, fmt.Errorf("%s doesn't compile: %w", rel, err)
	}
	var literal *ast.CompositeLit
	for _, decl := range file.Decls {
		decl, ok := decl.(*ast.GenDecl)
		if !ok || decl.Tok != token.VAR {
			continue
		}
		for _, spec := range decl.Specs {
			spec := spec.(*ast.ValueSpec)
			for i, ident := range spec.Names {
				if ident.Name == name && i < len(spec.Values) {
					literal, _ = spec.Values[i].(*ast.CompositeLit)
				}
			}
		}
	}
	if literal == nil {
		return nil, nil, fmt.Errorf("%s has no `var %s = []...{...}`", rel, name)
	}

	return literal, func(pos token.Pos) int { return int(pos) - int(file.FileStart) }, nil
}

// Save writes the list's file.
func (g Dir) Save(l List) error {
	if err := os.MkdirAll(filepath.Dir(g.Path(l.Rel)), 0o755); err != nil {
		return err
	}

	return os.WriteFile(g.Path(l.Rel), l.Contents, 0o644)
}

// PackageName returns the package clause of the Go files in the folder rel,
// or fallback when it has none.
func (g Dir) PackageName(rel, fallback string) string {
	files, _ := filepath.Glob(filepath.Join(g.Path(rel), "*.go"))
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.PackageClauseOnly)
		if err == nil {
			return file.Name.Name
		}
	}

	return fallback
}

// Field is a field of a struct in Go source.
type Field struct {
	Name string
	Type string
	Tag  reflect.StructTag
}

// ReadStructs reads the structs of the Go package in dir, by type name, and
// returns the package's name.
func ReadStructs(dir string) (map[string][]Field, string, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil || len(paths) == 0 {
		return nil, "", fmt.Errorf("there are no Go files in %s", dir)
	}
	structs := map[string][]Field{}
	pkg := ""
	files := token.NewFileSet()
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(files, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return nil, "", err
		}
		pkg = file.Name.Name
		ast.Inspect(file, func(node ast.Node) bool {
			spec, ok := node.(*ast.TypeSpec)
			if !ok {
				return true
			}
			body, ok := spec.Type.(*ast.StructType)
			if !ok {
				return false
			}
			var fields []Field
			for _, f := range body.Fields.List {
				tag := ""
				if f.Tag != nil {
					tag, _ = strconv.Unquote(f.Tag.Value)
				}
				for _, ident := range f.Names {
					if ident.IsExported() {
						fields = append(fields, Field{ident.Name, types.ExprString(f.Type), reflect.StructTag(tag)})
					}
				}
			}
			structs[spec.Name.Name] = fields

			return false
		})
	}

	return structs, pkg, nil
}
