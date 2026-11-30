package overture_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/sources/overture"
)

func TestCategoriesAreEmbedded(t *testing.T) {
	cats := overture.Categories()
	if len(cats) < 250 || len(cats) > 350 {
		t.Fatalf("len(Categories()) = %d, want about 280-300 Overture basic categories", len(cats))
	}

	seen := make(map[string]bool, len(cats))
	for _, c := range cats {
		if c == "" || strings.HasPrefix(c, "#") || strings.TrimSpace(c) != c {
			t.Errorf("invalid category label %q", c)
		}
		if seen[c] {
			t.Errorf("duplicate category label %q", c)
		}
		seen[c] = true
		if !overture.IsCategory(c) {
			t.Errorf("IsCategory(%q) = false, want true", c)
		}
	}

	for _, want := range []string{"restaurant", "museum", "design_service", "home_service", "professional_service"} {
		if !overture.IsCategory(want) {
			t.Errorf("IsCategory(%q) = false, want true", want)
		}
	}
	for _, bad := range []string{"", "not_a_category", "Restaurant", "# comment"} {
		if overture.IsCategory(bad) {
			t.Errorf("IsCategory(%q) = true, want false", bad)
		}
	}

	// Mutating the returned slice must not affect future callers.
	first := cats[0]
	cats[0] = "mutated_category"
	again := overture.Categories()
	if !slices.Contains(again, first) || again[0] != first {
		t.Errorf("Categories() returned shared backing slice; got %q, want %q", again[0], first)
	}
	if overture.IsCategory("mutated_category") {
		t.Errorf("mutating Categories() affected IsCategory")
	}
}
