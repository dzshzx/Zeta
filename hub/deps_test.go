package hub

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestHubArchitectureBoundary verifies:
// 1. Zero *claude* packages exist anywhere under hub/.
// 2. Non-test hub/ production packages never directly import forbidden helper implementation packages.
func TestHubArchitectureBoundary(t *testing.T) {
	forbidden := []string{
		"github.com/dzshzx/Zeta/helper/bridgeproto",
		"github.com/dzshzx/Zeta/helper/bridgekit",
		"github.com/dzshzx/Zeta/helper/agybridge",
		"github.com/dzshzx/Zeta/helper/codexbridge",
		"github.com/dzshzx/Zeta/helper/conv",
		"github.com/dzshzx/Zeta/helper/host",
		"github.com/dzshzx/Zeta/helper/agystore",
		"github.com/dzshzx/Zeta/helper/codexstore",
		"github.com/dzshzx/Zeta/helper/sessionstore",
		"github.com/dzshzx/Zeta/helper/accounts",
		"github.com/dzshzx/Zeta/helper/internal/migratev2",
	}

	fset := token.NewFileSet()
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if strings.Contains(strings.ToLower(d.Name()), "claude") {
				t.Errorf("forbidden *claude* directory/package under hub/: %s", path)
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		// hub/hubtest is test-only helper infrastructure.
		rel := filepath.ToSlash(path)
		if strings.HasPrefix(rel, "hubtest/") {
			return nil
		}
		f, perr := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if perr != nil {
			t.Errorf("parse %s: %v", path, perr)
			return nil
		}
		for _, imp := range f.Imports {
			pkg, _ := strconv.Unquote(imp.Path.Value)
			for _, bad := range forbidden {
				if pkg == bad || strings.HasPrefix(pkg, bad+"/") {
					t.Errorf("hub production file %s directly imports forbidden package %s", rel, pkg)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
