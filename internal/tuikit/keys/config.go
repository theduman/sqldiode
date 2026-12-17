package keys

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// LeaderName is the name of the leader key's own setting and, inside a key
// sequence, the word that stands for that key ("leader b").
const LeaderName = "leader"

// Entry gives an action the keys the user chose. Keys are sequences as in
// the keys file ("ctrl+n", "leader b"); none: the action has no key.
type Entry struct {
	Name string
	Keys []string
}

// Config is what the user changed, in the order of the keys file.
type Config []Entry

func (c Config) index(name string) int {
	return slices.IndexFunc(c, func(e Entry) bool { return e.Name == name })
}

// With returns a copy of c with e added, or put in the place of the entry
// with the same name.
func (c Config) With(e Entry) Config {
	out := slices.Clone(c)
	if i := out.index(e.Name); i >= 0 {
		out[i] = e
		return out
	}
	return append(out, e)
}

// Without returns a copy of c without the entry called name.
func (c Config) Without(name string) Config {
	return slices.DeleteFunc(slices.Clone(c), func(e Entry) bool { return e.Name == name })
}

func (c Config) leader() string {
	if i := c.index(LeaderName); i >= 0 && len(c[i].Keys) == 1 {
		return c[i].Keys[0]
	}
	return Leader
}

// Change is one edit of the keys file: new keys, or back to the default.
type Change struct {
	Entry
	Default bool
}

// ---------------------------------------------------------------- key names

var modifiers = []string{"ctrl", "alt", "shift", "meta", "hyper", "super"} // in the order the terminal library writes them

var namedKeys = map[string]bool{}

func init() {
	for _, k := range strings.Fields("enter tab backspace esc space up down left right begin find insert delete select " +
		"pgup pgdown home end equal mul plus comma minus period div sep") {
		namedKeys[k] = true
	}
	for i := 1; i <= 63; i++ {
		namedKeys["f"+strconv.Itoa(i)] = true
	}
}

// parseKey returns one key the way the terminal library names it.
func parseKey(s string) (string, error) {
	rest := s
	mods := map[string]bool{}
	for {
		i := strings.IndexAny(rest, "+-")
		if i <= 0 || i == len(rest)-1 || !slices.Contains(modifiers, strings.ToLower(rest[:i])) {
			break
		}
		mods[strings.ToLower(rest[:i])] = true
		rest = rest[i+1:]
	}
	if utf8.RuneCountInString(rest) == 1 {
		switch {
		case len(mods) == 1 && mods["shift"]: // shift+g arrives as G
			return strings.ToUpper(rest), nil
		case mods["ctrl"]:
			rest = strings.ToLower(rest)
		}
	} else if rest = strings.ToLower(rest); !namedKeys[rest] {
		return "", fmt.Errorf("unknown key %q", s)
	}
	out := ""
	for _, m := range modifiers {
		if mods[m] {
			out += m + "+"
		}
	}
	return out + rest, nil
}

// ParseSeq checks a key sequence ("g t", "ctrl+n", "leader b") and returns
// it in its normal form.
func ParseSeq(s string) (string, error) {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return "", errors.New("no key given")
	}
	for i, f := range fields {
		if f == LeaderName {
			continue
		}
		k, err := parseKey(f)
		switch {
		case err != nil:
			return "", err
		case k == "esc" || k == "ctrl+c":
			return "", fmt.Errorf("%s always cancels and cannot be used", k)
		case i == 0 && len(k) == 1 && k >= "1" && k <= "9":
			return "", fmt.Errorf("%s starts a count (3j) and cannot be used", k)
		}
		fields[i] = k
	}
	return strings.Join(fields, " "), nil
}

// ParseEntry checks the keys of one action and returns them in their normal
// form, each once.
func ParseEntry(name string, seqs []string) (Entry, error) {
	e := Entry{Name: name}
	for _, s := range seqs {
		k, err := ParseSeq(s)
		if err != nil {
			return e, err
		}
		if !slices.Contains(e.Keys, k) {
			e.Keys = append(e.Keys, k)
		}
	}
	if name == LeaderName && (len(e.Keys) != 1 || strings.Contains(e.Keys[0], " ") || e.Keys[0] == LeaderName) {
		return e, errors.New("the leader is one key")
	}
	return e, nil
}

// ---------------------------------------------------------------- applying

// Names are the actions whose keys can be changed, in keymap order.
func (m *Map) Names() []string {
	var out []string
	for _, b := range m.defaults() {
		if !b.Fixed && !slices.Contains(out, b.Name) {
			out = append(out, b.Name)
		}
	}
	return out
}

func (m *Map) defaults() []Binding {
	if m.base != nil {
		return m.base
	}
	return m.bindings
}

// DefaultKeys are the keys name has when the user changed nothing, written
// as in the keys file.
func (m *Map) DefaultKeys(name string) []string {
	if name == LeaderName {
		return []string{Leader}
	}
	var out []string
	for _, b := range m.defaults() {
		if b.Name != name || b.Fixed {
			continue
		}
		ks := slices.Clone(b.Keys)
		for i, k := range ks {
			if k == Leader {
				ks[i] = LeaderName
			}
		}
		if s := strings.Join(ks, " "); !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// CurrentKeys are the keys name has now, written as in the keys file.
func (m *Map) CurrentKeys(name string) []string {
	if i := m.cfg.index(name); i >= 0 {
		return m.cfg[i].Keys
	}
	return m.DefaultKeys(name)
}

// Changed reports whether the user gave name other keys.
func (m *Map) Changed(name string) bool { return m.cfg.index(name) >= 0 }

// Describe is the action's description on the help screen.
func (m *Map) Describe(name string) string {
	if name == LeaderName {
		return "Leader key"
	}
	for _, b := range m.defaults() {
		if b.Name == name {
			return b.Desc
		}
	}
	return name
}

// Leader is the current leader key.
func (m *Map) Leader() string { return m.cfg.leader() }

// Hint is the first key of an action for a hint on the screen, e.g. "␣␣".
// It is empty when the action has no key.
func (m *Map) Hint(name string) string {
	for _, b := range m.bindings {
		if b.Name == name {
			return Pretty(b.Keys)
		}
	}
	return ""
}

// PrettySeq renders a sequence of the keys file: "leader b" → "␣b".
func (m *Map) PrettySeq(s string) string { return Pretty(resolve(s, m.Leader())) }

func resolve(seq, leader string) []string {
	ks := strings.Fields(seq)
	for i, k := range ks {
		if k == LeaderName {
			ks[i] = leader
		}
	}
	return ks
}

// build returns the bindings with cfg applied. A changed action gets its new
// keys everywhere it works; fixed keys stay.
func build(base []Binding, cfg Config) []Binding {
	leader := cfg.leader()
	done := map[string]bool{}
	var out []Binding
	for _, b := range base {
		i := cfg.index(b.Name)
		if b.Fixed || i < 0 {
			b.Keys = slices.Clone(b.Keys)
			for j, k := range b.Keys {
				if k == Leader {
					b.Keys[j] = leader
				}
			}
			out = append(out, b)
			continue
		}
		target := b.Name + "\x00" + b.Context + "\x00" + b.Action
		if done[target] {
			continue
		}
		done[target] = true
		for _, s := range cfg[i].Keys {
			b.Keys = resolve(s, leader)
			out = append(out, b)
		}
	}
	return out
}

// clash finds two bindings that cannot both work: in the same place one is
// the start of the other, or the two are equal.
func clash(bs []Binding) (a, b Binding, found bool) {
	for i, a := range bs {
		for _, b := range bs[i+1:] {
			if a.Context != b.Context && a.Context != "" && b.Context != "" {
				continue
			}
			n := min(len(a.Keys), len(b.Keys))
			if !equal(a.Keys[:n], b.Keys[:n]) || a.Name == b.Name && len(a.Keys) == len(b.Keys) {
				continue
			}
			return a, b, true
		}
	}
	return a, b, false
}

// release returns cfg with key taken away from name.
func (m *Map) release(cfg Config, name string, key []string) (Config, Entry) {
	have := m.DefaultKeys(name)
	if i := cfg.index(name); i >= 0 {
		have = cfg[i].Keys
	}
	e := Entry{Name: name}
	for _, s := range have {
		if !equal(resolve(s, cfg.leader()), key) {
			e.Keys = append(e.Keys, s)
		}
	}
	return cfg.With(e), e
}

// Apply returns the keymap with the user's keys. What cannot work is left
// out, and said in a warning; everything else keeps working. A key the user
// gave to one action is taken away from the action that has it by default.
func (m *Map) Apply(cfg Config) (*Map, []string) {
	base := m.defaults()
	names := m.Names()
	var warns []string
	var ok Config
	for _, e := range cfg {
		if e.Name != LeaderName && !slices.Contains(names, e.Name) {
			warns = append(warns, fmt.Sprintf("unknown action %q", e.Name))
			continue
		}
		ok = ok.With(e)
	}
	for {
		bs := build(base, ok)
		a, b, found := clash(bs)
		if !found {
			return &Map{bindings: bs, base: base, cfg: ok}, warns
		}
		ia, ib := ok.index(a.Name), ok.index(b.Name)
		if a.Fixed {
			ia = -1
		}
		if b.Fixed {
			ib = -1
		}
		switch {
		case ia < 0 && ib < 0: // only another leader makes the defaults clash
			if ok.index(LeaderName) < 0 {
				return &Map{bindings: bs, base: base, cfg: ok}, warns
			}
			warns = append(warns, fmt.Sprintf("leader: %s clashes with %s (%s)", Pretty([]string{ok.leader()}), Pretty(b.Keys), b.Name))
			ok = ok.Without(LeaderName)
		case len(a.Keys) == len(b.Keys) && (ia < 0) != (ib < 0) && !a.Fixed && !b.Fixed:
			user, other := a, b
			if ia < 0 {
				user, other = b, a
			}
			warns = append(warns, fmt.Sprintf("%s is now %s, no longer %s", Pretty(user.Keys), user.Name, other.Name))
			ok, _ = m.release(ok, other.Name, other.Keys)
		default:
			drop, other := a, b
			if ib > ia {
				drop, other = b, a
			}
			warns = append(warns, fmt.Sprintf("%s: %s clashes with %s (%s)", drop.Name, Pretty(drop.Keys), Pretty(other.Keys), other.Name))
			ok = ok.Without(drop.Name)
		}
	}
}

// Edit is the result of changing one action's keys in the app.
type Edit struct {
	Map     *Map
	Changes []Change // for the keys file
	Taken   []string // actions that lose a key to the changed one
}

// PrefixError says that a key cannot be used alone because longer sequences
// start with it; one more key may make it work.
type PrefixError struct{ Key, Other string }

func (e *PrefixError) Error() string { return e.Key + " starts other keys (" + e.Other + ")" }

// Set gives name the keys seqs; a key another action has is taken from it.
func (m *Map) Set(name string, seqs []string) (*Edit, error) {
	e, err := ParseEntry(name, seqs)
	if err != nil {
		return nil, err
	}
	if slices.Equal(e.Keys, m.DefaultKeys(name)) {
		return m.Reset(name)
	}
	return m.edit(name, m.cfg.With(e), Change{Entry: e})
}

// Reset gives name its default keys back.
func (m *Map) Reset(name string) (*Edit, error) {
	return m.edit(name, m.cfg.Without(name), Change{Entry: Entry{Name: name}, Default: true})
}

func (m *Map) edit(name string, cfg Config, first Change) (*Edit, error) {
	base := m.defaults()
	ed := &Edit{Changes: []Change{first}}
	for {
		bs := build(base, cfg)
		mine, other, found := clash(bs)
		if !found {
			ed.Map = &Map{bindings: bs, base: base, cfg: cfg}
			return ed, nil
		}
		if mine.Name != name || mine.Fixed {
			mine, other = other, mine
		}
		switch {
		case name == LeaderName:
			return nil, fmt.Errorf("%s clashes with %s (%s)", Pretty([]string{cfg.leader()}), Pretty(other.Keys), other.Desc)
		case other.Fixed:
			return nil, fmt.Errorf("%s cannot be changed", Pretty(other.Keys))
		case len(mine.Keys) < len(other.Keys):
			return nil, &PrefixError{Pretty(mine.Keys), Pretty(other.Keys)}
		case len(mine.Keys) > len(other.Keys):
			return nil, fmt.Errorf("%s already is %q", Pretty(other.Keys), other.Desc)
		}
		var e Entry
		cfg, e = m.release(cfg, other.Name, other.Keys)
		ed.Changes = append(ed.Changes, Change{Entry: e})
		ed.Taken = append(ed.Taken, other.Desc)
	}
}

// FileSeq writes pressed keys as in the keys file: "space", "b" → "leader b".
// The leader key pressed alone stays itself.
func (m *Map) FileSeq(pressed []string) string {
	ks := slices.Clone(pressed)
	if len(ks) > 1 && ks[0] == m.Leader() {
		for i, k := range ks {
			if k == m.Leader() {
				ks[i] = LeaderName
			}
		}
	}
	return strings.Join(ks, " ")
}
