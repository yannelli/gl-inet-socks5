# Contributing to Auto SOCKS

For a router compatibility report, include the model, firmware, `opkg print-architecture` output, mode, and whether the proxy supports UDP. Use example addresses and omit credentials and VPN keys. For a security issue, see [SECURITY.md](SECURITY.md).

## Source layout

| Files | Responsibility |
| --- | --- |
| `view.js`, `menu.json`, `en.json` | GL.iNet VPN view and menu |
| `rpc.lua` | Validate settings, save UCI values, test a draft and read status |
| `autosocks.config`, `autosocks.init` | Disabled defaults and OpenWrt procd startup |
| `main.go`, `socks.go` | Detect the uplink, probe HTTPS, manage failover and speak SOCKS5 |
| `wireguard.go` | Forward WireGuard datagrams and restore the peer endpoint |
| `tailscale.go`, `tailscale_linux.go` | Check Tailscale readiness, relay marked TCP connections and manage `inet auto_socks_ts` |
| `tcp.go`, `tcp_linux.go` | Forward TCP and DNS and manage the `ip auto_socks` nftables table |
| `build.py` | Build the ARM64 package and its install and removal scripts |
| `tools/feed.go` | [Sign the package index](docs/feed.md) for opkg |

## Before a pull request

Run `sh check.sh` with Go, Python 3, Node.js and the Lua compiler (`luac`) installed. This checks formatting, runs Go vet for the host and router, runs the race tests, checks the dashboard and startup scripts, and builds the package. Include a phone and desktop screenshot for visible changes.

## Hardware checks

Use a test router with a separate LAN management connection. Record the starting VPN endpoint and firewall tables for comparison. Never publish those values.

1. Install the package and confirm that the app opens disabled under VPN. Test a closed port and a working server without applying. Neither test should change routing.
2. Enable gateway detection. Move between a hotspot with a proxy and an uplink without one. Check the displayed endpoint, client connectivity and automatic fallback.
3. For WireGuard, confirm traffic crosses the UDP relay, then interrupt the relay. Compare the restored endpoint with the original. Repeat after the VPN selects a different endpoint; the app must preserve the newer endpoint.
4. For TCP mode, verify the client’s public IPv4 address and DNS resolution. Check LAN management access, private destinations and UDP separately.
5. For Tailscale mode, confirm `tailscale ping <peer>` reports a DERP relay and the proxy sees the TCP connection. Test combined mode with both clients active. Interrupt the relay and confirm fallback.
6. Disable the app and remove it. Confirm the `ip auto_socks` and `inet auto_socks_ts` tables are gone and WireGuard no longer points to the local relay.
