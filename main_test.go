package main

import (
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestUplink(t *testing.T) {
	const wifi = "1.1.1.1 via 192.0.2.1 dev sta1 src 192.0.2.4 uid 0\n cache"
	for _, test := range []struct{ route, host, want string }{
		{wifi, "", "192.0.2.1:1080"},
		{wifi, "192.0.2.7", "192.0.2.7:1080"},
		{"1.1.1.1 dev usb0 src 192.0.2.3", "", ""},
		{"1.1.1.1 dev wgclient2", "192.0.2.7", ""},
		{wifi, "192.0.2.4", ""},
	} {
		l, err := parseRoute(config{Host: test.host, Port: "1080", Mode: "tcp"}, test.route)
		if l.Proxy != test.want || (err != nil) != (test.want == "") {
			t.Errorf("%s, host %q: got %q, %v", test.route, test.host, l.Proxy, err)
		}
	}
}

func sandbox(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	status, recovery := statusFile, recoveryFile
	t.Cleanup(func() { statusFile, recoveryFile = status, recovery })
	statusFile, recoveryFile = filepath.Join(dir, "status"), filepath.Join(dir, "peer")
	t.Setenv("PATH", dir)
	for name, script := range map[string]string{
		"ubus": `echo '{"values":{"enabled":"1","mode":"tcp","port":"1080"}}'`,
		"ip":   `echo "1.1.1.1 via $GATEWAY dev sta1 src 192.0.2.4"`,
		"curl": `echo -n 302`,
		"wg": `case "$1" in
			show) echo "peer $CURRENT";;
			set) echo "$6" > "$PATH/restored";;
			esac`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestProxyLossAndGatewayChange(t *testing.T) {
	sandbox(t)
	t.Setenv("GATEWAY", "192.0.2.1")
	m := monitor{}
	ctx := context.Background()
	m.step(ctx)
	if m.last.State != "waiting" || m.last.Endpoint != "192.0.2.1:1080" {
		t.Fatal(m.last)
	}
	stops := 0
	m.stopTCP = func() { stops++ }
	for i := 1; i <= 3; i++ {
		m.next = time.Time{}
		m.step(ctx)
		if stops != i/3 {
			t.Fatalf("after failure %d, stopped %d times", i, stops)
		}
	}
	m.stopTCP = func() { stops++ }
	t.Setenv("GATEWAY", "192.0.2.2")
	m.step(ctx)
	if stops != 2 || m.last.Endpoint != "192.0.2.2:1080" {
		t.Fatal(stops, m.last)
	}
}

func TestRestoreOnlyOurEndpoint(t *testing.T) {
	dir := sandbox(t)
	p := peerChange{Key: "peer", Original: "192.0.2.8:51820", Local: "127.0.0.1:42123"}
	for _, endpoint := range []string{"192.0.2.9:51820", p.Local} {
		t.Setenv("CURRENT", endpoint)
		if err := saveJSON(recoveryFile, p); err != nil {
			t.Fatal(err)
		}
		if err := restorePeer(); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(dir, "restored"))
		if endpoint != p.Local && !os.IsNotExist(err) {
			t.Fatal("overwrote a new VPN endpoint")
		}
		if endpoint == p.Local && string(data) != p.Original+"\n" {
			t.Fatal(string(data), err)
		}
	}
}

func TestUDPAssociate(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		buf := make([]byte, 10)
		if _, err = io.ReadFull(c, buf[:3]); err != nil || string(buf[:3]) != "\x05\x01\x00" {
			return
		}
		c.Write([]byte{5, 0})
		if _, err = io.ReadFull(c, buf); err != nil || buf[1] != 3 {
			return
		}
		c.Write([]byte{5, 0, 0, 1, 192, 0, 2, 9, 0x04, 0x38})
	}()
	c, relay, err := associate(context.Background(), ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if relay.String() != "192.0.2.9:1080" {
		t.Fatal(relay)
	}
}
