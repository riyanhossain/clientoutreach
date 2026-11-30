package campaign

import (
	"encoding/json"
	"fmt"

	"github.com/riyanhossain/clientoutreach/internal/sources/osm"
)

// The kinds of evidence a campaign gathers about its leads.
const (
	EvidenceSiteCheck = "site_check" // the public site check
	EvidenceQuotes    = "quotes"     // quotes from the lead's own site
)

// SourceConfig is an osm or web campaign's source_config_json: where its
// leads come from and what is gathered about them.
type SourceConfig struct {
	Areas              []osm.Area `json:"areas"`
	Categories         []string   `json:"categories"`
	OvertureCategories []string   `json:"overture_categories"` // read from Overture in each area with a box
	Phrases            []string   `json:"phrases"`
	Pages              []string   `json:"pages"`
	Evidence           string     `json:"evidence"` // EvidenceSiteCheck or EvidenceQuotes
	Fit                string     `json:"fit"`      // what makes a lead a fit, from the strategy
}

// UnmarshalJSON decodes a config, reading one without "evidence" as
// EvidenceSiteCheck, because every osm campaign from before R4 checks sites.
func (c *SourceConfig) UnmarshalJSON(b []byte) error {
	type config SourceConfig // without this method, so decoding it doesn't recurse
	decoded := config{Evidence: EvidenceSiteCheck}
	if err := json.Unmarshal(b, &decoded); err != nil {
		return err
	}
	*c = SourceConfig(decoded)
	return nil
}

// checkSourceConfig refuses an osm or web campaign whose config doesn't
// decode or names another kind of evidence.
func checkSourceConfig(c Campaign) error {
	if c.Source != "osm" && c.Source != "web" {
		return nil
	}
	var cfg SourceConfig
	if err := json.Unmarshal(c.SourceConfig, &cfg); err != nil {
		return fmt.Errorf("decoding source config: %w", err)
	}
	if cfg.Evidence != EvidenceSiteCheck && cfg.Evidence != EvidenceQuotes {
		return fmt.Errorf("source config names evidence %q, not %s or %s", cfg.Evidence, EvidenceSiteCheck, EvidenceQuotes)
	}
	return nil
}
