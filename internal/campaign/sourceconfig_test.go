package campaign_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/riyanhossain/clientoutreach/internal/campaign"
)

// Every osm campaign saved before R4 has a config like this one.
func TestOSMConfigWithoutEvidenceIsSiteCheck(t *testing.T) {
	var cfg campaign.SourceConfig
	err := json.Unmarshal([]byte(`{"areas":[{"country":"US","name":"Austin, Texas","osm_area_id":3600113314}],
		"categories":["amenity=dentist"]}`), &cfg)
	if err != nil {
		t.Fatalf("decoding: %v", err)
	}

	if cfg.Evidence != campaign.EvidenceSiteCheck {
		t.Errorf("Evidence = %q, want %q", cfg.Evidence, campaign.EvidenceSiteCheck)
	}
	if len(cfg.Areas) != 1 || cfg.Areas[0].OSMAreaID != 3600113314 || !slices.Equal(cfg.Categories, []string{"amenity=dentist"}) {
		t.Errorf("decoded %+v, want the area and category kept", cfg)
	}
}

func TestSourceConfigKeepsTheEvidenceItNames(t *testing.T) {
	var cfg campaign.SourceConfig
	err := json.Unmarshal([]byte(`{"phrases":["dentist in Austin"],"pages":["https://example.com/members"],
		"evidence":"quotes","fit":"family practices"}`), &cfg)
	if err != nil {
		t.Fatalf("decoding: %v", err)
	}

	if cfg.Evidence != campaign.EvidenceQuotes || cfg.Fit != "family practices" ||
		!slices.Equal(cfg.Phrases, []string{"dentist in Austin"}) || !slices.Equal(cfg.Pages, []string{"https://example.com/members"}) {
		t.Errorf("decoded %+v", cfg)
	}
}
