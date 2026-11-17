package lint

import (
	"fmt"
	"go/scanner"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestNoComments(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("module root not found from %s", root)
	}
	found := []string{}
	err = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := entry.Name()
		if entry.IsDir() {
			if path != root && (strings.HasPrefix(name, ".") || name == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		check := map[string]func(string) []int{".go": goComments, ".js": jsComments, ".cjs": jsComments, ".mjs": jsComments, ".css": cssComments, ".html": htmlComments}[filepath.Ext(name)]
		if check == nil {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		for _, line := range check(string(raw)) {
			found = append(found, filepath.ToSlash(rel)+":"+strconv.Itoa(line))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(found) > 0 {
		t.Fatalf("code must not contain comments; only //go: directives are allowed:\n  %s", strings.Join(found, "\n  "))
	}
}

func TestCommentFinders(t *testing.T) {
	cases := []struct {
		name  string
		find  func(string) []int
		src   string
		lines []int
	}{
		{"go directive", goComments, "package a\n\n//go:embed web\nvar x string\n", nil},
		{"go comment", goComments, "package a\n\n// doc\nfunc f() {}\nvar s = \"// not\" /* yes */\n", []int{3, 5}},
		{"js strings and urls", jsComments, "const a = \"http://x//y\", b = 'a//b', c = `//${d}`;\n", nil},
		{"js regex", jsComments, "s.replace(/\\/\\//g, \"\"); x = y / 2 / 3; z = /[/]+/.test(q);\n", nil},
		{"js line comment", jsComments, "a();\n  // note\nb(); /* x */\n", []int{2, 3}},
		{"css", cssComments, ".a { content: \"/* no */\"; }\n/* yes */\n", []int{2}},
		{"html", htmlComments, "<p>a</p>\n<!-- yes -->\n", []int{2}},
	}
	for _, c := range cases {
		got := c.find(c.src)
		if fmt.Sprint(append([]int{}, got...)) != fmt.Sprint(append([]int{}, c.lines...)) {
			t.Errorf("%s: got lines %v, want %v", c.name, got, c.lines)
		}
	}
}

func goComments(src string) []int {
	fset := token.NewFileSet()
	file := fset.AddFile("", fset.Base(), len(src))
	var s scanner.Scanner
	s.Init(file, []byte(src), nil, scanner.ScanComments)
	lines := []int{}
	for {
		pos, tok, lit := s.Scan()
		if tok == token.EOF {
			return lines
		}
		if tok == token.COMMENT && !strings.HasPrefix(lit, "//go:") {
			lines = append(lines, fset.Position(pos).Line)
		}
	}
}

func jsComments(src string) []int {
	lines := []int{}
	line, prev := 1, byte('(')
	skipQuoted := func(i int, quote byte) int {
		for i++; i < len(src) && src[i] != quote; i++ {
			if src[i] == '\\' {
				i++
			} else if src[i] == '\n' {
				line++
			}
		}
		return i
	}
	for i := 0; i < len(src); i++ {
		c := src[i]
		next := byte(0)
		if i+1 < len(src) {
			next = src[i+1]
		}
		switch {
		case c == '\n':
			line++
		case c == '"' || c == '\'' || c == '`':
			i, prev = skipQuoted(i, c), c
		case c == '/' && next == '/':
			lines = append(lines, line)
			for i < len(src) && src[i] != '\n' {
				i++
			}
			i--
		case c == '/' && next == '*':
			lines = append(lines, line)
			for i += 2; i+1 < len(src) && !(src[i] == '*' && src[i+1] == '/'); i++ {
				if src[i] == '\n' {
					line++
				}
			}
			i++
		case c == '/' && strings.IndexByte("(,=:[!&|?{};+-*%<>~^", prev) >= 0:
			class := false
			for i++; i < len(src) && (src[i] != '/' || class) && src[i] != '\n'; i++ {
				switch src[i] {
				case '\\':
					i++
				case '[':
					class = true
				case ']':
					class = false
				}
			}
			prev = '/'
		case c != ' ' && c != '\t' && c != '\r':
			prev = c
		}
	}
	return lines
}

func cssComments(src string) []int {
	lines := []int{}
	line := 1
	for i := 0; i < len(src); i++ {
		switch c := src[i]; {
		case c == '\n':
			line++
		case c == '"' || c == '\'':
			for i++; i < len(src) && src[i] != c; i++ {
				if src[i] == '\\' {
					i++
				}
			}
		case c == '/' && i+1 < len(src) && src[i+1] == '*':
			lines = append(lines, line)
			for i += 2; i+1 < len(src) && !(src[i] == '*' && src[i+1] == '/'); i++ {
				if src[i] == '\n' {
					line++
				}
			}
			i++
		}
	}
	return lines
}

func htmlComments(src string) []int {
	lines := []int{}
	for i, text := range strings.Split(src, "\n") {
		if strings.Contains(text, "<!--") {
			lines = append(lines, i+1)
		}
	}
	return lines
}
