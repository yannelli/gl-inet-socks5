package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"log"
	"net"
	"net/netip"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
)

const resetTCP = "add table ip auto_socks\ndelete table ip auto_socks\n"

// Run after GL's mangle rules and before fw4's DNS redirects at dstnat (-100).
const tcpRules = resetTCP + `table ip auto_socks {
	chain router_dns {
		tcp dport 53 redirect to :%[2]d
		udp dport 53 redirect to :%[3]d
	}
	chain prerouting {
		type nat hook prerouting priority -101; policy accept;
		iifname != "br-lan" return
		ip daddr %[1]s return
		ip daddr { 0.0.0.0/8, 100.64.0.0/10, 127.0.0.0/8, 169.254.0.0/16, 192.0.0.0/24, 192.0.2.0/24, 192.88.99.0/24, 198.18.0.0/15, 198.51.100.0/24, 203.0.113.0/24, 224.0.0.0/3 } return
		fib daddr type local goto router_dns
		fib daddr type broadcast return
		ip daddr { 10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16 } return
		meta l4proto tcp redirect to :%[2]d
		udp dport 53 redirect to :%[3]d
	}
	chain redirected {
		iifname "br-lan" ct status dnat return
		drop
	}
	chain input {
		type filter hook input priority -1; policy accept;
		ct direction reply return
		tcp dport %[2]d jump redirected
		udp dport %[3]d jump redirected
	}
}
`

func runNFT(rules string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "nft", "-f", "-")
	cmd.Stdin = strings.NewReader(rules)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("auto_socks nft: %w: %s", err, out)
	}
	return nil
}

func clearTCP() {
	if err := runNFT(resetTCP); err != nil {
		log.Print(err)
	}
}

func startTCP(ctx context.Context, proxy string) (func(), error) {
	addr, err := netip.ParseAddrPort(proxy)
	if err != nil || !addr.Addr().Is4() || addr.Port() == 0 {
		return nil, errors.New("expected IPv4 proxy address and port")
	}
	lc := net.ListenConfig{Control: func(_, _ string, c syscall.RawConn) error {
		var bindErr error
		if err := c.Control(func(fd uintptr) { bindErr = syscall.BindToDevice(int(fd), "br-lan") }); err != nil {
			return err
		}
		return bindErr
	}}
	tcp, err := lc.Listen(ctx, "tcp4", ":0")
	if err != nil {
		return nil, err
	}
	udp, err := lc.ListenPacket(ctx, "udp4", ":0")
	if err != nil {
		tcp.Close()
		return nil, err
	}
	rules := fmt.Sprintf(tcpRules, addr.Addr(), tcp.Addr().(*net.TCPAddr).Port, udp.LocalAddr().(*net.UDPAddr).Port)
	if err := runNFT(rules); err != nil {
		tcp.Close()
		udp.Close()
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	dns := dnsTransport(proxy)
	stop := sync.OnceFunc(func() {
		cancel()
		tcp.Close()
		udp.Close()
		dns.CloseIdleConnections()
		clearTCP()
	})
	context.AfterFunc(ctx, stop)
	go serveUDPQueries(ctx, dns, udp)
	go func() {
		for {
			c, err := tcp.(*net.TCPListener).AcceptTCP()
			if err != nil {
				return
			}
			dst, err := originalDst(c)
			if err != nil || dst == c.LocalAddr().(*net.TCPAddr).AddrPort() {
				c.Close()
				continue
			}
			go serveRedirect(ctx, proxy, dns, c, dst)
		}
	}()
	return stop, nil
}

func originalDst(c *net.TCPConn) (netip.AddrPort, error) {
	raw, err := c.SyscallConn()
	if err != nil {
		return netip.AddrPort{}, err
	}
	var dst netip.AddrPort
	var sockErr error
	err = raw.Control(func(fd uintptr) {
		// SO_ORIGINAL_DST returns sockaddr_in. IPv6Mreq provides a 16-byte buffer without unsafe.
		var m *syscall.IPv6Mreq
		m, sockErr = syscall.GetsockoptIPv6Mreq(int(fd), syscall.IPPROTO_IP, 80)
		if sockErr == nil {
			dst = netip.AddrPortFrom(netip.AddrFrom4([4]byte(m.Multiaddr[4:8])), binary.BigEndian.Uint16(m.Multiaddr[2:4]))
		}
	})
	return dst, errors.Join(err, sockErr)
}
