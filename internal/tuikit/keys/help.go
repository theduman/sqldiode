package keys

import (
	"slices"
	"strings"
)

// Section names a help group: a prefix key (for sequences) or a context.
type Section struct {
	Key   string // prefix key ("space", "g") or context name ("" = global)
	Title string
}

// HelpGroup is one block of the help screen.
type HelpGroup struct {
	Title string
	Rows  []HelpRow
}

type HelpRow struct {
	Keys string // pretty, e.g. "␣␣" or "j ↓"
	Desc string
	Name string // the action's name in the keys file; "" when it is not in there
}

// Help groups the bindings for a help screen:
//
//  1. key sequences by their first key, prefixes in the given order (any
//     other prefix follows); a sequence bound in several contexts is listed
//     once with its descriptions joined by " / ";
//  2. single keys by the set of contexts they work in (global first, then
//     keys shared by several contexts, then each context), with keys of the
//     same action merged into one row ("j ↓  Down").
//  3. actions the user left without a key.
func (m *Map) Help(prefixes, contexts []Section) []HelpGroup {
	var out []HelpGroup

	// ---- sequences
	type seq struct {
		keys, name string
		descs      []string
	}
	byPrefix := map[string][]*seq{}
	var prefixSeen []string
	index := map[string]*seq{}
	for _, b := range m.bindings {
		if len(b.Keys) < 2 {
			continue
		}
		k := Pretty(b.Keys)
		id := k + "\x00" + b.Name
		s := index[id]
		if s == nil {
			s = &seq{keys: k, name: b.Name}
			index[id] = s
			p := b.Keys[0]
			if _, ok := byPrefix[p]; !ok {
				prefixSeen = append(prefixSeen, p)
			}
			byPrefix[p] = append(byPrefix[p], s)
		}
		if !slices.Contains(s.descs, b.Desc) {
			s.descs = append(s.descs, b.Desc)
		}
	}
	addPrefix := func(title string, seqs []*seq) {
		g := HelpGroup{Title: title}
		for _, s := range seqs {
			g.Rows = append(g.Rows, HelpRow{s.keys, strings.Join(s.descs, " / "), s.name})
		}
		out = append(out, g)
	}
	done := map[string]bool{}
	for _, p := range prefixes {
		if seqs := byPrefix[p.Key]; seqs != nil {
			addPrefix(p.Title, seqs)
			done[p.Key] = true
		}
	}
	for _, p := range prefixSeen {
		if !done[p] {
			addPrefix(Pretty([]string{p}), byPrefix[p])
		}
	}

	// ---- single keys, grouped by the contexts they work in
	order := map[string]int{}
	titles := map[string]string{}
	for i, c := range contexts {
		order[c.Key], titles[c.Key] = i, c.Title
	}
	type single struct {
		key, name   string
		descs, ctxs []string
	}
	var singles []*single
	byKey := map[string]*single{}
	for _, b := range m.bindings {
		if len(b.Keys) != 1 {
			continue
		}
		id := b.Keys[0] + "\x00" + b.Name
		s := byKey[id]
		if s == nil {
			s = &single{key: b.Keys[0], name: b.Name}
			byKey[id] = s
			singles = append(singles, s)
		}
		if !slices.Contains(s.descs, b.Desc) {
			s.descs = append(s.descs, b.Desc)
		}
		if !slices.Contains(s.ctxs, b.Context) {
			s.ctxs = append(s.ctxs, b.Context)
		}
	}
	type block struct {
		ctxs []string
		rows []HelpRow
		acts map[string]int // name → row index
	}
	var blocks []*block
	byCtxs := map[string]*block{}
	for _, s := range singles {
		slices.SortFunc(s.ctxs, func(a, b string) int { return order[a] - order[b] })
		id := strings.Join(s.ctxs, ",")
		bl := byCtxs[id]
		if bl == nil {
			bl = &block{ctxs: s.ctxs, acts: map[string]int{}}
			byCtxs[id] = bl
			blocks = append(blocks, bl)
		}
		k := Pretty([]string{s.key})
		if i, ok := bl.acts[s.name]; ok {
			bl.rows[i].Keys += " " + k
			continue
		}
		bl.acts[s.name] = len(bl.rows)
		bl.rows = append(bl.rows, HelpRow{k, strings.Join(s.descs, " / "), s.name})
	}
	// global first, then shared blocks, then single contexts in the given order
	slices.SortStableFunc(blocks, func(a, b *block) int {
		ka, kb := order[a.ctxs[0]]*2, order[b.ctxs[0]]*2
		if len(a.ctxs) == 1 {
			ka++
		}
		if len(b.ctxs) == 1 {
			kb++
		}
		return ka - kb
	})
	for _, bl := range blocks {
		var names []string
		for _, c := range bl.ctxs {
			names = append(names, titles[c])
		}
		out = append(out, HelpGroup{Title: strings.Join(names, " · "), Rows: bl.rows})
	}

	// ---- no key
	none := HelpGroup{Title: "No key"}
	for _, n := range m.Names() {
		if len(m.CurrentKeys(n)) == 0 {
			none.Rows = append(none.Rows, HelpRow{"—", m.Describe(n), n})
		}
	}
	if none.Rows != nil {
		out = append(out, none)
	}
	return out
}
