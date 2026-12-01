// nav.go is an append-only registry (architecture §3). Each screen adds its
// entry; the order here is the order in the sidebar.

package web

// navEntry is one link in the sidebar. Count, when not zero, is shown
// beside it; frame fills it in.
type navEntry struct {
	Label, Path string
	Count       int
}

func navEntries() []navEntry {
	return []navEntry{
		{Label: "Overview", Path: "/"},
		{Label: "Approvals", Path: "/approvals"},
		{Label: "Inbox", Path: "/inbox"},
		{Label: "Leads", Path: "/leads"},
		{Label: "Costs", Path: "/costs"},
		{Label: "System", Path: "/system"},
		{Label: "Settings", Path: "/settings"},
		{Label: "Campaigns", Path: "/campaigns"},
		{Label: "Channels", Path: "/channels"},
		{Label: "Brief", Path: "/brief"},
		{Label: "Strategy", Path: "/strategy"},
		{Label: "Posts", Path: "/posts"},
		{Label: "Suggestions", Path: "/suggestions"},
		{Label: "Experiments", Path: "/experiments"},
		{Label: "Quality", Path: "/quality"},
	}
}
