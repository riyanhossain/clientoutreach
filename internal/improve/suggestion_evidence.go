package improve

import (
	"fmt"
	"strings"

	"github.com/riyanhossain/clientoutreach/internal/campaign"
	"github.com/riyanhossain/clientoutreach/internal/results"
)

// withEvidence checks that sg has the evidence its kind needs and is above
// the minimum (architecture-fleet §17.6), and returns it ready to store: its
// Before taken from the campaign, and the target fields its kind doesn't use
// cleared, so a stray id can't make a repeat look like a new target.
func withEvidence(sg Suggestion, steps []campaign.Step, variants []campaign.Variant) (Suggestion, error) {
	var active []campaign.Variant
	for _, v := range variants {
		if v.Active {
			active = append(active, v)
		}
	}
	sg.Before = Before{Variants: active, Steps: steps}
	if sg.Evidence.From.IsZero() || !sg.Evidence.To.After(sg.Evidence.From) {
		return sg, fmt.Errorf("%w: no window", ErrNoEvidence)
	}

	var why string
	switch sg.Kind {
	case KindRetireVariant:
		sg.StepNo, sg.NewName, sg.NewBrief = 0, "", ""
		sg.Evidence.Verdict = results.Compare(sg.Evidence.Arms)
		why = retireWhyNot(sg, active)
	case KindTryVariant:
		sg.VariantID, sg.StepNo = 0, 0
		why = tryWhyNot(sg, active, variants)
	case KindRewriteStep:
		sg.VariantID, sg.NewName = 0, ""
		why = rewriteWhyNot(sg, steps)
	default:
		return sg, fmt.Errorf("saving suggestion: unknown kind %q", sg.Kind)
	}
	if why != "" {
		return sg, fmt.Errorf("%w: %s", ErrNoEvidence, why)
	}
	return sg, nil
}

// retireWhyNot: the verdict must be clear with VariantID the worse arm, and
// the campaign must keep another active angle (R7-3).
func retireWhyNot(sg Suggestion, active []campaign.Variant) string {
	v := sg.Evidence.Verdict
	if v.State != "clear" {
		return "the verdict is " + v.State
	}
	if sg.Evidence.Arms[v.Worse].VariantID != sg.VariantID {
		return "the angle to retire is not the worse one"
	}
	isActive := false
	for _, a := range active {
		isActive = isActive || a.ID == sg.VariantID
	}
	if !isActive || len(active) < 2 {
		return "it would not leave another active angle"
	}
	return ""
}

// tryWhyNot: exactly one active angle with at least MinCounted counted, and a
// new angle whose name the campaign has never used.
func tryWhyNot(sg Suggestion, active, variants []campaign.Variant) string {
	if len(active) != 1 {
		return fmt.Sprintf("the campaign has %d active angles, not one", len(active))
	}
	counted := 0
	for _, a := range sg.Evidence.Arms {
		if a.VariantID == active[0].ID {
			counted = a.Counted
		}
	}
	if counted < results.MinCounted {
		return fmt.Sprintf("the angle has %d of the %d counted needed", counted, results.MinCounted)
	}
	name := strings.TrimSpace(sg.NewName)
	if name == "" || strings.TrimSpace(sg.NewBrief) == "" {
		return "no new name and brief"
	}
	for _, v := range variants {
		if strings.EqualFold(strings.TrimSpace(v.Name), name) {
			return "the campaign already has an angle with that name"
		}
	}
	return ""
}

// rewriteWhyNot: the step exists and was edited in at least a third of at
// least MinDecided owner-decided sequences, and there is a new brief.
func rewriteWhyNot(sg Suggestion, steps []campaign.Step) string {
	exists := false
	for _, st := range steps {
		exists = exists || st.StepNo == sg.StepNo
	}
	if !exists {
		return fmt.Sprintf("the campaign has no step %d", sg.StepNo)
	}
	var edits results.StepEdit
	for _, e := range sg.Evidence.Steps {
		if e.StepNo == sg.StepNo {
			edits = e
		}
	}
	if edits.Decided < MinDecided || 3*edits.Edited < edits.Decided {
		return fmt.Sprintf("step %d was edited in %d of %d decided", sg.StepNo, edits.Edited, edits.Decided)
	}
	if strings.TrimSpace(sg.NewBrief) == "" {
		return "no new brief"
	}
	return ""
}
