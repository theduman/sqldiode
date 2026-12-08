# Security policy

sqldiode promises that it cannot change a database: not from the app and not through its MCP server, even when the database user could write. A way around that is a security bug, as is leaking a password or reading outside a connection's configured database through MCP.

## Reporting

Please report privately through GitHub: **Security → Report a vulnerability** on this repository. Do not open a public issue.

Include the sqldiode version (`sqldiode -version`), the MySQL server version, and the input that gets through (statement, filter, tool call). You will get an answer within a week.

## Supported versions

Security fixes go into the latest release.
