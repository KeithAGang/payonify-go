package payonify

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestOnlyWireImportsEncodingJSON keeps the json/v2 move to one file.
func TestOnlyWireImportsEncodingJSON(t *testing.T) {
	const wireFile = "internal/wire/wire.go"
	files, sawWire := 0, false
	fset := token.NewFileSet()
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "contract", "webhooks", "testdata", "vendor":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		files++
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range f.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			if p != "encoding/json" && !strings.HasPrefix(p, "encoding/json/") {
				continue
			}
			if filepath.ToSlash(path) == wireFile && p == "encoding/json" {
				sawWire = true
				continue
			}
			t.Errorf("%s imports %s; only %s may import encoding/json", path, p, wireFile)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files < 10 {
		t.Errorf("walked only %d non-test files, want at least 10", files)
	}
	if !sawWire {
		t.Errorf("%s does not import encoding/json", wireFile)
	}
}
