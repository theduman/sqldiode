package config

import (
	"errors"
	"runtime"

	"github.com/zalando/go-keyring"
)

var keyringGet = keyring.Get // replaced in tests

// Password returns the stored password for a connection, or "" if none is
// stored (e.g. a local root user without a password).
//
// Linux without a Secret Service (servers, containers, WSL) has no keyring
// at all: that also counts as "no password", so passwordless connections
// still work; a server that needs a password reports it when connecting.
func Password(connName string) (string, error) {
	pw, err := keyringGet(AppName, connName)
	switch {
	case err == nil:
		return pw, nil
	case errors.Is(err, keyring.ErrNotFound), runtime.GOOS == "linux":
		return "", nil
	}
	return "", err
}

// SetPassword stores a password in the OS keyring.
func SetPassword(connName, pw string) error {
	return keyring.Set(AppName, connName, pw)
}

// DeletePassword removes a stored password; none stored is not an error.
func DeletePassword(connName string) error {
	err := keyring.Delete(AppName, connName)
	if errors.Is(err, keyring.ErrNotFound) {
		return nil
	}
	return err
}

// CopyPassword stores the password of oldName under newName too. With no
// password under oldName, newName ends up with none either.
func CopyPassword(oldName, newName string) error {
	pw, err := keyring.Get(AppName, oldName)
	if errors.Is(err, keyring.ErrNotFound) {
		return DeletePassword(newName)
	}
	if err != nil {
		return err
	}
	return keyring.Set(AppName, newName, pw)
}

// KeepPassword returns a function that puts the password stored for name
// back as it is now, or removes it if none is stored: a change made before
// a failed save can be undone.
func KeepPassword(name string) (restore func() error, err error) {
	pw, err := keyring.Get(AppName, name)
	switch {
	case errors.Is(err, keyring.ErrNotFound):
		return func() error { return DeletePassword(name) }, nil
	case err != nil:
		return nil, err
	}
	return func() error { return keyring.Set(AppName, name, pw) }, nil
}
