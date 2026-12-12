# unifi-mcp

An MCP server for the **UniFi Network** and **UniFi Protect** APIs on your UniFi console. It talks to the console directly on your LAN.

## Features

- Every operation in the UniFi Network 11.1.61 and UniFi Protect 7.4.114 Integration APIs is a tool. The only exceptions are three Protect operations: camera talkback, file upload and permanently disabling a camera's microphone.
- The server is read-only by default. Tools that change state appear only after you turn on write access.
- The server marks tools that update, delete, restart devices or trigger alarms as destructive. MCP clients ask before each destructive call.
- The camera snapshot tool returns an image.
- Watch tools listen to live Protect events for a few seconds.
- Tools accept a site by name.
- List tools take filters such as `name.eq('Office')`.
- The API key lives in your macOS Keychain. Only this program can read it without asking you.
- Setup pins a self-signed console certificate by its fingerprint.

## Setup

You need macOS with the Xcode Command Line Tools.

1. Install mise by following [Installing mise](https://mise.jdx.dev/installing-mise.html).
2. Install `unifi-mcp` to `~/go/bin`. The rest of this README assumes `~/go/bin` is on your PATH.
   ```bash
   git clone https://github.com/rclark/unifi-mcp
   cd unifi-mcp
   mise install
   mise run install
   ```
3. Create an API key in UniFi Network under *Settings → Control Plane → Integrations*.
4. Run setup:
   ```bash
   unifi-mcp setup
   ```
   Setup asks for the console address. It shows the console's certificate when your Mac does not trust it. It tests the API key before saving it to your Keychain. It asks for a default site when the console has more than one. It turns on the UniFi Protect tools when the key reaches Protect. Last, it asks whether to turn on write access.
5. Add the server to Claude Code:
   ```bash
   claude mcp add -s user unifi -- ~/go/bin/unifi-mcp
   ```
   Configure other MCP clients to start `~/go/bin/unifi-mcp` with no arguments:
   ```json
   {
     "mcpServers": {
       "unifi": { "command": "/Users/you/go/bin/unifi-mcp" }
     }
   }
   ```

Run `unifi-mcp setup` again to change any answer. Each question starts with your current value.

## The API key in the macOS Keychain

Setup stores the key for you. You can also manage it directly:

```bash
unifi-mcp keychain set      # paste the key. Input is hidden.
unifi-mcp keychain check    # confirm this binary can read the key
unifi-mcp keychain delete
```

- The Keychain item trusts only the `unifi-mcp` binary. Any other program that asks for the key gets a macOS prompt you can deny. Keychain Access lists the trusted programs on the Access Control tab of the "unifi-mcp API key" item.
- macOS treats every new build as a different program. Run `unifi-mcp keychain check` in a terminal after each reinstall, then click **Always Allow**. MCP clients start the server in the background. You would not see the prompt there.
- Do not pass the key through a wrapper such as `UNIFI_API_KEY=$(security find-generic-password …)`. That wrapper makes `/usr/bin/security` the trusted reader. Any program can run `/usr/bin/security`.
- The Keychain does not protect the key from processes running as root. It also does not protect the key from any program you approve in the prompt.
