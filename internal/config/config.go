// Package config loads connection definitions from
// ~/.config/<AppName>/connections.yaml. Passwords never live in this file;
// they come from the OS keyring (see password.go).
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"

	yaml "go.yaml.in/yaml/v3"
)

// AppName is the single place the application name lives.
const AppName = "sqldiode"

type TLSMode string

const (
	TLSOff       TLSMode = "off"
	TLSPreferred TLSMode = "preferred"
	TLSVerify    TLSMode = "verify"
	// TLSVerifyCA checks the certificate against CAFile but not the host
	// name, like the mysql client's --ssl-mode=VERIFY_CA.
	TLSVerifyCA TLSMode = "verify-ca"
)

type Connection struct {
	Name string `yaml:"name"`
	Host string `yaml:"host"`
	Port int    `yaml:"port,omitempty"`
	User string `yaml:"user"`
	// Database limits the connection to one schema: only its tables are
	// listed and selectable. Empty = every schema.
	Database string  `yaml:"database,omitempty"`
	TLS      TLSMode `yaml:"tls,omitempty"`
	CAFile   string  `yaml:"caFile,omitempty"`

	// MCP exposes the connection to AI agents through "<AppName> mcp"
	// (run without connection names).
	MCP bool `yaml:"mcp,omitempty"`

	// Password is never saved to the file. It is only set for a connection
	// that is being edited and not saved yet; otherwise the OS keyring is used.
	Password string `yaml:"-"`
	// NoSavedPassword makes an empty Password mean "no password" instead of
	// "the one in the keyring": an edited connection whose host, port or
	// user changed must not send its saved password to the new target.
	NoSavedPassword bool `yaml:"-"`
}

type File struct {
	Connections []Connection `yaml:"connections"`
}

// DefaultPath returns ~/.config/<AppName>/connections.yaml (XDG_CONFIG_HOME aware).
func DefaultPath() string {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, AppName, "connections.yaml")
}

// Load reads and validates the config file. A missing file is reported with
// os.ErrNotExist (the app then starts with no connections).
func Load(path string) ([]Connection, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(data)
}

func Parse(data []byte) ([]Connection, error) {
	var f File
	if err := yaml.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("cannot read config: %w", err)
	}
	if len(f.Connections) == 0 {
		return nil, errors.New("config has no connections")
	}
	if err := Check(f.Connections); err != nil {
		return nil, err
	}
	return f.Connections, nil
}

// Check validates the connections and fills in defaults, in place.
func Check(conns []Connection) error {
	seen := map[string]bool{}
	for i := range conns {
		c := &conns[i]
		if c.Name == "" {
			return fmt.Errorf("connection #%d has no name", i+1)
		}
		if seen[c.Name] {
			return fmt.Errorf("connection name used twice: %q", c.Name)
		}
		seen[c.Name] = true
		if c.Host == "" {
			return fmt.Errorf("connection %q has no host", c.Name)
		}
		if c.User == "" {
			return fmt.Errorf("connection %q has no user", c.Name)
		}
		switch c.TLS {
		case "", TLSOff, TLSPreferred, TLSVerify, TLSVerifyCA:
		default:
			return fmt.Errorf("%q: tls must be off, preferred, verify or verify-ca (got %q)", c.Name, c.TLS)
		}
		if c.TLS == TLSVerifyCA && c.CAFile == "" {
			return fmt.Errorf("%q: tls verify-ca needs a caFile", c.Name)
		}
		c.CAFile = expandHome(c.CAFile)
		c.applyDefaults()
	}
	return nil
}

func (c *Connection) applyDefaults() {
	if c.Port == 0 {
		c.Port = 3306
	}
	if c.TLS == "" {
		// Encrypted when the server offers TLS, without checking the
		// certificate, like the mysql client's default. Many servers use
		// MySQL's auto-generated self-signed certificate, which "verify"
		// rejects; "verify" stays available for servers with a real one.
		c.TLS = TLSPreferred
	}
}

// IsLoopback reports whether the host is this machine.
func (c Connection) IsLoopback() bool {
	h := strings.ToLower(c.Host)
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func (c Connection) Addr() string {
	return net.JoinHostPort(c.Host, fmt.Sprint(c.Port))
}

// Save validates conns and writes them to path (creating the directory).
// Comments in an existing file are not kept. With no connections the file
// is removed: the app then starts as on first use.
func Save(path string, conns []Connection) error {
	if err := Check(conns); err != nil {
		return err
	}
	if len(conns) == 0 {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	data, err := yaml.Marshal(File{Connections: conns})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func expandHome(p string) string {
	if strings.HasPrefix(p, "~/") {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, p[2:])
	}
	return p
}
