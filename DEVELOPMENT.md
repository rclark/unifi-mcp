# Development

Run `mise install` once in the repository.

## Tasks

| Task | What it does |
|---|---|
| `mise run build` | Builds `dist/unifi-mcp` |
| `mise run test` | Runs all tests with the race detector |
| `mise run lint` | Checks formatting and runs `go vet` |
| `mise run install` | Lints, tests and installs to `~/go/bin` |
| `mise run specs <network> <protect>` | Replaces the API specs with the given versions |
| `mise run clean` | Removes `dist/` |

## Tests

`mise run test` runs every test except the Keychain round trip. The Keychain test creates and deletes a temporary item in your login keychain. It runs only when you opt in:

```bash
UNIFI_MCP_KEYCHAIN_TEST=1 go test ./internal/keychain
```

## Updating the API specs

`unifi_get_info` and `unifi_protect_get_info` report the console's versions. Download the matching specs after each console update. Then run the tests:

```bash
mise run specs 11.1.61 7.4.114
mise run test
```

The catalog test fails when a spec adds or removes an operation. Give each new operation a tool name in `internal/server/catalog.go`. An operation without a tool goes in `excluded` with a reason. No new write operation reaches users without this review.

Update the versions in the README's feature list to match.
