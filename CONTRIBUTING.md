# Contributing

Thanks for helping. sqldiode is a read-only MySQL browser, and keeping it unable to change a database matters more than any feature.

1. Open an issue first for anything larger than a small fix, so we can agree on the approach.
2. Read [AGENTS.md](AGENTS.md): layout, the read-only rules, how to run the tests with a local MySQL in Docker.
3. Keep each pull request to one topic, with tests. Run `go vet ./...`, `go test -race ./...`, `gofmt -l .` and `staticcheck ./...` before pushing; CI runs the same.
4. Update `README.md` and `CHANGELOG.md` for user-visible changes.

Security problems (especially any way to write through sqldiode) go through [SECURITY.md](SECURITY.md), not public issues.
