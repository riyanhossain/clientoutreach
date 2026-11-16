package fleet_test

import (
	"slices"
	"testing"
	"time"

	"github.com/riyanhossain/clientoutreach/internal/fleet"
)

func TestSamplesAreReadBackPerContainerSinceATime(t *testing.T) {
	s, _ := newStore(t)
	sample := func(at time.Duration, container string, cpu int) fleet.Sample {
		return fleet.Sample{At: start.Add(at), Container: container, CPUMilli: cpu, MemBytes: 64 << 20, RxBytes: 10, TxBytes: 20}
	}
	err := s.AddSamples(t.Context(), []fleet.Sample{
		sample(0, "bot-1", 100),
		sample(time.Minute, "bot-2", 200),
		sample(2*time.Minute, "bot-1", 300),
		sample(3*time.Minute, "bot-1", 400),
	})
	if err != nil {
		t.Fatalf("AddSamples: %v", err)
	}

	got, err := s.Samples(t.Context(), "bot-1", start.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("Samples: %v", err)
	}
	if want := []fleet.Sample{sample(2*time.Minute, "bot-1", 300), sample(3*time.Minute, "bot-1", 400)}; !slices.Equal(got, want) {
		t.Errorf("Samples(bot-1, since +2m) =\n %+v\nwant\n %+v", got, want)
	}
}

func TestPruneSamplesDeletesOnlyOlderOnes(t *testing.T) {
	s, _ := newStore(t)
	if err := s.AddSamples(t.Context(), []fleet.Sample{
		{At: start.Add(-8 * day), Container: "bot-1"},
		{At: start.Add(-7 * day), Container: "fleet"},
		{At: start, Container: "bot-1"},
	}); err != nil {
		t.Fatalf("AddSamples: %v", err)
	}

	n, err := s.PruneSamples(t.Context(), start.Add(-7*day))

	if err != nil || n != 1 {
		t.Errorf("PruneSamples = %d, %v, want 1 deleted", n, err)
	}
	if left := count(t, s, "samples"); left != 2 {
		t.Errorf("%d samples left, want 2", left)
	}
}
