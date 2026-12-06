package lint

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var (
	reDirectFetch = regexp.MustCompile(`\bfetch\s*\(`)
	reRootAttr    = regexp.MustCompile(`\b(?:href|src)\s*=\s*["']/`)
	reRootAPI     = regexp.MustCompile(`["'\x60]/api/`)
	reBaseMeta    = regexp.MustCompile(`ctm-base`)
)

func TestWebBasePathDiscipline(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	srcDir := filepath.Join(root, "web", "src")
	if _, err := os.Stat(srcDir); err != nil {
		t.Fatalf("web/src not found from %s", root)
	}
	violations := []string{}
	checked := 0
	err = filepath.WalkDir(srcDir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		switch filepath.Ext(entry.Name()) {
		case ".ts", ".tsx", ".js", ".jsx":
		default:
			return nil
		}
		checked++
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		relSlash := filepath.ToSlash(rel)
		for _, v := range forbiddenWebPaths(relSlash, string(raw)) {
			violations = append(violations, relSlash+":"+v)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked == 0 {
		t.Fatal("no frontend source files found in web/src")
	}
	if len(violations) > 0 {
		t.Fatalf("web/src must use api.ts, nav.ts, or appPath() instead of hardcoded root URLs or direct fetch:\n  %s", strings.Join(violations, "\n  "))
	}
}

func TestForbiddenWebPathsFinder(t *testing.T) {
	cases := []struct {
		name string
		rel  string
		src  string
		want int
	}{
		{
			name: "allowed patterns",
			rel:  "web/src/components/DocView.tsx",
			src:  "if (clean.startsWith(\"/\")) return \"\";\nconst u = appPath(\"api/doc\");\n",
			want: 0,
		},
		{
			name: "fetch allowed in api.ts",
			rel:  "web/src/api.ts",
			src:  "const res = await fetch(appPath(\"api/\" + path));\n",
			want: 0,
		},
		{
			name: "meta allowed in base.ts",
			rel:  "web/src/base.ts",
			src:  "document.querySelector('meta[name=\"ctm-base\"]');\n",
			want: 0,
		},
		{
			name: "forbidden direct fetch, root attr, root api, and meta outside base.ts",
			rel:  "web/src/components/Sidebar.tsx",
			src:  "fetch(\"/api/overview\");\n<a href=\"/\">home</a>\n<img src='/a.png' />\ndocument.querySelector('meta[name=\"ctm-base\"]');\n",
			want: 5,
		},
	}
	for _, tc := range cases {
		got := forbiddenWebPaths(tc.rel, tc.src)
		if len(got) != tc.want {
			t.Errorf("%s: got %d violations (%v), want %d", tc.name, len(got), got, tc.want)
		}
	}
}

func forbiddenWebPaths(rel, src string) []string {
	found := []string{}
	for idx, line := range strings.Split(src, "\n") {
		lineNo := strconv.Itoa(idx + 1)
		if rel != "web/src/api.ts" && reDirectFetch.MatchString(line) {
			found = append(found, lineNo+": direct fetch() outside web/src/api.ts")
		}
		if reRootAttr.MatchString(line) {
			found = append(found, lineNo+": hardcoded root href/src attribute")
		}
		if reRootAPI.MatchString(line) {
			found = append(found, lineNo+": hardcoded /api/ literal")
		}
		if rel != "web/src/base.ts" && reBaseMeta.MatchString(line) {
			found = append(found, lineNo+": direct ctm-base meta access outside web/src/base.ts")
		}
	}
	return found
}
