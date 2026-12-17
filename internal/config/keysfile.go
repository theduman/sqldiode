package config

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	yaml "go.yaml.in/yaml/v3"

	"github.com/theduman/sqldiode/internal/tuikit/keys"
)

// The keys file holds only what the user changed:
//
//	leader: ","
//	keys:
//	  page.next: ctrl+n
//	  down: [n, ctrl+j]
//	  refresh: none

const noKey = "none"

// KeysPath is the keys file, next to the default connections file.
func KeysPath() string { return filepath.Join(filepath.Dir(DefaultPath()), "keys.yaml") }

// LoadKeys reads the keys file. A line with a mistake is left out and
// reported; a missing file means nothing was changed.
func LoadKeys(path string) (keys.Config, []string) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, []string{err.Error()}
	}
	doc, err := parseKeysFile(data)
	if err != nil {
		return nil, []string{err.Error()}
	}
	var cfg keys.Config
	var warns []string
	add := func(name string, v *yaml.Node) {
		seqs, err := keySeqs(v)
		var e keys.Entry
		if err == nil {
			e, err = keys.ParseEntry(name, seqs)
		}
		if err != nil {
			warns = append(warns, fmt.Sprintf("line %d: %s: %v", v.Line, name, err))
			return
		}
		cfg = cfg.With(e)
	}
	root := doc.Content[0]
	for i := 0; i+1 < len(root.Content); i += 2 {
		k, v := root.Content[i], root.Content[i+1]
		switch {
		case k.Value == keys.LeaderName:
			add(keys.LeaderName, v)
		case k.Value != "keys":
			warns = append(warns, fmt.Sprintf("line %d: unknown setting %q", k.Line, k.Value))
		case v.Kind == yaml.MappingNode:
			for j := 0; j+1 < len(v.Content); j += 2 {
				if name := v.Content[j].Value; name == keys.LeaderName {
					warns = append(warns, fmt.Sprintf("line %d: leader goes above keys:, not under it", v.Content[j].Line))
				} else {
					add(name, v.Content[j+1])
				}
			}
		case v.Tag != "!!null":
			warns = append(warns, fmt.Sprintf("line %d: keys must be a list of \"action: key\" lines", v.Line))
		}
	}
	return cfg, warns
}

// parseKeysFile returns the document with a mapping at its root.
func parseKeysFile(data []byte) (*yaml.Node, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, errors.New(strings.TrimPrefix(err.Error(), "yaml: ") + " (symbols such as [ and : need quotes)")
	}
	if doc.Kind == 0 { // empty, or comments only
		doc = yaml.Node{Kind: yaml.DocumentNode, HeadComment: strings.TrimSpace(string(data)), Content: []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}}}
	}
	if doc.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("expected \"keys:\" with one \"action: key\" line for each action")
	}
	return &doc, nil
}

// keySeqs reads a key or a list of keys as written: n, y, 0 and ~ are keys
// here, not YAML booleans, numbers and nulls.
func keySeqs(v *yaml.Node) ([]string, error) {
	switch {
	case v.Kind == yaml.ScalarNode && v.Value == noKey:
		return nil, nil
	case v.Kind == yaml.ScalarNode:
		return []string{v.Value}, nil
	case v.Kind != yaml.SequenceNode:
		return nil, errors.New("expected a key or a list of keys")
	}
	var out []string
	for _, c := range v.Content {
		if c.Kind != yaml.ScalarNode {
			return nil, errors.New("expected a key or a list of keys")
		}
		out = append(out, c.Value)
	}
	return out, nil
}

func keyNode(seqs []string) *yaml.Node {
	str := func(s string) *yaml.Node {
		n := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: s}
		if len(s) == 1 && (s < "a" || s > "z") && (s < "A" || s > "Z") || s == "y" || s == "n" || s == "Y" || s == "N" {
			n.Style = yaml.DoubleQuotedStyle // symbols and YAML 1.1 booleans
		}
		return n
	}
	switch len(seqs) {
	case 0:
		return str(noKey)
	case 1:
		return str(seqs[0])
	}
	l := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Style: yaml.FlowStyle}
	for _, s := range seqs {
		l.Content = append(l.Content, str(s))
	}
	return l
}

// SaveKeys writes changes to the keys file and leaves the rest of it as it
// is, comments included. A file that cannot be read is not touched.
func SaveKeys(path string, changes []keys.Change) error {
	// a linked file (dotfiles) is written where it really is
	if p, err := filepath.EvalSymlinks(path); err == nil {
		path = p
	}
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	doc, err := parseKeysFile(data)
	if err != nil {
		return fmt.Errorf("not saved, fix %s first: %w", path, err)
	}
	root := doc.Content[0]
	for _, c := range changes {
		if c.Name == keys.LeaderName {
			setNode(root, c.Name, c)
			continue
		}
		setNode(keysNode(root), c.Name, c)
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, buf.Bytes(), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// keysNode returns the mapping under "keys:", adding it when it is missing.
func keysNode(root *yaml.Node) *yaml.Node {
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value != "keys" {
			continue
		}
		if v := root.Content[i+1]; v.Kind != yaml.MappingNode {
			root.Content[i+1] = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map",
				HeadComment: v.HeadComment, LineComment: v.LineComment, FootComment: v.FootComment}
		}
		return root.Content[i+1]
	}
	v := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "keys"}, v)
	return v
}

func setNode(m *yaml.Node, name string, c keys.Change) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value != name {
			continue
		}
		if c.Default {
			m.Content = append(m.Content[:i:i], m.Content[i+2:]...)
			return
		}
		v := keyNode(c.Keys)
		v.LineComment = m.Content[i+1].LineComment
		m.Content[i+1] = v
		return
	}
	if !c.Default {
		m.Style = 0 // an emptied "keys: {}" goes back to one line per action
		m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: name}, keyNode(c.Keys))
	}
}

// KeysList is a keys file with every action and its keys; the ones that are
// as by default are comments.
func KeysList(m *keys.Map) string {
	var b strings.Builder
	line := func(indent, name string) {
		out, _ := yaml.Marshal(&yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: name}, keyNode(m.CurrentKeys(name))}})
		s := strings.TrimSpace(string(out))
		if !m.Changed(name) {
			s = "# " + s
		}
		fmt.Fprintf(&b, "%-44s # %s\n", indent+s, m.Describe(name))
	}
	fmt.Fprintf(&b, "# Keys of %s. Saved in %s; lines that start with # are defaults.\n", AppName, KeysPath())
	b.WriteString("# A key: n, G, \"/\", ctrl+n, f5, enter. Keys one after another: g t, leader b.\n")
	b.WriteString("# More than one key: [n, ctrl+j]. No key: none.\n\n")
	line("", keys.LeaderName)
	b.WriteString("\nkeys:\n")
	for _, n := range m.Names() {
		line("  ", n)
	}
	return b.String()
}
