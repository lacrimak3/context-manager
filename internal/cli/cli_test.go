package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestUsageErrorsHaveNoSideEffects(t *testing.T) {
	for _, args := range [][]string{{}, {"--host", "0.0.0.0"}, {"read", "note", "--home", "x"}, {"exit"}, {"quit"}, {"setup", "--scope", "alpha"}, {"create"}, {"create", "a", "b"}, {"create", "alpha", "--scope", "shared"}, {"guide", "--scope", "alpha"}, {"web", "--json"}, {"--scope", "alpha", "read", "note"}, {"--json", "guide"}, {"meta", "note"}, {"search", "x", "--limit", "0"}, {"search", "x", "--scope", "../bad"}, {"list"}, {"ls", "--filter", "status=todo"}, {"ls", "extra"}, {"search"}, {"search", " "}, {"search", "a", "b"}, {"search", "--filter", "status"}, {"search", "x", "--filter", "=todo"}, {"search", "--filter", "/owner/~2=agent"}, {"search", "x", "--filter", "tags=[broken"}, {"search", "--filter", "status=todo && kind=task"}, {"search", "--filter", "status=todo &"}, {"search", "--filter", " "}, {"search", "--filter", "status=todo || status=doing"}, {"search", "--filter", "status=todo |"}, {"search", "--filter", "status=todo | status=doing & tags=[]"}, {"search", "--filter", "status=todo & tags=[] | status=doing"}} {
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
