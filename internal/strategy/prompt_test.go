package strategy_test

import (
	"os"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/sources/overture"
)

// v1Golden holds version 1's system messages, which version 2 keeps word for
// word and adds the Overture categories to.
const v1Golden = "testdata/v1_system.txt"

func TestVersionTwoPromptsKeepVersionOneAndListOvertureCategories(t *testing.T) {
	b, err := os.ReadFile(v1Golden)
	if err != nil {
		t.Fatalf("reading %s: %v", v1Golden, err)
	}
	_, rest, _ := strings.Cut(string(b), "=== strategy.propose v1 system\n")
	proposeV1, fileV1, ok := strings.Cut(rest, "\n=== strategy.file v1 system\n")
	if !ok {
		t.Fatalf("%s lacks the strategy.file section", v1Golden)
	}
	fileV1 = strings.TrimSuffix(fileV1, "\n")

	e := newEnv(t, []string{reply(t, nil, emailSection()), reply(t, nil, emailSection())})
	e.propose(t)
	if _, err := e.svc.Dictate(t.Context(), "Email dentists in Austin."); err != nil {
		t.Fatalf("Dictate: %v", err)
	}
	e.run(t)

	reqs := e.model.Requests()
	if len(reqs) != 2 {
		t.Fatalf("%d model calls, want 2", len(reqs))
	}
	for i, v1 := range []string{proposeV1, fileV1} {
		r := reqs[i]
		if r.PromptVersion != 2 || !strings.HasPrefix(r.System, v1) {
			t.Errorf("%s v%d does not start with version 1's text from %s", r.PromptID, r.PromptVersion, v1Golden)
		}
		for _, want := range []string{`"overture_categories"`, "not shops or venues"} {
			if !strings.Contains(r.System, want) {
				t.Errorf("%s v2 lacks %q", r.PromptID, want)
			}
		}
		for _, c := range overture.Categories() {
			if !strings.Contains(r.System, c) {
				t.Fatalf("%s v2 does not list the Overture category %q", r.PromptID, c)
			}
		}
	}
}
