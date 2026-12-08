package testdb

import (
	"os"
	"strings"
	"testing"
)

// TestDemoDB creates or drops apptest_demo for manual/tmux e2e runs:
//
//	SQLDIODE_DEMO=create go test ./internal/testdb -run TestDemoDB
//	SQLDIODE_DEMO=drop   go test ./internal/testdb -run TestDemoDB
func TestDemoDB(t *testing.T) {
	action := os.Getenv("SQLDIODE_DEMO")
	if action == "" {
		t.Skip("SQLDIODE_DEMO is not set")
	}
	e := New(t) // throw-away env just to get an admin connection
	switch action {
	case "create":
		e.Exec(t, "DROP DATABASE IF EXISTS apptest_demo")
		e.Exec(t, "CREATE DATABASE apptest_demo")
		e.Exec(t, strings.ReplaceAll(seedSQL, "{db}", "apptest_demo"))
		demo := &Env{Schema: "apptest_demo", admin: e.admin}
		demo.SeedBig(t, 1_000_000)
	case "drop":
		e.Exec(t, "DROP DATABASE IF EXISTS apptest_demo")
	}
}
