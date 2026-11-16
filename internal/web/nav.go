// nav.go is an append-only registry (architecture §3). Each screen adds its
// entry; the order here is the order in the sidebar.

package web

// navEntry is one link in the sidebar.
type navEntry struct{ Label, Path string }

func navEntries() []navEntry {
	return []navEntry{
		{Label: "Overview", Path: "/"},
		{Label: "Leads", Path: "/leads"},
		{Label: "Costs", Path: "/costs"},
		{Label: "System", Path: "/system"},
		{Label: "Settings", Path: "/settings"},
		{Label: "Campaigns", Path: "/campaigns"},
		{Label: "Channels", Path: "/channels"},
	}
}
