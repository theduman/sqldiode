# Install

sqldiode is a single binary. It runs on macOS, Linux and Windows (amd64 and arm64).

## Prebuilt binary

Download the archive for your platform from the [releases page](https://github.com/theduman/sqldiode/releases), unpack it and put `sqldiode` on your `PATH`:

```sh
tar xzf sqldiode_1.0.0_darwin_arm64.tar.gz
mv sqldiode /usr/local/bin/
sqldiode -version
```

Each release has a `checksums.txt` to verify the download.

## Homebrew

```sh
brew install theduman/tap/sqldiode
```

`brew upgrade` installs new releases. The binaries are not signed by Apple, so the install clears macOS's quarantine flag on `sqldiode`; otherwise macOS refuses to open it.

## From source

Needs Go 1.26 or newer. The patched Go toolchain pinned in `go.mod` is downloaded automatically.

```sh
go install github.com/theduman/sqldiode/cmd/sqldiode@latest
```

or from a clone:

```sh
git clone https://github.com/theduman/sqldiode && cd sqldiode
go build -o ~/go/bin/sqldiode ./cmd/sqldiode
```

## Where passwords are kept

Passwords are never written to the connections file. They go to the OS keyring:

| Platform | Keyring |
|----------|---------|
| macOS | Keychain |
| Linux | Secret Service (GNOME Keyring, KWallet) |
| Windows | Credential Manager |

On a Linux machine without a Secret Service (servers, containers, WSL), connections without a password still work; a password cannot be saved there.

## Requirements

- MySQL 8.0 or newer (older servers are refused).
- A terminal with 256 colors or true color and mouse support (iTerm2, Ghostty, WezTerm, Kitty, Windows Terminal, GNOME Terminal …).
