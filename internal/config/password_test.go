package config

import (
	"errors"
	"runtime"
	"testing"

	"github.com/zalando/go-keyring"
)

func TestPasswordWithoutKeyring(t *testing.T) {
	defer func(f func(string, string) (string, error)) { keyringGet = f }(keyringGet)

	keyringGet = func(string, string) (string, error) { return "", keyring.ErrNotFound }
	if pw, err := Password("x"); pw != "" || err != nil {
		t.Fatalf("not found: %q %v", pw, err)
	}

	keyringGet = func(string, string) (string, error) { return "", errors.New("no Secret Service") }
	pw, err := Password("x")
	switch {
	case runtime.GOOS == "linux" && (pw != "" || err != nil):
		t.Fatalf("linux without a keyring must mean no password: %q %v", pw, err)
	case runtime.GOOS != "linux" && err == nil:
		t.Fatal("a keyring error must be reported on this platform")
	}

	keyringGet = func(string, string) (string, error) { return "s3cret", nil }
	if pw, err := Password("x"); pw != "s3cret" || err != nil {
		t.Fatalf("stored: %q %v", pw, err)
	}
}
