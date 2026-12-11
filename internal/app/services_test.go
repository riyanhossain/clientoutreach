package app

import (
	"reflect"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/clock"
)

func TestBuildSetsEveryService(t *testing.T) {
	// An agent with publishing set up has every optional service.
	cfg := testConfig(t)
	cfg.PostizAPI, cfg.Version = "http://postiz.example.com", "v-test"
	o := testOptions(clock.NewFake(t0))
	o.CompanyDomain = "example.org"
	a, err := Build(t.Context(), cfg, o)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	t.Cleanup(func() { a.Close() })

	svc := reflect.ValueOf(a.Services())
	for i := range svc.NumField() {
		if svc.Field(i).IsZero() {
			t.Errorf("Services.%s is not set after Build", svc.Type().Field(i).Name)
		}
	}
}
