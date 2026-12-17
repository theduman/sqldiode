package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/signal"
	"runtime/debug"
	"slices"
	"strings"
	"syscall"

	tea "charm.land/bubbletea/v2"
	"golang.org/x/term"

	"github.com/theduman/sqldiode/internal/config"
	"github.com/theduman/sqldiode/internal/mcpserver"
	"github.com/theduman/sqldiode/internal/tuikit/keys"
	"github.com/theduman/sqldiode/internal/ui/app"
)

const usage = `usage:
  %[1]s [connection-name]           open the app (connection name is optional)
  %[1]s passwd <connection-name>    save the connection's password to the OS keyring
  %[1]s mcp [-timeout 30s] [connection-name...]
                                    serve connections to AI agents (MCP over stdio, read-only):
                                    the named ones, or with no names the ones with MCP on

  %[1]s -keys                       print every action with its keys
  %[1]s -version                    print the version

flags:
`

// version is set at release time: -ldflags "-X main.version=v1.0.0".
var version string

// appVersion is the release version, else the module version (go install
// …@v1.0.0), else "dev".
func appVersion() string {
	if version != "" {
		return version
	}
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		return bi.Main.Version
	}
	return "dev"
}

func main() {
	cfgPath := flag.String("config", config.DefaultPath(), "connections file")
	showVersion := flag.Bool("version", false, "print the version and exit")
	showKeys := flag.Bool("keys", false, "print every action with its keys (the format of "+config.KeysPath()+") and exit")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, usage, config.AppName)
		flag.PrintDefaults()
	}
	flag.Parse()
	if *showVersion {
		fmt.Println(config.AppName, appVersion())
		return
	}
	if *showKeys {
		keymap, warns := loadKeymap()
		for _, w := range warns {
			fmt.Fprintln(os.Stderr, "warning: keys.yaml:", w)
		}
		fmt.Print(config.KeysList(keymap))
		return
	}

	conns, err := config.Load(*cfgPath)
	notice := ""
	switch {
	case errors.Is(err, fs.ErrNotExist):
		notice = "no connections yet: add one (saved to " + *cfgPath + ")"
	case err != nil:
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}

	args := flag.Args()
	if len(args) > 0 && args[0] == "passwd" {
		if len(args) != 2 {
			flag.Usage()
			os.Exit(2)
		}
		if err := setPassword(args[1]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
		return
	}

	if len(args) > 0 && args[0] == "mcp" {
		if err := serveMCP(*cfgPath, conns, args[1:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
		return
	}

	keymap, warns := loadKeymap()
	if len(warns) > 0 && notice == "" {
		notice = "keys.yaml: " + warns[0]
	}
	opts := app.Options{Conns: conns, Notice: notice, Store: app.FileStore(*cfgPath), Keymap: keymap, KeyWarnings: warns,
		SaveKeys: func(cs []keys.Change) error { return config.SaveKeys(config.KeysPath(), cs) }}
	if len(args) > 0 {
		opts.InitialConn = args[0]
	}
	if _, err := tea.NewProgram(app.New(opts)).Run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

// loadKeymap returns the keys with the changes of the user's keys file, and
// what is wrong in that file.
func loadKeymap() (*keys.Map, []string) {
	cfg, warns := config.LoadKeys(config.KeysPath())
	m, more := app.DefaultKeymap().Apply(cfg)
	return m, append(warns, more...)
}

func setPassword(name string) error {
	fmt.Fprintf(os.Stderr, "password for %s: ", name)
	pw, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return err
	}
	if err := config.SetPassword(name, strings.TrimRight(string(pw), "\r\n")); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "Saved to the OS keyring.")
	return nil
}

// serveMCP exposes the connections named on the command line, or with no
// names the ones with MCP on. The config file is read again on every tool
// call, so changes made in the app apply without a restart.
func serveMCP(cfgPath string, conns []config.Connection, args []string) error {
	set := flag.NewFlagSet("mcp", flag.ExitOnError)
	timeout := set.Duration("timeout", mcpserver.DefaultTimeout, "time limit of one tool call (the statement is stopped on the server)")
	_ = set.Parse(args)
	for _, name := range set.Args() {
		if !slices.ContainsFunc(conns, func(c config.Connection) bool { return c.Name == name }) {
			return fmt.Errorf("unknown connection %q", name)
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	s := mcpserver.New(mcpserver.Options{Conns: mcpserver.FromFile(cfgPath, set.Args()), Timeout: *timeout, Version: appVersion()})
	return s.Run(ctx)
}
