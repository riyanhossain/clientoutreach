package apitest

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// failures records what CrossAgent reports instead of failing the test.
type failures struct {
	testing.TB
	errs []string
}

func (f *failures) Helper() {}

func (f *failures) Errorf(format string, args ...any) {
	f.errs = append(f.errs, fmt.Sprintf(format, args...))
}

func TestCrossAgentHelperCatchesALeak(t *testing.T) {
	leaky := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"name":"marker-of-a"}`) // ignores the ID: every agent sees A's data
	})
	f := &failures{TB: t}
	CrossAgent(f, leaky, "/api/agents/{id}/leads", "ag_aaaaaaaaaaaa", "ag_bbbbbbbbbbbb", "marker-of-a")
	if len(f.errs) != 1 || !strings.Contains(f.errs[0], "ag_bbbbbbbbbbbb") {
		t.Errorf("CrossAgent reported %q, want one failure naming B's path", f.errs)
	}
}

func TestCrossAgentHelperPassesAHandlerThatKeepsAgentsApart(t *testing.T) {
	scoped := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"name":"marker-of-%s"}`, strings.Split(r.URL.Path, "/")[3])
	})
	f := &failures{TB: t}
	CrossAgent(f, scoped, "/api/agents/{id}/leads", "a", "b", "marker-of-a")
	if len(f.errs) != 0 {
		t.Errorf("CrossAgent reported %q on a handler that keeps agents apart", f.errs)
	}
}
