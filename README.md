![Auto SOCKS for GL.iNet travel routers](docs/assets/auto-socks.svg)

# Auto SOCKS for GL.iNet

Auto SOCKS is a GL.iNet admin panel app that automatically uses a SOCKS5 proxy when it can reach the internet. Set the port once and leave the server blank to try each new network’s IPv4 gateway. If the proxy disappears, the router returns to its usual routing rules.

[Download the OpenWrt package](https://github.com/yannelli/gl-inet-socks5/releases/latest) · [Installation](#how-do-i-install-auto-socks-on-a-slate-7) · [WireGuard or TCP?](#which-mode-should-i-use) · [Troubleshooting](#troubleshooting) · [Changelog](CHANGELOG.md)

**Example:** Your phone runs a SOCKS5 server on port `1080`. Connect the Slate 7 to the phone’s hotspot and Auto SOCKS tests the hotspot gateway on that port. Switch to hotel Wi-Fi and it tests the new gateway. If the hotel has no working proxy, your normal router settings apply. Connected devices need no proxy configuration.

## Which routers and proxies work?

| Requirement | First release |
| --- | --- |
| Router | GL.iNet Slate 7 (GL-BE3600), router mode |
| Firmware | GL.iNet 4.10.3, based on OpenWrt 23.05-SNAPSHOT with `opkg` and `fw4` |
| Package architecture | `aarch64_cortex-a53_neon-vfpv4` |
| Server | An existing SOCKS5 proxy with IPv4 and no authentication |
| Uplink | An active IPv4 route, such as Wi-Fi repeater, Ethernet or USB tethering |

**Preview status:** The dashboard renders with the 4.10.3 UI components. The router accepted the nftables rules in dry-run mode and ran the Lua validation checks. The full package still needs a live installation and an end-to-end test with a SOCKS5 server. Other models and stock OpenWrt are untested.

## How do I install Auto SOCKS on a Slate 7?

1. Download the `.ipk` and `SHA256SUMS` from the [same release](https://github.com/yannelli/gl-inet-socks5/releases/latest) into an empty directory.
2. From that directory on your computer, verify the package, copy it to the router, and install it. Replace `router.lan` with the router’s LAN address. On Linux, use `sha256sum -c SHA256SUMS` for the first command.

```sh
shasum -a 256 -c SHA256SUMS
ROUTER=router.lan
scp -O gl-sdk4-ui-autosocks_*.ipk "root@$ROUTER:/tmp/autosocks.ipk"
ssh "root@$ROUTER" 'opkg install /tmp/autosocks.ipk'
```

3. Reload the GL.iNet admin panel and open **Applications → Auto SOCKS**. The app starts disabled.
4. Enter the port. Leave **SOCKS5 server** blank for the gateway or enter a fixed IPv4 address. Select a mode and click **Test**. Testing uses the values on screen without saving or changing routes.
5. Turn on **Enable Auto SOCKS** and click **Apply**. Check the status and detected address at the top of the page.

<p align="center"><img src="docs/assets/settings.png" alt="GL.iNet Auto SOCKS settings showing automatic gateway detection, port 1080, WireGuard mode, Test and Apply" width="640"></p>

## Which mode should I use?

| Mode | What goes through SOCKS5 | What the proxy needs |
| --- | --- | --- |
| **WireGuard** (default) | The existing `wgclient2` tunnel. GL.iNet’s VPN rules decide which clients use it. | TCP `CONNECT` and working UDP `ASSOCIATE` |
| **TCP outside VPN** | New connections from `br-lan` to public IPv4 TCP destinations, plus standard DNS to the router or public resolvers | TCP `CONNECT` |

**WireGuard** requires an active `wgclient2` interface with one peer and an IPv4 endpoint. Auto SOCKS points that peer at a local UDP relay and checks HTTPS through the tunnel. It saves the original runtime endpoint for recovery. It does not rewrite your VPN profile.

**TCP outside VPN** sends those connections outside WireGuard, even for clients that normally use the VPN. DNS on port 53 goes to Cloudflare DNS over HTTPS through SOCKS5, so router-local names may stop resolving. Private destinations, Tailscale addresses, other UDP traffic (including QUIC), IPv6 and router-originated traffic keep their existing routes.

## How does automatic proxy detection work?

The service checks the active IPv4 route every four seconds while enabled. A change in gateway, interface, source address or settings ends the previous session. With a blank server, it tries only the gateway and port you specified. A fixed address takes precedence.

Auto SOCKS asks the proxy to resolve `connectivitycheck.gstatic.com` and fetch `/generate_204` over HTTPS. Only a valid TLS connection and HTTP `204` pass. A listening port or a captive portal redirect is insufficient. In gateway mode, any network’s gateway can qualify. Use a fixed address if the proxy runs on a separate device.

While active, it repeats the check about every 30 seconds. Three consecutive HTTPS failures restore normal routing. A lost UDP relay or failed WireGuard path check triggers immediate fallback once detected. Auto SOCKS retries automatically. Existing connections may need to reconnect.

## Troubleshooting

**Why does Test pass but WireGuard fails?** Test confirms HTTPS and checks whether the server accepts a UDP association. Some servers accept that request but cannot pass WireGuard packets. Applying the setting checks `https://1.1.1.1/cdn-cgi/trace` through `wgclient2` and verifies return traffic through the relay.

**Why is the app waiting?** Check that the router has an active IPv4 route and the proxy accepts connections from the router. A hotspot may listen only on the phone’s loopback address. If the uplink has no gateway, enter the server IPv4 address. GL.iNet Multi-WAN still controls which uplink is active.

**Where are settings and status stored?** Settings live in `/etc/config/autosocks`. The service writes status to `/var/run/autosocks.json`. Run `logread -e autosocks` on the router for service errors.

**How do I remove Auto SOCKS?** Turn it off, click **Apply**, then run `opkg remove gl-sdk4-ui-autosocks` on the router. Reload the dashboard.

## Build and test

Use Go 1.23 or later and Python 3.10 or later on macOS or Linux. The service uses the Go standard library. The view uses the Vue runtime supplied by GL.iNet.

```sh
go test -race -timeout 30s ./...
go vet ./...
python3 build.py
```

`build.py` cross-compiles a Linux ARM64 binary and packages the dashboard, authenticated Lua RPC, UCI defaults and procd service into an `.ipk`. See [the contributor guide](CONTRIBUTING.md) for hardware checks and the source layout.

Independent project by Ryan Yannelli. [MIT license](LICENSE) · [Report a security issue](SECURITY.md)
