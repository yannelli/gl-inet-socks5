package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
)

const tunnel = "wgclient2"

var recoveryFile = "/var/run/autosocks-peer.json"

type peerChange struct{ Key, Original, Local string }

func peer() (peerChange, error) {
	out, err := run("wg", "show", tunnel, "endpoints")
	fields := strings.Fields(string(out))
	if err != nil || len(fields) != 2 {
		return peerChange{}, errors.New("Start the single-peer wgclient2 VPN first.")
	}
	addr, err := netip.ParseAddrPort(fields[1])
	if err != nil || !addr.Addr().Is4() || addr.Port() == 0 {
		return peerChange{}, errors.New("The VPN needs an IPv4 endpoint.")
	}
	return peerChange{Key: fields[0], Original: fields[1]}, nil
}

func (p peerChange) set(address string) error {
	_, err := run("wg", "set", tunnel, "peer", p.Key, "endpoint", address)
	return err
}

func restorePeer() error {
	data, err := os.ReadFile(recoveryFile)
	if os.IsNotExist(err) {
		return nil
	}
	var saved peerChange
	if err != nil || json.Unmarshal(data, &saved) != nil {
		return errors.New("Cannot read the VPN recovery file.")
	}
	// Never overwrite a new endpoint selected by GL.iNet or WireGuard roaming.
	out, err := run("wg", "show", tunnel, "endpoints")
	if err != nil {
		if _, stat := os.Stat("/sys/class/net/" + tunnel); !os.IsNotExist(stat) {
			return err
		}
	} else {
		for _, line := range strings.Split(string(out), "\n") {
			f := strings.Fields(line)
			if len(f) == 2 && f[0] == saved.Key && f[1] == saved.Local {
				if err := saved.set(saved.Original); err != nil {
					return err
				}
			}
		}
	}
	return os.Remove(recoveryFile)
}

type relay struct {
	control       net.Conn
	local, remote *net.UDPConn
	change        peerChange
	dead          chan struct{}
	received      atomic.Uint64
}

func (r *relay) close() {
	r.control.Close()
	if r.local != nil {
		r.local.Close()
	}
	if r.remote != nil {
		r.remote.Close()
	}
}

func startRelay(ctx context.Context, proxy string) (*relay, error) {
	p, err := peer()
	if err != nil {
		return nil, err
	}
	target, _ := netip.ParseAddrPort(p.Original)
	if !target.Addr().IsGlobalUnicast() {
		return nil, errors.New("The VPN already uses a local relay.")
	}
	out, err := run("wg", "show", tunnel, "listen-port")
	port, parseErr := strconv.ParseUint(strings.TrimSpace(string(out)), 10, 16)
	if err != nil || parseErr != nil || port == 0 {
		return nil, errors.New("Cannot read the WireGuard port.")
	}
	control, bound, err := associate(ctx, proxy)
	if err != nil {
		return nil, errors.New("SOCKS5 UDP relay unavailable. Check UDP support.")
	}
	r := &relay{control: control, dead: make(chan struct{})}
	ready := false
	defer func() {
		if !ready {
			r.close()
		}
	}()
	r.remote, err = net.DialUDP("udp4", nil, net.UDPAddrFromAddrPort(bound))
	if err != nil {
		return nil, err
	}
	r.local, err = net.DialUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)}, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: int(port)})
	if err != nil {
		return nil, err
	}
	if current, err := peer(); err != nil || current != p {
		return nil, errors.New("The VPN changed. Retrying.")
	}
	p.Local = r.local.LocalAddr().String()
	r.change = p
	if err := saveJSON(recoveryFile, p); err != nil {
		return nil, err
	}
	if err := p.set(p.Local); err != nil {
		return nil, errors.New("Cannot update the VPN endpoint.")
	}
	header := append([]byte{0, 0, 0, 1}, target.Addr().AsSlice()...)
	header = binary.BigEndian.AppendUint16(header, target.Port())
	go r.forward(header)
	go r.receive(header)
	go func() { io.Copy(io.Discard, control); close(r.dead) }()
	ready = true
	return r, nil
}

func (r *relay) forward(header []byte) {
	buf := make([]byte, 65536)
	copy(buf, header)
	for {
		n, err := r.local.Read(buf[len(header):])
		if err != nil {
			break
		}
		if _, err = r.remote.Write(buf[:len(header)+n]); err != nil {
			break
		}
	}
	r.control.Close()
}

func (r *relay) receive(header []byte) {
	buf := make([]byte, 65536)
	for {
		n, err := r.remote.Read(buf)
		if err != nil {
			break
		}
		if n <= len(header) || !bytes.Equal(buf[:len(header)], header) {
			continue
		}
		if _, err = r.local.Write(buf[len(header):n]); err != nil {
			break
		}
		r.received.Add(1)
	}
	r.control.Close()
}

func (r *relay) check(ctx context.Context) bool {
	before := r.received.Load()
	return probe(ctx, "--interface", tunnel, "https://1.1.1.1/cdn-cgi/trace", "200") && r.received.Load() > before
}
