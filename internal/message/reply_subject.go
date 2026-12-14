package message

import "strings"

// ReplySubject is the subject of a reply in the thread that first started:
// "Re: " plus first, or first unchanged when it already starts with "Re:" in
// any letter case, so a thread never reads "Re: Re:".
func ReplySubject(first string) string {
	if len(first) >= 3 && strings.EqualFold(first[:3], "re:") {
		return first
	}
	return "Re: " + first
}
