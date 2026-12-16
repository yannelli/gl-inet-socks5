package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"sync"
)

const resetTailscale = "add table inet auto_socks_ts\ndelete table inet auto_socks_ts\n"

// Tailscale marks its own transport sockets with 0x80000. Its forwarded
// subnet traffic uses 0x40000 and must never enter the SOCKS listener.
const tailscaleRules = resetTailscale + `table inet auto_socks_ts {
	chain select_ts {
		type nat hook output priority -105; policy accept;
		meta mark & 0xff0000 != 0x80000 return
		oifname "lo" return
		meta nfproto ipv4 meta l4proto tcp redirect to :%d
	}
	chain relay_only {
		type filter hook output priority -95; policy accept;
		meta mark & 0xff0000 != 0x80000 return
		oifname "lo" return
		ct status dnat return
		meta l4proto tcp reject with tcp reset
		meta l4proto udp drop
	}
}
`

func clearTailscale() {
	if err := runNFT(resetTailscale); err != nil {
		log.Print(err)
	}
}

func startTailscale(ctx context.Context, proxy string) (*tailscaleRelay, error) {
	ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		return nil, err
	}
	if err = runNFT(fmt.Sprintf(tailscaleRules, ln.Addr().(*net.TCPAddr).Port)); err != nil {
		ln.Close()
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	t := &tailscaleRelay{stop: sync.OnceFunc(func() {
		clearTailscale()
		cancel()
		ln.Close()
	})}
	go func() {
		for {
			c, err := ln.AcceptTCP()
			if err != nil {
				return
			}
			dst, err := originalDst(c)
			if err != nil || !dst.Addr().IsGlobalUnicast() || dst.Port() == 0 {
				c.Close()
				continue
			}
			go func() {
				defer c.Close()
				upstream, err := dialSOCKS(ctx, proxy, dst.String())
				if err != nil {
					return
				}
				t.connections.Add(1)
				defer t.connections.Add(-1)
				bridgeTCP(ctx, c, upstream)
			}()
		}
	}()
	return t, nil
}
