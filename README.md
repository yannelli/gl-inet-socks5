![Auto SOCKS for GL.iNet travel routers](docs/assets/auto-socks.svg)

# Auto SOCKS for GL.iNet

Auto SOCKS lets a GL.iNet travel router use a SOCKS5 proxy on a phone hotspot or USB tethering connection. Set the port once. The router tests the proxy at each new network’s IPv4 gateway and uses it only if it can reach the internet. If the proxy disappears, the router returns to its usual routing rules.

[Download the OpenWrt package](https://github.com/yannelli/gl-inet-socks5/releases/latest) · [Add the opkg feed](#how-do-i-install-auto-socks-on-a-slate-7) · [VPN modes](#which-mode-should-i-use) · [Troubleshooting](#troubleshooting) · [Changelog](CHANGELOG.md)

## Can a SOCKS5 proxy bypass carrier hotspot blocks?

Sometimes. If the phone has mobile data and the router can reach a SOCKS5 server on the phone, the proxy may work even when ordinary tethered traffic cannot reach the internet. Auto SOCKS cannot turn on a disabled hotspot, restore mobile data, or guarantee that a carrier won’t count or throttle hotspot traffic.

**How do I check my connection?** Start a SOCKS5 server on the phone that accepts connections from the router. Connect the Slate 7 to the hotspot, enter the server port (for example, `1080`), leave the address blank for the gateway, and select **Test**. A pass confirms that the proxy can reach the test site. It says nothing about billing or data caps.

**What happens when I switch to hotel Wi-Fi?** The router tests the new gateway on the same port. If it finds no working proxy, your usual routing rules apply. Devices connected to the Slate 7 need no proxy configuration.

## Which routers and proxies work?

| Requirement | Supported target |
| --- | --- |
| Router | GL.iNet Slate 7 (GL-BE3600), router mode |
| Firmware | GL.iNet 4.10.3, based on OpenWrt 23.05-SNAPSHOT with `opkg` and `fw4` |
| Package architecture | `aarch64_cortex-a53_neon-vfpv4` |
| Server | An existing SOCKS5 proxy with IPv4 and no authentication |
| VPN clients | Tailscale 1.92.5 on the router or a single-peer WireGuard `wgclient2` tunnel |
| Uplink | An active IPv4 route, such as Wi-Fi repeater, Ethernet or USB tethering |

**Preview status:** The dashboard renders with the 4.10.3 UI components. The router accepted the nftables rules in dry-run mode and ran the Lua validation checks. The full package still needs a live installation and an end-to-end test with a SOCKS5 server. Other models and stock OpenWrt are untested.

## How do I install Auto SOCKS on a Slate 7?

### Add the signed opkg feed

SSH into the router as root and run this once. It verifies the [public key](docs/autosocks.pub), adds the [GitHub package source](https://github.com/yannelli/gl-inet-socks5/tree/opkg) to `/etc/opkg/autosocks.conf`, and installs Auto SOCKS.

```sh
(
  set -eu
  feed=https://raw.githubusercontent.com/yannelli/gl-inet-socks5/opkg
  key=$(mktemp)
  trap 'rm -f "$key"' EXIT
  curl -fsSL "$feed/autosocks.pub" -o "$key"
  echo "128a7665b3c963a44c3b7875d0d15f944bc2f11e6c2c7bc6c9e8a3e250de2dc8  $key" | sha256sum -c -
  opkg-key add "$key"
  printf 'src/gz autosocks %s\n' "$feed" > /etc/opkg/autosocks.conf
  opkg update
  opkg install gl-sdk4-ui-autosocks
)
```

For later upgrades, run `opkg update && opkg upgrade gl-sdk4-ui-autosocks`. The feed also makes the package available to package managers that read the router’s opkg sources.

### Install a single release without adding a feed

1. Download the `.ipk` and `SHA256SUMS` from the [same release](https://github.com/yannelli/gl-inet-socks5/releases/latest) into an empty directory.
2. From that directory on your computer, verify the package, copy it to the router, and install it. Replace `router.lan` with the router’s LAN address. On Linux, use `sha256sum -c SHA256SUMS` for the first command.

```sh
shasum -a 256 -c SHA256SUMS
ROUTER=router.lan
scp -O gl-sdk4-ui-autosocks_*.ipk "root@$ROUTER:/tmp/autosocks.ipk"
ssh "root@$ROUTER" 'opkg install /tmp/autosocks.ipk'
```

### Configure the router

1. Reload the GL.iNet admin panel and open **VPN → Auto SOCKS**. The app starts disabled. In v0.1.0, look under **Applications**.
2. Enter the port. Leave **SOCKS5 server** blank for the gateway or enter a fixed IPv4 address. Select a mode and click **Test**. Testing uses the values on screen without saving or changing routes.
3. Turn on **Enable Auto SOCKS** and click **Apply**. Check the status and detected address at the top of the page.

<p align="center"><img src="docs/assets/settings.png" alt="GL.iNet Auto SOCKS settings showing automatic gateway detection, port 1080, Tailscale mode, Test and Apply" width="640"></p>

## Which mode should I use?

| Mode | What goes through SOCKS5 | What the proxy needs |
| --- | --- | --- |
| **WireGuard** (default) | The existing `wgclient2` tunnel. GL.iNet’s VPN rules decide which clients use it. | TCP `CONNECT` and working UDP `ASSOCIATE` |
| **Tailscale** | The router’s Tailscale IPv4 TCP connections, including DERP relays | TCP `CONNECT` |
| **WireGuard + Tailscale** | Both VPN transports through the same SOCKS5 server | TCP `CONNECT` and working UDP `ASSOCIATE` |
| **TCP outside VPN** | New connections from `br-lan` to public IPv4 TCP destinations, plus standard DNS to the router or public resolvers | TCP `CONNECT` |

**WireGuard** requires an active `wgclient2` interface with one peer and an IPv4 endpoint. Auto SOCKS points that peer at a local UDP relay and checks HTTPS through the tunnel. It saves the original runtime endpoint for recovery. It does not rewrite your VPN profile.

**TCP outside VPN** sends those connections outside WireGuard, even for clients that normally use the VPN. DNS on port 53 goes to Cloudflare DNS over HTTPS through SOCKS5, so router-local names may stop resolving. Private destinations, Tailscale addresses, other UDP traffic (including QUIC), IPv6 and router-originated traffic keep their existing routes.

## Can I use Tailscale through a TCP-only SOCKS5 proxy?

Yes. Sign in to Tailscale on the router, then choose **Tailscale** under **VPN → Auto SOCKS**. The app redirects Tailscale’s marked IPv4 TCP connections and blocks its direct UDP and external IPv6 transport while active. This makes Tailscale use [encrypted DERP relays](https://tailscale.com/kb/1257/connection-types) instead of direct peer connections. Relaying can increase latency.

**Active** confirms a Tailscale TCP connection through SOCKS5. To verify an actual peer connection, run `tailscale ping <peer>` on the router and look for `via DERP`. The app doesn’t select an exit node or change VPN settings on individual devices.

Use **WireGuard + Tailscale** if both clients are running and the proxy supports UDP. Both return to normal routing if the WireGuard check fails or Tailscale can’t open a proxied TCP connection for 90 seconds. Other VPN clients, including OpenVPN, are outside these modes.

## How does automatic proxy detection work?

The service checks the active IPv4 route every four seconds while enabled. A change in gateway, interface, source address or settings ends the previous session. With a blank server, it tries only the gateway and port you specified. A fixed address takes precedence.

Auto SOCKS asks the proxy to resolve `connectivitycheck.gstatic.com` and fetch `/generate_204` over HTTPS. Only a valid TLS connection and HTTP `204` pass. A listening port or a captive portal redirect is insufficient. In gateway mode, any network’s gateway can qualify. Use a fixed address if the proxy runs on a separate device.

While active, it repeats the check about every 30 seconds. Three consecutive HTTPS failures restore normal routing. A lost UDP relay or failed WireGuard path check triggers immediate fallback once detected. Auto SOCKS retries automatically. Existing connections may need to reconnect.

## Troubleshooting

**Why does Test pass but WireGuard fails?** Test confirms HTTPS and checks whether the server accepts a UDP association. Some servers accept that request but cannot pass WireGuard packets. Applying the setting checks `https://1.1.1.1/cdn-cgi/trace` through `wgclient2` and verifies return traffic through the relay.

**Why is the app waiting?** Check that the router has an active IPv4 route and the proxy accepts connections from the router. A hotspot may listen only on the phone’s loopback address. If the uplink has no gateway, enter the server IPv4 address. GL.iNet Multi-WAN still controls which uplink is active.

**Where are settings and status stored?** Settings live in `/etc/config/autosocks`. The service writes status to `/var/run/autosocks.json`. Run `logread -e autosocks` on the router for service errors.

**How do I remove Auto SOCKS?** Turn it off, click **Apply**, then run `opkg remove gl-sdk4-ui-autosocks` on the router. Reload the dashboard. To remove the feed too, remove `/etc/opkg/autosocks.conf` and its key `/etc/opkg/keys/e2ab4325f9f0d0ae`.

## Build and test

Use Go 1.23 or later and Python 3.10 or later on macOS or Linux. The service uses the Go standard library. The view uses the Vue runtime supplied by GL.iNet.

```sh
go test -race -timeout 30s ./...
go vet ./...
python3 build.py
```

`build.py` cross-compiles a Linux ARM64 binary and packages the dashboard, authenticated Lua RPC, UCI defaults and procd service into an `.ipk`. See [the contributor guide](CONTRIBUTING.md) for hardware checks and the source layout.

Independent project by Ryan Yannelli. [MIT license](LICENSE) · [Report a security issue](SECURITY.md)
