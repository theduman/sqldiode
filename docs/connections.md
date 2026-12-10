# Connections

Connections live in `~/.config/sqldiode/connections.yaml` (or `$XDG_CONFIG_HOME/sqldiode/`). Without the file sqldiode connects nowhere: it opens the new-connection form, and saving the form creates the file. Use `-config <file>` to read another file.

## The file

```yaml
connections:
  - name: local
    host: 127.0.0.1
    port: 3306
    user: reader
    database: shop          # optional: only this database
  - name: prod-replica
    host: db-replica.example.com
    user: readonly_user
    tls: verify
    caFile: ~/certs/rds-ca.pem
```

| Field | Required | Meaning |
|-------|----------|---------|
| `name` | yes | Name used in the app, on the command line and by MCP. Unique. |
| `host` | yes | Server host name or IP. |
| `port` | no | Default `3306`. |
| `user` | yes | MySQL user. A user with only `SELECT` is the strongest setup, but not required. |
| `database` | no | Limits the connection to one database: only its tables are listed, and through MCP queries cannot name another database. This is not an access control: views and functions can still read other databases (see [Security](security.md)). Empty: every database the user can see. |
| `tls` | no | `preferred` (default): encrypted when the server offers TLS, the certificate is not checked, like the `mysql` client. `verify`: the certificate and host name are checked; needs a certificate signed by a known CA (or `caFile`) that names the host. `verify-ca`: the certificate is checked against `caFile`, the host name is not (like `mysql --ssl-mode=VERIFY_CA`). `off`: no TLS. |
| `caFile` | for `verify-ca` | CA certificate (PEM). Required for `verify-ca`; optional for `verify`, e.g. for cloud databases with their own CA. |
| `mcp` | no | `true`: AI agents can read this connection through `sqldiode mcp`. Default `false`. |

## Passwords

```sh
sqldiode passwd prod-replica     # asks for the password and saves it to the OS keyring
```

In the connection form the password field saves to the keyring too; leaving it empty keeps the saved one. If you change the host, port or user, the saved password is not sent to the new target: type it again (empty means no password). The form says so. Saved passwords are stored by connection name, so two config files (`-config`) with a connection of the same name share one.

## Managing connections in the app

| Key | In the connection list (`␣c`) |
|-----|-------------------------------|
| `⏎` | Connect (or switch to it if already open) |
| `ctrl-a` | New connection |
| `ctrl-e` | Edit the selected connection |
| `ctrl-x` | Disconnect the selected connection |
| `ctrl-r` | Delete the selected connection: press it twice. Its saved password is removed from the keyring too. |

In the form, `⏎` on the *Database* field connects with the values typed so far and lists the databases to choose from. `ctrl-t` connects with the values typed so far without saving and shows the server version or the error. Saving rewrites the file (comments are not kept) and reconnects.

## Several connections at once

Every open connection is a root of the sidebar tree, with its databases and tables under it. The table finder (`␣␣`) searches the open connections, the active one first. `x` on a connection in the sidebar, or `ctrl-x` in the list, disconnects it and closes only its tabs.

## TLS and self-signed certificates

Many MySQL servers use the certificate MySQL generates on install (`MySQL_Server_…_Auto_Generated_Server_Certificate`). It is self-signed and does not name the host, so `verify` rejects it; the default `preferred` still encrypts the connection. Use `verify` when the server has a certificate from a CA you trust, for example a managed cloud database with `caFile` set to the provider's CA. With `preferred` the server's identity is not checked, so someone who can intercept the network could pose as the server.

To check a server that uses the auto-generated certificate, use `verify-ca` with the server's `ca.pem` (in the MySQL data directory, e.g. `/var/lib/mysql/ca.pem`) as `caFile`. The certificate must be signed by that CA; the host name is not checked, because the auto-generated certificate does not contain it.

```yaml
    tls: verify-ca
    caFile: ~/certs/prod-mysql-ca.pem
```

## Status badges

The title bar shows how the connection is protected: `TLS ✓` when the certificate was checked (`verify`, `verify-ca`), a yellow `TLS (unverified)` for an encrypted connection to a remote server whose certificate was not checked (`preferred`: anyone in between could have answered), and `⚠ no TLS` for an unencrypted one. It also warns about a user that has write privileges (`⚠ RW user`). The app stays read-only either way; that badge tells you that the protection comes from sqldiode, not from the user's privileges.
