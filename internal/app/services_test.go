package app

import (
	"reflect"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/clock"
	"github.com/riyanhossain/clientoutreach/internal/web"
)

// oldScreensOnly are the web.Deps fields only the template screens needed.
var oldScreensOnly = map[string]bool{"Container": true, "FleetToken": true, "BotSlot": true,
	"FleetPublicURL": true, "OwnerKey": true, "SecretsFile": true}

func TestServicesMatchesWhatTheScreensUse(t *testing.T) {
	// A bot in a fleet with publishing set up has every optional service.
	setFleetEnv(t, "http://fleet.example.com", testFleetToken, "1")
	cfg := testConfig(t)
	cfg.PostizAPI, cfg.Version = "http://postiz.example.com", "v-test"
	a, err := Build(t.Context(), cfg, testOptions(clock.NewFake(t0)))
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	t.Cleanup(func() { a.Close() })

	var want []string
	deps := reflect.TypeFor[web.Deps]()
	for i := range deps.NumField() {
		if name := deps.Field(i).Name; !oldScreensOnly[name] {
			want = append(want, name)
		}
	}
	svc := reflect.ValueOf(a.Services())
	var got []string
	for i := range svc.NumField() {
		name := svc.Type().Field(i).Name
		got = append(got, name)
		if svc.Field(i).IsZero() {
			t.Errorf("Services.%s is not set after Build", name)
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Services fields = %v, want web.Deps' minus the old screens' = %v", got, want)
	}
}
