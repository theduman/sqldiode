package config

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/theduman/sqldiode/internal/tuikit/keys"
)

func keysFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "keys.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadKeys(t *testing.T) {
	cfg, warns := LoadKeys(keysFile(t, `leader: ","
keys:
  page.next: ctrl+n
  search.next: n
  yes: y
  col.first: 0
  tilde: ~
  page.prev: [Ctrl-P, "["]
  buf.close: leader q
  refresh: none
  upper: shift+g
`))
	want := keys.Config{
		{Name: "leader", Keys: []string{","}},
		{Name: "page.next", Keys: []string{"ctrl+n"}},
		{Name: "search.next", Keys: []string{"n"}},
		{Name: "yes", Keys: []string{"y"}},
		{Name: "col.first", Keys: []string{"0"}},
		{Name: "tilde", Keys: []string{"~"}},
		{Name: "page.prev", Keys: []string{"ctrl+p", "["}},
		{Name: "buf.close", Keys: []string{"leader q"}},
		{Name: "refresh"},
		{Name: "upper", Keys: []string{"G"}},
	}
	if len(warns) > 0 || !reflect.DeepEqual(cfg, want) {
		t.Errorf("warnings %q\n got %+v\nwant %+v", warns, cfg, want)
	}
}

// A mistake costs one line, not the whole file.
func TestLoadKeysMistakes(t *testing.T) {
	for in, want := range map[string]string{
		"keys:\n  a: foo\n  ok: x\n":                  `line 2: a: unknown key "foo"`,
		"keys:\n  a:\n  ok: x\n":                      "line 2: a: no key given",
		"keys:\n  a: esc\n  ok: x\n":                  "always cancels",
		"keys:\n  a: 3\n  ok: x\n":                    "starts a count",
		"keys:\n  a: {b: c}\n  ok: x\n":               "expected a key or a list",
		"leader: g t\nkeys:\n  ok: x\n":               "the leader is one key",
		"keys:\n  leader: g\n  ok: x\n":               "leader goes above keys:",
		"colour: red\nkeys:\n  ok: x\n":               `unknown setting "colour"`,
		"keys:\n  ok: x\n  a: \"ctrl+c\"\nleader: f2": "ctrl+c always cancels",
	} {
		cfg, warns := LoadKeys(keysFile(t, in))
		if len(warns) != 1 || !strings.Contains(warns[0], want) {
			t.Errorf("%q: warnings %q, want %q", in, warns, want)
		}
		found := false
		for _, e := range cfg {
			found = found || e.Name == "ok"
		}
		if !found {
			t.Errorf("%q: the good line was lost: %+v", in, cfg)
		}
	}
	for _, in := range []string{"keys:\n  a: [\n", "keys:\n  a: [x\n", "- a\n", "keys: x\n"} {
		if cfg, warns := LoadKeys(keysFile(t, in)); len(warns) != 1 || len(cfg) != 0 {
			t.Errorf("%q: %+v, warnings %q", in, cfg, warns)
		}
	}
	for _, in := range []string{"", "# only a comment\n", "keys:\n", "keys: {}\n"} {
		if cfg, warns := LoadKeys(keysFile(t, in)); len(warns) != 0 || len(cfg) != 0 {
			t.Errorf("%q: %+v, warnings %q", in, cfg, warns)
		}
	}
	if cfg, warns := LoadKeys(filepath.Join(t.TempDir(), "missing.yaml")); cfg != nil || warns != nil {
		t.Errorf("missing file: %+v, %q", cfg, warns)
	}
}

func change(name string, ks ...string) keys.Change {
	return keys.Change{Entry: keys.Entry{Name: name, Keys: ks}}
}

func TestSaveKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new", "keys.yaml")
	save := func(cs ...keys.Change) string {
		t.Helper()
		if err := SaveKeys(path, cs); err != nil {
			t.Fatal(err)
		}
		data, _ := os.ReadFile(path)
		return string(data)
	}
	if got, want := save(change("page.next", "ctrl+n"), change("search.next")), "keys:\n  page.next: ctrl+n\n  search.next: none\n"; got != want {
		t.Errorf("new file:\n%s\nwant\n%s", got, want)
	}
	all := []keys.Change{change("a", "n"), change("b", "y"), change("c", "0"), change("d", "~"), change("e", "#"), change("f", ":", "[", "leader b"),
		change("g", "'"), change("h", "\""), change("i", "\\"), change("j", "-"), change("k", "?"), change("l", "ctrl+space"), change("leader", ",")}
	save(all...)
	cfg, warns := LoadKeys(path)
	for _, c := range all {
		found := false
		for _, e := range cfg {
			found = found || reflect.DeepEqual(e, c.Entry)
		}
		if !found {
			t.Errorf("%+v was not read back: %+v, %q", c.Entry, cfg, warns)
		}
	}
	// back to the defaults, and from there to one line again
	for i := range all {
		all[i] = keys.Change{Entry: keys.Entry{Name: all[i].Name}, Default: true}
	}
	save(append(all, keys.Change{Entry: keys.Entry{Name: "page.next"}, Default: true}, keys.Change{Entry: keys.Entry{Name: "search.next"}, Default: true})...)
	if cfg, warns := LoadKeys(path); len(cfg) != 0 || len(warns) != 0 {
		t.Errorf("after the reset: %+v, %q", cfg, warns)
	}
	if got, want := save(change("down", "n")), "keys:\n  down: \"n\"\n"; got != want {
		t.Errorf("after the reset:\n%s\nwant\n%s", got, want)
	}
}

func TestSaveKeysKeepsTheFile(t *testing.T) {
	path := keysFile(t, "# my keys\nkeys:\n  # paging\n  page.next: ctrl+n # like emacs\n  wrong.name: x\n  down: n\n")
	if err := SaveKeys(path, []keys.Change{change("page.next", "f5"), change("up", "e"), {Entry: keys.Entry{Name: "down"}, Default: true}}); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if want := "# my keys\nkeys:\n  # paging\n  page.next: f5 # like emacs\n  wrong.name: x\n  up: e\n"; string(got) != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	// only comments
	for _, in := range []string{"# my keys\n# more\n", "# my keys\nkeys:\n  # down: j\n"} {
		path = keysFile(t, in)
		if err := SaveKeys(path, []keys.Change{change("up", "e")}); err != nil {
			t.Fatal(err)
		}
		got, _ = os.ReadFile(path)
		if cfg, warns := LoadKeys(path); len(cfg) != 1 || len(warns) != 0 || !strings.Contains(string(got), "# my keys") {
			t.Errorf("%q became\n%s(%+v, %q)", in, got, cfg, warns)
		}
	}
	// a file with a mistake in its YAML is not overwritten
	path = keysFile(t, "keys:\n  a: [\n")
	if err := SaveKeys(path, []keys.Change{change("up", "e")}); err == nil {
		t.Error("a broken file must not be overwritten")
	}
	if got, _ := os.ReadFile(path); string(got) != "keys:\n  a: [\n" {
		t.Errorf("the broken file changed: %q", got)
	}
}

func TestSaveKeysThroughLink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need a privilege on Windows")
	}
	target := keysFile(t, "keys:\n  down: n\n")
	link := filepath.Join(t.TempDir(), "keys.yaml")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := SaveKeys(link, []keys.Change{change("up", "e")}); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Lstat(link); fi.Mode()&os.ModeSymlink == 0 {
		t.Error("the link was replaced by a file")
	}
	if got, _ := os.ReadFile(target); !strings.Contains(string(got), "up: e") {
		t.Errorf("the linked file was not written: %q", got)
	}
}

func TestKeysList(t *testing.T) {
	m := keys.NewMap(keys.B("space b", "buffers", "Buffer list", ""), keys.B("j", "down", "Down", ""), keys.B("/", "search", "Search", ""))
	m, warns := m.Apply(keys.Config{{Name: "down", Keys: []string{"n", "ctrl+j"}}})
	if len(warns) > 0 {
		t.Fatal(warns)
	}
	list := KeysList(m)
	for _, want := range []string{"# leader: space", "  # buffers: leader b", `  down: ["n", ctrl+j]`, `  # search: "/"`, "# Buffer list"} {
		if !strings.Contains(list, want) {
			t.Errorf("%q is missing in\n%s", want, list)
		}
	}
	// the list is a keys file that gives the same keys
	cfg, warns := LoadKeys(keysFile(t, list))
	if len(warns) > 0 || !reflect.DeepEqual(cfg, keys.Config{{Name: "down", Keys: []string{"n", "ctrl+j"}}}) {
		t.Errorf("%+v, %q from\n%s", cfg, warns, list)
	}
	if cfg, _ := LoadKeys(keysFile(t, strings.ReplaceAll(list, "# down", "down"))); len(cfg) != 1 {
		t.Errorf("%+v", cfg)
	}
}
