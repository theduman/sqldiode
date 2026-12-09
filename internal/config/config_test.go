package config

import (
	"errors"
	"io/fs"
	"os"
	"runtime"
	"strings"
	"testing"
)

func TestParseDefaults(t *testing.T) {
	conns, err := Parse([]byte(`
connections:
  - name: local
    host: 127.0.0.1
    user: root
  - name: prod
    host: db.example.com
    port: 3307
    user: reader
    tls: preferred
`))
	if err != nil {
		t.Fatal(err)
	}
	if conns[0].Port != 3306 || conns[0].TLS != TLSPreferred {
		t.Errorf("local defaults wrong: %+v", conns[0])
	}
	if conns[1].Port != 3307 || conns[1].TLS != TLSPreferred {
		t.Errorf("prod parsed wrong: %+v", conns[1])
	}
}

func TestTLSDefaultsToPreferred(t *testing.T) {
	conns, err := Parse([]byte("connections:\n  - {name: p, host: db.example.com, user: u}\n  - {name: v, host: db.example.com, user: u, tls: verify}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if conns[0].TLS != TLSPreferred || conns[1].TLS != TLSVerify {
		t.Errorf("want preferred by default and verify when set, got %q %q", conns[0].TLS, conns[1].TLS)
	}
}

func TestVerifyCAParses(t *testing.T) {
	conns, err := Parse([]byte("connections:\n  - {name: a, host: h, user: u, tls: verify-ca, caFile: /tmp/ca.pem}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if conns[0].TLS != TLSVerifyCA {
		t.Errorf("want verify-ca, got %q", conns[0].TLS)
	}
}

func TestParseErrors(t *testing.T) {
	cases := map[string]string{
		"empty":                    "connections: []",
		"no name":                  "connections:\n  - {host: h, user: u}",
		"no host":                  "connections:\n  - {name: a, user: u}",
		"dup":                      "connections:\n  - {name: a, host: h, user: u}\n  - {name: a, host: h, user: u}",
		"bad tls":                  "connections:\n  - {name: a, host: h, user: u, tls: maybe}",
		"verify-ca without caFile": "connections:\n  - {name: a, host: h, user: u, tls: verify-ca}",
		"bad yaml":                 "connections: [",
		"no user":                  "connections:\n  - {name: a, host: h}",
	}
	for name, in := range cases {
		if _, err := Parse([]byte(in)); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestSaveRoundTrip(t *testing.T) {
	path := t.TempDir() + "/sub/connections.yaml"
	in := []Connection{
		{Name: "local", Host: "127.0.0.1", User: "root", Password: "never-written"},
		{Name: "prod", Host: "db.example.com", Port: 3307, User: "reader", Database: "shop"},
	}
	if err := Save(path, in); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if strings.Contains(string(data), "never-written") || strings.Contains(string(data), "password") {
		t.Fatalf("password leaked into the file:\n%s", data)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Port != 3306 || got[0].TLS != TLSPreferred || got[1].Database != "shop" || got[1].TLS != TLSPreferred {
		t.Fatalf("round trip: %+v", got)
	}
	// Windows has no Unix permission bits (the user profile's ACLs protect the file)
	if st, _ := os.Stat(path); runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Fatalf("mode: %v", st.Mode())
	}
	if err := Save(path, append(in, in[0])); err == nil {
		t.Fatal("duplicate names must be refused")
	}
}

// Deleting the last connection removes the file, so the next start is like
// the first one (an empty list would be refused by Load).
func TestSaveNoConnectionsRemovesFile(t *testing.T) {
	path := t.TempDir() + "/connections.yaml"
	if err := Save(path, []Connection{{Name: "local", Host: "127.0.0.1", User: "root"}}); err != nil {
		t.Fatal(err)
	}
	if err := Save(path, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("want no file, got %v", err)
	}
	if err := Save(path, nil); err != nil {
		t.Fatalf("no file to remove: %v", err)
	}
}
