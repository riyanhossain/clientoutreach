package browsertest

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/net/html"
)

// compound is one step of a selector: everything one element must match.
type compound struct {
	tag, id string
	classes []string
	attrs   []attrMatch
}

type attrMatch struct {
	name, value string
	hasValue    bool // [name=value], not just [name]
}

// parseSelector reads the subset the package comment documents, and refuses
// anything else, so a test never passes on a selector Chromium reads
// differently.
func parseSelector(css string) ([]compound, error) {
	var sel []compound
	for _, part := range splitDescendants(css) {
		c, err := parseCompound(part)
		if err != nil {
			return nil, fmt.Errorf("browsertest: selector %q: %w", css, err)
		}
		sel = append(sel, c)
	}
	if len(sel) == 0 {
		return nil, fmt.Errorf("browsertest: empty selector")
	}
	return sel, nil
}

// splitDescendants splits css at white space outside brackets.
func splitDescendants(css string) []string {
	var parts []string
	start, inBrackets := -1, false
	for i, r := range css {
		switch {
		case r == '[':
			inBrackets = true
		case r == ']':
			inBrackets = false
		case unicode.IsSpace(r) && !inBrackets:
			if start >= 0 {
				parts = append(parts, css[start:i])
				start = -1
			}
			continue
		}
		if start < 0 {
			start = i
		}
	}
	if start >= 0 {
		parts = append(parts, css[start:])
	}
	return parts
}

func parseCompound(s string) (compound, error) {
	var c compound
	for i := 0; i < len(s); {
		switch s[i] {
		case '#', '.':
			name := ident(s[i+1:])
			if name == "" {
				return c, fmt.Errorf("a name must follow %q", s[i])
			}
			if s[i] == '#' {
				c.id = name
			} else {
				c.classes = append(c.classes, name)
			}
			i += 1 + len(name)
		case '[':
			end := strings.IndexByte(s[i:], ']')
			if end < 0 {
				return c, fmt.Errorf("unclosed [")
			}
			name, value, hasValue := strings.Cut(s[i+1:i+end], "=")
			name, value = strings.TrimSpace(name), strings.TrimSpace(value)
			if name == "" || ident(name) != name {
				return c, fmt.Errorf("bad attribute name %q", name)
			}
			if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
				value = value[1 : len(value)-1]
			}
			c.attrs = append(c.attrs, attrMatch{name: strings.ToLower(name), value: value, hasValue: hasValue})
			i += end + 1
		default:
			name := ident(s[i:])
			if i > 0 || name == "" {
				return c, fmt.Errorf("unsupported at %q", s[i:])
			}
			c.tag = strings.ToLower(name)
			i += len(name)
		}
	}
	return c, nil
}

// ident is the longest prefix of s made of letters, digits, '-' and '_'.
func ident(s string) string {
	end := strings.IndexFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '_'
	})
	if end < 0 {
		return s
	}
	return s[:end]
}

func (c compound) matches(n *html.Node) bool {
	if n.Type != html.ElementNode || (c.tag != "" && n.Data != c.tag) {
		return false
	}
	if id, ok := attr(n, "id"); c.id != "" && (!ok || id != c.id) {
		return false
	}
	class, _ := attr(n, "class")
	for _, want := range c.classes {
		if !slices.Contains(strings.Fields(class), want) {
			return false
		}
	}
	for _, a := range c.attrs {
		if v, ok := attr(n, a.name); !ok || (a.hasValue && v != a.value) {
			return false
		}
	}
	return true
}

// matches reports whether n matches sel: its last step, and each earlier step
// on some ancestor, in order.
func matches(sel []compound, n *html.Node) bool {
	i := len(sel) - 1
	if !sel[i].matches(n) {
		return false
	}
	i--
	for p := n.Parent; p != nil && i >= 0; p = p.Parent {
		if sel[i].matches(p) {
			i--
		}
	}
	return i < 0
}

func attr(n *html.Node, name string) (string, bool) {
	for _, a := range n.Attr {
		if a.Key == name {
			return a.Val, true
		}
	}
	return "", false
}
