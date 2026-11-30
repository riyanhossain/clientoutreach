// Package overture reads businesses from the Overture Maps Places GeoParquet
// dataset through its public STAC catalog and upserts them as Segment A leads.
package overture

import (
	"bufio"
	_ "embed"
	"slices"
	"strings"
	"sync"
)

//go:embed categories.txt
var categoriesFile string

var loadedCategories = sync.OnceValues(func() ([]string, map[string]struct{}) {
	var list []string
	set := make(map[string]struct{}, 300)
	sc := bufio.NewScanner(strings.NewReader(categoriesFile))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if _, dup := set[line]; dup {
			continue
		}
		set[line] = struct{}{}
		list = append(list, line)
	}
	return list, set
})

// Categories returns Overture Maps' embedded basic_category labels.
func Categories() []string {
	list, _ := loadedCategories()
	return slices.Clone(list)
}

// IsCategory reports whether s is a known Overture Maps basic_category label.
func IsCategory(s string) bool {
	_, set := loadedCategories()
	_, ok := set[s]
	return ok
}
