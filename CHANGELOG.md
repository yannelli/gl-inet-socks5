# Changelog

## 0.2.0 (2026-12-16)

- Find Auto SOCKS in the GL.iNet **VPN** menu directly after VPN Client.
- Select Tailscale for TCP-only proxies, or WireGuard + Tailscale when the proxy also supports UDP. Tailscale uses DERP relays while the mode is active.
- Install and upgrade from the signed `opkg` feed or download the ARM64 package.
- Document what the proxy check tells you about phone hotspots and carrier tethering restrictions.

## 0.1.0 (2026-12-16)

First preview for the GL.iNet Slate 7 (GL-BE3600), firmware 4.10.3.

- Configure a SOCKS5 port and optional server address in Applications → Auto SOCKS.
- Test a server before applying settings. A blank address follows the active IPv4 gateway.
- Relay an existing `wgclient2` WireGuard tunnel through SOCKS5 UDP, or opt into IPv4 TCP and DNS forwarding outside the VPN.
- Restore normal routing when the proxy fails, the uplink changes, or Auto SOCKS stops.

The release includes the ARM64 `.ipk` and SHA-256 checksum. Live installation and end-to-end forwarding on the router still need validation.
