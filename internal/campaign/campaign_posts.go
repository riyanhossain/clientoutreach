package campaign

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	minPostsPhrases = 1
	maxPostsPhrases = 10
	maxPhraseChars  = 100
)

// isBrowserChannel reports whether ch is a browser network supported for posts
// campaigns (architecture-fleet §16.7).
func isBrowserChannel(ch string) bool {
	return ch == "linkedin"
}

// checkPostsConfig validates source_config_json for a posts campaign:
// {"phrases": [...]} with 1 to 10 non-empty phrases of up to 100 characters
// each (architecture-fleet §16.7).
func checkPostsConfig(c Campaign) error {
	if c.Source != "posts" {
		return nil
	}
	var cfg struct {
		Phrases []string `json:"phrases"`
	}
	if err := json.Unmarshal(c.SourceConfig, &cfg); err != nil {
		return fmt.Errorf("decoding source config: %w", err)
	}
	if len(cfg.Phrases) < minPostsPhrases || len(cfg.Phrases) > maxPostsPhrases {
		return fmt.Errorf("posts source config needs %d to %d phrases, not %d",
			minPostsPhrases, maxPostsPhrases, len(cfg.Phrases))
	}
	for i, raw := range cfg.Phrases {
		p := strings.TrimSpace(raw)
		if p == "" {
			return fmt.Errorf("posts source config phrase %d is empty", i+1)
		}
		if utf8.RuneCountInString(p) > maxPhraseChars {
			return fmt.Errorf("posts source config phrase %d exceeds %d characters", i+1, maxPhraseChars)
		}
	}
	return nil
}
