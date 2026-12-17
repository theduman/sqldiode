// Package keys resolves Neovim-style key sequences ("space space", "g t",
// "] p", counts like "3 g t") into named actions.
package keys

import (
	"sort"
	"strings"
)

// Leader is the key that starts <leader> sequences.
const Leader = "space"

type Binding struct {
	Keys    []string // e.g. {"space", "space"} or {"g", "t"}
	Action  string
	Desc    string
	Context string // "" = everywhere, otherwise a context name (e.g. "grid", "sidebar")

	// Name is what the action is called in the keys file. Actions that do the
	// same in different places ("down") share one, and so change together.
	Name  string
	Fixed bool // always works, whatever the user changes
}

type Map struct {
	bindings []Binding
	base     []Binding // the default bindings; nil when these are the defaults
	cfg      Config    // what the user changed
}

// NewMap makes a keymap. A binding without a name is called like its action.
func NewMap(bs ...Binding) *Map {
	for i := range bs {
		if bs[i].Name == "" {
			bs[i].Name = bs[i].Action
		}
	}
	return &Map{bindings: bs}
}

// B is a small constructor: B("g t", "buf.next", "Next buffer", "").
func B(seq, action, desc, context string) Binding {
	return Binding{Keys: strings.Fields(seq), Action: action, Desc: desc, Context: context}
}

func (m *Map) Bindings() []Binding { return m.bindings }

type Status int

const (
	NoMatch Status = iota
	Pending
	Matched
)

// State holds the in-progress sequence and count.
type State struct {
	Pending []string
	Count   int
}

func (s *State) Reset() { s.Pending, s.Count = nil, 0 }

// Active reports whether a sequence or count is being typed.
func (s *State) Active() bool { return len(s.Pending) > 0 || s.Count > 0 }

func (m *Map) applies(b Binding, ctx string) bool {
	return b.Context == "" || b.Context == ctx
}

// Feed adds a key. On Matched it returns the action and the count (0 = none)
// and resets the state. On NoMatch the state is reset as well.
func (m *Map) Feed(s *State, key, ctx string) (string, int, Status) {
	if len(s.Pending) == 0 {
		if len(key) == 1 && key[0] >= '1' && key[0] <= '9' || key == "0" && s.Count > 0 {
			s.Count = s.Count*10 + int(key[0]-'0')
			if s.Count > 99999 {
				s.Count = 99999
			}
			return "", 0, Pending
		}
	}
	seq := append(append([]string(nil), s.Pending...), key)
	prefix := false
	for _, b := range m.bindings {
		if !m.applies(b, ctx) || len(b.Keys) < len(seq) {
			continue
		}
		if !equal(b.Keys[:len(seq)], seq) {
			continue
		}
		if len(b.Keys) == len(seq) {
			count := s.Count
			s.Reset()
			return b.Action, count, Matched
		}
		prefix = true
	}
	if prefix {
		s.Pending = seq
		return "", 0, Pending
	}
	s.Reset()
	return "", 0, NoMatch
}

// Continuations lists the bindings that can complete the pending sequence,
// for the which-key hint.
func (m *Map) Continuations(pending []string, ctx string) []Binding {
	var out []Binding
	seen := map[string]bool{}
	for _, b := range m.bindings {
		if !m.applies(b, ctx) || len(b.Keys) <= len(pending) || !equal(b.Keys[:len(pending)], pending) {
			continue
		}
		next := strings.Join(b.Keys[len(pending):], " ")
		if seen[next] {
			continue
		}
		seen[next] = true
		out = append(out, b)
	}
	sort.SliceStable(out, func(i, j int) bool {
		return strings.Join(out[i].Keys, " ") < strings.Join(out[j].Keys, " ")
	})
	return out
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Pretty renders a key sequence for display: "space space" → "␣␣", "g t" → "gt".
func Pretty(ks []string) string {
	var b strings.Builder
	for _, k := range ks {
		switch k {
		case Leader:
			b.WriteString("␣")
		case "enter":
			b.WriteString("⏎")
		case "left":
			b.WriteString("←")
		case "right":
			b.WriteString("→")
		case "up":
			b.WriteString("↑")
		case "down":
			b.WriteString("↓")
		default:
			if len(k) > 1 {
				b.WriteString("<" + k + ">")
			} else {
				b.WriteString(k)
			}
		}
	}
	return b.String()
}
