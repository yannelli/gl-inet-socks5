package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strconv"
	"time"
)

func dialSOCKS(ctx context.Context, proxy, target string) (net.Conn, error) {
	host, rawPort, err := net.SplitHostPort(target)
	if err != nil {
		return nil, err
	}
	port, err := strconv.ParseUint(rawPort, 10, 16)
	if err != nil || port == 0 || len(host) == 0 || len(host) > 255 {
		return nil, errors.New("invalid destination")
	}
	addr := []byte{3, byte(len(host))}
	if ip, err := netip.ParseAddr(host); err == nil {
		addr = []byte{1}
		if ip.Is6() {
			addr[0] = 4
		}
		addr = append(addr, ip.AsSlice()...)
	} else {
		addr = append(addr, host...)
	}
	conn, _, err := negotiate(ctx, proxy, 1, binary.BigEndian.AppendUint16(addr, uint16(port)))
	return conn, err
}

// CONNECT and UDP ASSOCIATE share the RFC 1928 greeting and reply format.
func negotiate(ctx context.Context, proxy string, command byte, address []byte) (net.Conn, netip.AddrPort, error) {
	var bound netip.AddrPort
	d := net.Dialer{Timeout: 4 * time.Second}
	c, err := d.DialContext(ctx, "tcp4", proxy)
	if err != nil {
		return nil, bound, err
	}
	ok := false
	defer func() {
		if !ok {
			c.Close()
		}
	}()
	deadline := time.Now().Add(4 * time.Second)
	if end, has := ctx.Deadline(); has && end.Before(deadline) {
		deadline = end
	}
	c.SetDeadline(deadline)
	var reply [258]byte
	if _, err = c.Write([]byte{5, 1, 0}); err != nil {
		return nil, bound, err
	}
	if _, err = io.ReadFull(c, reply[:2]); err != nil {
		return nil, bound, err
	}
	if reply[0] != 5 || reply[1] != 0 {
		return nil, bound, errors.New("SOCKS5 without authentication required")
	}
	if _, err = c.Write(append([]byte{5, command, 0}, address...)); err != nil {
		return nil, bound, err
	}
	if _, err = io.ReadFull(c, reply[:4]); err != nil {
		return nil, bound, err
	}
	if reply[0] != 5 || reply[1] != 0 || reply[2] != 0 {
		return nil, bound, fmt.Errorf("SOCKS5 command rejected (%d)", reply[1])
	}
	kind := reply[3]
	n := 4
	switch kind {
	case 1:
	case 4:
		n = 16
	case 3:
		if _, err = io.ReadFull(c, reply[:1]); err != nil {
			return nil, bound, err
		}
		n = int(reply[0])
	default:
		return nil, bound, errors.New("invalid SOCKS5 reply")
	}
	if _, err = io.ReadFull(c, reply[:n+2]); err != nil {
		return nil, bound, err
	}
	if command == 3 {
		ip, valid := netip.AddrFromSlice(reply[:n])
		port := binary.BigEndian.Uint16(reply[n:])
		if kind == 3 || !valid || !ip.Unmap().Is4() || port == 0 {
			return nil, bound, errors.New("IPv4 UDP relay required")
		}
		if ip.IsUnspecified() {
			ip = c.RemoteAddr().(*net.TCPAddr).AddrPort().Addr()
		}
		ip = ip.Unmap()
		if !ip.IsGlobalUnicast() {
			return nil, bound, errors.New("invalid relay address")
		}
		bound = netip.AddrPortFrom(ip, port)
	}
	c.SetDeadline(time.Time{})
	ok = true
	return c, bound, nil
}

func associate(ctx context.Context, proxy string) (net.Conn, netip.AddrPort, error) {
	return negotiate(ctx, proxy, 3, []byte{1, 0, 0, 0, 0, 0, 0})
}
