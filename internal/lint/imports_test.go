package lint

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

type boundaryRule struct {
	dir               string
	forbiddenPkgs     []string
	forbidStdYAML     bool
	onlyCoreAndStdlib bool
}

func TestImportBoundaries(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("module root not found from %s", root)
	}
	for _, legacy := range []string{"internal/protocol", "internal/host", "internal/transport"} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(legacy))); !os.IsNotExist(err) {
			t.Fatalf("legacy package directory must not exist: %s", legacy)
		}
	}
	rules := []boundaryRule{
		{
			dir:           "internal/store",
			forbiddenPkgs: []string{"ctm/internal/okf", "ctm/internal/core", "ctm/internal/plugins", "ctm/internal/api", "ctm/internal/client", "ctm/internal/cli", "ctm/internal/web", "ctm/internal/server"},
		},
		{
			dir:           "internal/okf",
			forbiddenPkgs: []string{"ctm/internal/store", "ctm/internal/core", "ctm/internal/plugins", "ctm/internal/api", "ctm/internal/client", "ctm/internal/cli", "ctm/internal/web", "ctm/internal/server"},
		},
		{
			dir:           "internal/core",
			forbiddenPkgs: []string{"ctm/internal/plugins", "ctm/internal/api", "ctm/internal/client", "ctm/internal/cli", "ctm/internal/web", "ctm/internal/server"},
		},
		{
			dir:               "internal/api",
			forbiddenPkgs:     []string{"ctm/internal/store", "ctm/internal/okf", "ctm/internal/plugins", "ctm/internal/client", "ctm/internal/cli", "ctm/internal/web", "ctm/internal/server"},
			onlyCoreAndStdlib: true,
		},
		{
			dir:           "internal/client",
			forbiddenPkgs: []string{"ctm/internal/store", "ctm/internal/okf", "ctm/internal/core", "ctm/internal/plugins", "ctm/internal/cli", "ctm/internal/web", "ctm/internal/server"},
		},
		{
			dir:           "internal/cli",
			forbiddenPkgs: []string{"ctm/internal/store", "ctm/internal/okf", "ctm/internal/core", "ctm/internal/plugins", "ctm/internal/server"},
		},
		{
			dir:           "internal/web",
			forbiddenPkgs: []string{"ctm/internal/store", "ctm/internal/okf", "ctm/internal/core", "ctm/internal/plugins", "ctm/internal/api", "ctm/internal/client", "ctm/internal/cli", "ctm/internal/server"},
			forbidStdYAML: true,
		},
		{
			dir:           "internal/server",
			forbiddenPkgs: []string{"ctm/internal/store", "ctm/internal/okf", "ctm/internal/plugins", "ctm/internal/client", "ctm/internal/cli"},
		},
		{
			dir:           "internal/updater",
			forbiddenPkgs: []string{"ctm/internal/store", "ctm/internal/okf", "ctm/internal/core", "ctm/internal/plugins", "ctm/internal/api", "ctm/internal/client", "ctm/internal/cli", "ctm/internal/web", "ctm/internal/server"},
		},
	}
	violations := []string{}
	for _, rule := range rules {
		base := filepath.Join(root, filepath.FromSlash(rule.dir))
		if _, err := os.Stat(base); err != nil {
			t.Fatalf("package directory missing: %s", rule.dir)
		}
		checked := 0
		err = filepath.WalkDir(base, func(path string, entry os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			name := entry.Name()
			if entry.IsDir() {
				if path != base && strings.HasPrefix(name, ".") {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				return nil
			}
			checked++
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(root, path)
			for _, bad := range findForbiddenImports(path, string(raw), rule) {
				violations = append(violations, filepath.ToSlash(rel)+": "+bad)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if checked == 0 {
			t.Fatalf("no production .go files found in %s", rule.dir)
		}
	}
	if len(violations) > 0 {
		t.Fatalf("import boundary violations:\n  %s", strings.Join(violations, "\n  "))
	}
}

func TestForbiddenImportsFinder(t *testing.T) {
	rule := boundaryRule{
		forbiddenPkgs: []string{"ctm/internal/plugins", "ctm/internal/cli"},
		forbidStdYAML: true,
	}
	cases := []struct {
		name string
		src  string
		want int
	}{
		{
			name: "allowed imports",
			src:  "package web\nimport (\n\t\"ctm/internal/core\"\n\t\"net/http\"\n\t\"embed\"\n)\n",
			want: 0,
		},
		{
			name: "forbidden stdlib yaml and plugins",
			src:  "package web\nimport (\n\t\"os\"\n\t\"os/exec\"\n\t\"io/fs\"\n\t\"path/filepath\"\n\t\"go.yaml.in/yaml/v3\"\n\t\"gopkg.in/yaml.v3\"\n\t\"ctm/internal/plugins/spec\"\n\t\"ctm/internal/cli\"\n)\n",
			want: 8,
		},
	}
	for _, tc := range cases {
		got := findForbiddenImports("sample.go", tc.src, rule)
		if len(got) != tc.want {
			t.Errorf("%s: got %d violations (%v), want %d", tc.name, len(got), got, tc.want)
		}
	}
}

func findForbiddenImports(filename, src string, rule boundaryRule) []string {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filename, src, parser.ImportsOnly)
	if err != nil {
		return []string{"parse error: " + err.Error()}
	}
	found := []string{}
	for _, spec := range file.Imports {
		importPath, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		if rule.forbidStdYAML && isForbiddenAdapterImport(importPath) {
			found = append(found, importPath)
			continue
		}
		if rule.onlyCoreAndStdlib && !isCoreOrStdlibImport(importPath) {
			found = append(found, importPath)
			continue
		}
		for _, prefix := range rule.forbiddenPkgs {
			if importPath == prefix || strings.HasPrefix(importPath, prefix+"/") {
				found = append(found, importPath)
				break
			}
		}
	}
	return found
}

func isCoreOrStdlibImport(importPath string) bool {
	if importPath == "ctm/internal/core" {
		return true
	}
	if strings.HasPrefix(importPath, "ctm/") {
		return false
	}
	first, _, _ := strings.Cut(importPath, "/")
	return !strings.Contains(first, ".")
}

func isForbiddenAdapterImport(importPath string) bool {
	switch importPath {
	case "os", "os/exec", "io/fs", "path/filepath":
		return true
	}
	lower := strings.ToLower(importPath)
	for _, part := range strings.Split(lower, "/") {
		if part == "yaml" || strings.HasPrefix(part, "yaml.") || strings.HasSuffix(part, "-yaml") {
			return true
		}
	}
	return false
}
