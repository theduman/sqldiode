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
}

// Help groups the bindings for a help screen:
//
//  1. key sequences by their first key, prefixes in the given order (any
//     other prefix follows); a sequence bound in several contexts is listed
//     once with its descriptions joined by " / ";
//  2. single keys by the set of contexts they work in (global first, then
//     keys shared by several contexts, then each context), with keys of the
//     same action merged into one row ("j ↓  Down").
func (m *Map) Help(prefixes, contexts []Section) []HelpGroup {
	var out []HelpGroup

	// ---- sequences
	type seq struct {
		keys  string
		descs []string
	}
	byPrefix := map[string][]*seq{}
	var prefixSeen []string
	index := map[string]*seq{}
	for _, b := range m.bindings {
		if len(b.Keys) < 2 {
			continue
		}
		k := Pretty(b.Keys)
		s := index[k]
		if s == nil {
			s = &seq{keys: k}
			index[k] = s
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
			g.Rows = append(g.Rows, HelpRow{s.keys, strings.Join(s.descs, " / ")})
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
		key, action, desc string
		ctxs              []string
	}
	var singles []*single
	byKey := map[string]*single{}
	for _, b := range m.bindings {
		if len(b.Keys) != 1 {
			continue
		}
		id := b.Keys[0] + "\x00" + b.Action
		s := byKey[id]
		if s == nil {
			s = &single{key: b.Keys[0], action: b.Action, desc: b.Desc}
			byKey[id] = s
			singles = append(singles, s)
		}
		if !slices.Contains(s.ctxs, b.Context) {
			s.ctxs = append(s.ctxs, b.Context)
		}
	}
	type block struct {
		ctxs []string
		rows []HelpRow
		acts map[string]int // action+desc → row index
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
		if i, ok := bl.acts[s.action+"\x00"+s.desc]; ok {
			bl.rows[i].Keys += " " + k
			continue
		}
		bl.acts[s.action+"\x00"+s.desc] = len(bl.rows)
		bl.rows = append(bl.rows, HelpRow{k, s.desc})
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
	return out
}
