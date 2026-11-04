package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/spf13/pflag"
)

func TestPublicHelpAndCommandOptions(t *testing.T) {
	expected := map[string]string{"ctm": "help version", "ctm web": "help home host port", "ctm setup": "help json", "ctm create": "help json", "ctm guide": "help json", "ctm info": "help json", "ctm refresh": "help json", "ctm read": "from help json scope", "ctm links": "from help json scope", "ctm backlinks": "from help json scope", "ctm resolve": "from help json scope", "ctm search": "all-terms content help json limit scope", "ctm list": "help json scope", "ctm check": "help json scope"}
	expected["ctm history"] = "help json limit offset"
	expected["ctm history show"] = "help json"
	expected["ctm history restore"] = "help json"
	expected["ctm history diff"] = "help json"
	expected["ctm task"] = "help"
	for _, name := range []string{"add", "list", "show", "next"} {
		expected["ctm task "+name] = "help json scope"
	}
	pages := HelpPages()
	if len(pages) != len(expected) {
		t.Fatalf("help pages: %d", len(pages))
	}
	for _, page := range pages {
		var out, stderr bytes.Buffer
		r := NewCommand(&out, &stderr)
		args := append(strings.Fields(page.Command)[1:], "-h")
		r.SetArgs(args)
		if e := r.Execute(); e != nil {
			t.Fatal(e)
		}
		if out.String() != page.Content {
			t.Fatalf("web help differs from CLI: %s", page.Command)
		}
		cmd, _, e := r.Find(strings.Fields(page.Command)[1:])
		if e != nil {
			t.Fatal(e)
		}
		flags := []string{}
		cmd.Flags().VisitAll(func(f *pflag.Flag) { flags = append(flags, f.Name) })
		if strings.Join(flags, " ") != expected[page.Command] {
			t.Fatalf("%s: %v", page.Command, flags)
		}
		if page.Command != "ctm web" {
			for _, flag := range []string{"--home", "--host", "--port"} {
				if strings.Contains(page.Content, flag) {
					t.Fatalf("%s: %s", page.Command, flag)
				}
			}
		}
	}
}
func TestUsageErrorsHaveNoSideEffects(t *testing.T) {
	for _, args := range [][]string{{}, {"--host", "0.0.0.0"}, {"read", "note", "--home", "x"}, {"exit"}, {"quit"}, {"setup", "--scope", "alpha"}, {"create"}, {"create", "a", "b"}, {"create", "alpha", "--scope", "shared"}, {"guide", "--scope", "alpha"}, {"web", "--json"}, {"--scope", "alpha", "read", "note"}, {"--json", "guide"}, {"meta", "note"}, {"search", "x", "--limit", "0"}, {"search", "x", "--scope", "../bad"}} {
		var out, stderr bytes.Buffer
		code := Run(context.Background(), args, &out, &stderr)
		if code != 2 || !strings.Contains(stderr.String(), "Usage:") {
			t.Fatalf("%v: code=%d stderr=%s", args, code, stderr.String())
		}
	}
	t.Setenv("CTM_SCOPE", "../invalid")
	for _, args := range [][]string{{"guide", "--json"}, {"--help"}, {"help"}} {
		var out, stderr bytes.Buffer
		if code := Run(context.Background(), args, &out, &stderr); code != 0 {
			t.Fatalf("%v: %s", args, stderr.String())
		}
	}
}
