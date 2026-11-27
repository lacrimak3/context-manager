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

func TestAdapterImportBoundaries(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("module root not found from %s", root)
	}
	adapters := []string{"internal/web", "internal/mcp"}
	violations := []string{}
	for _, dir := range adapters {
		base := filepath.Join(root, filepath.FromSlash(dir))
		if _, err := os.Stat(base); err != nil {
			t.Fatalf("adapter package directory missing: %s", dir)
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
			for _, bad := range forbiddenAdapterImports(path, string(raw)) {
				violations = append(violations, filepath.ToSlash(rel)+": "+bad)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if checked == 0 {
			t.Fatalf("no production .go files found in %s", dir)
		}
	}
	if len(violations) > 0 {
		t.Fatalf("adapter packages must not directly import os, os/exec, io/fs, path/filepath, or yaml:\n  %s", strings.Join(violations, "\n  "))
	}
}

func TestForbiddenAdapterImportsFinder(t *testing.T) {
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
			name: "forbidden stdlib and yaml imports",
			src:  "package mcp\nimport (\n\t\"os\"\n\t\"os/exec\"\n\t\"io/fs\"\n\t\"path/filepath\"\n\t\"go.yaml.in/yaml/v3\"\n\t\"gopkg.in/yaml.v3\"\n)\n",
			want: 6,
		},
	}
	for _, tc := range cases {
		got := forbiddenAdapterImports("sample.go", tc.src)
		if len(got) != tc.want {
			t.Errorf("%s: got %d violations (%v), want %d", tc.name, len(got), got, tc.want)
		}
	}
}

func forbiddenAdapterImports(filename, src string) []string {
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
		if isForbiddenAdapterImport(importPath) {
			found = append(found, importPath)
		}
	}
	return found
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
