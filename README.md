# unifi-mcp

An MCP server, written in Go, for the **UniFi Network** and **UniFi Protect** Integration APIs on your UniFi console. It runs over stdio and talks to the console directly on your LAN.

Ubiquiti publishes an OpenAPI spec for each release. The server generates its tools from those specs. The embedded specs are UniFi Network 11.1.61 and UniFi Protect 7.4.114. Together they give 161 tools. The tools cover every operation in both APIs except three.

It authenticates with an API key; no username or password is needed. The server is **read-only by default**.

## Quick start

```bash
mise install            # Go, pinned in mise.toml
mise run install        # lint, test, then install to ~/go/bin
unifi-mcp setup
claude mcp add -s user unifi -- ~/go/bin/unifi-mcp
```

`go install -trimpath github.com/rclark/unifi-mcp@latest` installs the server without mise. That build needs Go 1.27 and the Xcode Command Line Tools.

`setup` asks a few questions and saves the answers:

1. **Console address.** It suggests your default gateway, which is usually the UniFi console.
2. **Certificate.** UniFi consoles use self-signed certificates. Setup shows the certificate's details and SHA-256 fingerprint, and pins it if you accept. Later connections fail if the certificate changes.
3. **API key.** Create one in UniFi Network under *Settings → Control Plane → Integrations* (Network 9.0 or later). Setup tests the key against the console before saving it to your login keychain. If the console rejects the key, nothing is saved.
4. **Default site,** if the console has more than one.
5. **UniFi Protect.** Setup checks whether the same key reaches Protect. If it does, setup turns on the Protect tools.
6. **Write access.** Off unless you turn it on.

Run `unifi-mcp setup` again whenever you want to change an answer. Your current values are offered as defaults.

## Configuration

Settings live in `~/Library/Application Support/unifi-mcp/config.json` (`unifi-mcp config path` prints the exact path). Use `--config` or `UNIFI_CONFIG` to choose a different file. API keys are never written there.

```bash
unifi-mcp config show                    # every setting and where it comes from
unifi-mcp config set host 10.0.20.1      # change one
unifi-mcp config unset site              # remove one
```

| Setting | Env var override | Purpose |
|---|---|---|
| `host` | `UNIFI_HOST` | Console address, e.g. `https://10.0.20.1`. |
| `tls_fingerprint` | `UNIFI_TLS_FINGERPRINT` | Pinned SHA-256 fingerprint of the console's certificate. |
| `insecure_skip_verify` | `UNIFI_INSECURE_SKIP_VERIFY` | `true` turns off TLS verification. Prefer the fingerprint. |
| `site` | `UNIFI_SITE` | Default site: an ID, an internal reference (`default`) or a name. Optional when the console has one site. |
| `network_base_path` | `UNIFI_NETWORK_BASE_PATH` | API path on the console. Defaults to `/proxy/network/integration`. Setup switches it to `/integration` automatically for a self-hosted Network Application. |
| `protect` | `UNIFI_PROTECT` | `true` registers the UniFi Protect tools. They call `/proxy/protect/integration` with the same key and certificate pin. |
| `allow_writes` | `UNIFI_ALLOW_WRITES` | `true` registers the tools that change state. |

A `UNIFI_*` environment variable, for example one set in an MCP config, overrides the file for that process only. Overrides go through the same checks as `config set` and are never written to the file. Viper reads and writes the file itself and never sees the environment. Each save writes all seven settings, and an unset one is saved as an empty value. Other variables:

| Variable | Purpose |
|---|---|
| `UNIFI_API_KEY` | API key. The server uses it instead of the Keychain. |
| `UNIFI_CONFIG` | Use a different settings file. |
| `UNIFI_KEYCHAIN_SERVICE` | Keychain service name for the stored key. Defaults to `unifi-mcp`. |

### The API key in the macOS Keychain

`setup` stores the key for you. You can also manage it directly:

```bash
unifi-mcp keychain set      # paste the key; input is hidden
unifi-mcp keychain check    # confirm this binary can read it
unifi-mcp keychain delete
```

The key is stored as a generic password under service `unifi-mcp`, account `api-key`.

How it's protected:

- The program saves and reads the key itself through Apple's Security framework. The item's access list trusts only this binary, so any other program that asks for it gets a macOS prompt you can deny. To confirm, open the "unifi-mcp API key" item in Keychain Access and look at the Access Control tab.
- Don't use `UNIFI_API_KEY=$(security find-generic-password …)` in a wrapper. That makes `/usr/bin/security` the trusted reader, and any program can run it.
- **After every rebuild or `go install`**, macOS treats the binary as a different app and asks once before releasing the key. MCP clients start the server in the background, so approve it from a terminal first: run `unifi-mcp keychain check` and click **Always Allow**. A binary that was swapped or modified can't read the key without that prompt.
- It doesn't protect against processes running as root, or anything you approve in the prompt.

Keychain support needs macOS and a cgo build, which is the default when the Xcode Command Line Tools are installed. On other platforms, use the environment variables.

### MCP clients

Claude Code, for every project:

```bash
claude mcp add -s user unifi -- ~/go/bin/unifi-mcp
```

Claude Desktop chats and other clients:

```json
{
  "mcpServers": {
    "unifi": {
      "command": "/Users/you/go/bin/unifi-mcp"
    }
  }
}
```

No `env` block is needed after `setup`. Add one only to override a setting.

## Tools

Each operation in the embedded specs becomes one tool. Network tools start with `unifi_` and Protect tools start with `unifi_protect_`. A catalog in `internal/server/catalog.go` names every tool.

| Area | Read tools | Write tools |
|---|---|---|
| Network sites, devices and clients | sites, pending devices, device tags, devices, device statistics and clients | adopt, remove and restart devices, power-cycle a PoE port, authorize and unauthorize guests |
| Network configuration | networks and their references, Wi-Fi broadcasts, firewall zones and policies, ACL rules, DNS policies, traffic matching lists, WANs, VPN servers, site-to-site tunnels, RADIUS profiles, LAGs, MC-LAG domains and switch stacks | create, update and delete networks, Wi-Fi broadcasts, firewall zones and policies, ACL rules, DNS policies and traffic matching lists, plus firewall and ACL ordering |
| Network hotspot | vouchers and guests | create and delete vouchers, end guest access, issue and revoke personal Wi-Fi passwords |
| Protect devices | cameras, lights, sensors, chimes, viewers, live views, bridges, link stations, speakers, sirens, relays, alarm hubs and fobs, plus camera snapshots and RTSPS streams | update each device, create live views, create and delete RTSPS streams, move PTZ cameras, send POS transactions |
| Protect alarms | arm profiles and external arm profiles | manage arm profiles, arm and disarm, play and stop sirens, trigger relay and alarm hub outputs, send alarm webhooks |
| Protect events | watch events, device changes and model updates | none |
| Protect users | users and identity users | none |
| Protect console | application info, NVR and file lists | none |

Tool inputs follow the spec:

- Path and query parameters are top-level arguments in snake_case, such as `device_id` or `acl_rule_id`.
- `site` accepts a site ID, an internal reference such as `default`, or a name. It is optional when the console has one site or a default site is set.
- A request body goes in `body`. It uses the API's own field names.
- A body schema up to 4 KB appears in the tool definition. Larger body schemas come from `unifi_get_request_schema`. Firewall policies and Wi-Fi broadcasts have large schemas.
- List tools take `offset`, `limit` and `filter`. A filter looks like `name.eq('Office')` or `access.type.eq('GUEST')`. Each list tool names its filterable properties.
- The server checks every call against the tool's JSON Schema before it contacts the console.

Every tool returns UniFi's JSON response unchanged. An empty response returns `{"ok":true}`. `unifi_protect_get_camera_snapshot` returns a JPEG image.

The watch tools open Protect's WebSocket subscriptions. They listen for `seconds`. `seconds` defaults to 10. Its maximum is 60. They return up to `max_messages` messages as a JSON array.

Three Protect operations have no tool:

- Camera talkback streams live audio, which a tool call cannot carry.
- File upload takes a multipart binary file.
- Disabling a camera's microphone permanently cannot be undone.

## Safety

- With `allow_writes` off, the write tools are not registered at all. Every GET operation and the watch tools are read tools.
- Write tools carry MCP annotations. The server marks updates, deletes, device actions, alarms and sirens as destructive. Clients ask before each destructive call.
- Redirects are never followed, so the API key can't be forwarded to another host.
- The key is sent only in the `X-API-Key` header. It never appears in URLs or error messages.

## Command line

The CLI is built on [cobra](https://github.com/spf13/cobra), and settings are loaded with [viper](https://github.com/spf13/viper). The `setup` prompts use [huh](https://github.com/charmbracelet/huh).

```bash
unifi-mcp --help                 # all commands; add --help to any command for details
unifi-mcp --version
unifi-mcp completion zsh > "${fpath[1]}/_unifi-mcp"   # shell completion (also bash, fish, powershell)
```

Completion covers command names and the setting names for `config set` and `config unset`.

Viper owns the settings file: `setup`, `config set` and `config unset` all save through it. It never binds environment variables, so an override or an API key can't end up in the file. The file is read strictly: an unknown key, such as an `api_key` someone added by hand, is an error.

## Development

Code layout:

| Path | What's there |
|---|---|
| `main.go` | Entry point; calls `cmd.Execute` |
| `cmd/` | The command line. One `cobra.Command` per file (`root.go` serves MCP, plus `setup.go`, `config*.go`, `keychain*.go`). `settings.go` reads and writes the settings file with viper and applies env overrides; `prompt.go` reads hidden input. |
| `internal/config/` | The settings themselves: each one's name, env override, default and validation. No I/O. |
| `internal/unifi/` | HTTP and WebSocket client for the Integration APIs, plus console helpers (base URL, certificate inspection and pinning) |
| `internal/server/` | The MCP tools. `server.New(network, protect, Options)` takes ready UniFi clients and knows nothing about files, env or the Keychain. A nil Protect client leaves out the Protect tools. |
| `internal/server/specs/` | The embedded OpenAPI specs. Each file is named `<app>-<version>.json`. |
| `internal/server/openapi.go` | Loads each spec with [libopenapi](https://github.com/pb33f/libopenapi). Converts its schemas to plain JSON Schema. Expands discriminators into `oneOf` variants. |
| `internal/server/catalog.go` | Names a tool for every spec operation. Gives the reason for each operation without a tool. |
| `internal/server/tools.go` | Builds tool definitions from the catalog. Runs tool calls. |
| `internal/keychain/` | macOS Keychain access through the Security framework |

Dependencies point one way: `cmd` uses everything, `server` and `config` use only `unifi`.

Go 1.27.1 is pinned in `mise.toml`.

| Task | What it does |
|---|---|
| `mise run build` | Builds `dist/unifi-mcp` |
| `mise run test` | Runs all tests with the race detector |
| `mise run lint` | Checks `gofmt` and runs `go vet` |
| `mise run install` | Lints, tests, and installs to `~/go/bin` |
| `mise run specs <network> <protect>` | Replaces the embedded specs with the given versions |
| `mise run clean` | Removes `dist/` |

### Updating the API specs

After a console update, check the versions with `unifi_get_info` and `unifi_protect_get_info`. Then download the matching specs:

```bash
mise run specs 11.1.61 7.4.114
mise run test
```

The catalog test fails when a spec adds or removes an operation. Add each new operation to the catalog with a tool name, or to `excluded` with a reason. New write operations never appear without this review.

Builds use `-trimpath` and are reproducible. After each `mise run install`, macOS asks once before the new build can read the Keychain key.

## Tests

```bash
mise run test
```

The tests run the tools end to end through an in-memory MCP session against a fake UniFi server. They also convert both embedded specs. They check every generated tool definition. The Keychain round-trip test creates and deletes a temporary login keychain item, so it only runs if you opt in:

```bash
UNIFI_MCP_KEYCHAIN_TEST=1 go test ./internal/keychain
```
