package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestVPNRequirements(t *testing.T) {
	for _, tc := range []struct {
		mode   string
		ts, wg bool
	}{
		{"wireguard", false, true}, {"tailscale", true, false}, {"both", true, true}, {"tcp", false, false},
	} {
		c := config{Mode: tc.mode, Port: "1080"}
		if _, err := parseRoute(c, "1.1.1.1 via 192.0.2.1 dev sta1"); err != nil || c.usesTailscale() != tc.ts || c.usesWireGuard() != tc.wg {
			t.Errorf("wrong requirements for %s", tc.mode)
		}
	}
}

func TestTailscaleNeedsDaemonAndSocketMark(t *testing.T) {
	dir := sandbox(t)
	if err := os.WriteFile(filepath.Join(dir, "tailscale"), []byte("#!/bin/sh\necho '{\"BackendState\":\"Running\"}'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if tailscaleReady() == nil {
		t.Fatal("accepted missing Linux mark")
	}
	if err := os.WriteFile(filepath.Join(dir, "ip"), []byte("#!/bin/sh\necho '5210: from all fwmark 0x80000/0xff0000 lookup main'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := tailscaleReady(); err != nil {
		t.Fatal(err)
	}
}

func TestTailscaleConnectionAndFallback(t *testing.T) {
	sandbox(t)
	stopped := false
	m := monitor{config: config{Mode: "tailscale"}, ts: &tailscaleRelay{stop: func() { stopped = true }}}
	if err := m.reportTailscale(); err != nil || m.last.State != "checking" {
		t.Fatal("a rule alone was reported as connected")
	}
	m.ts.connections.Add(1)
	if err := m.reportTailscale(); err != nil || m.last.State != "active" {
		t.Fatal(m.last, err)
	}
	m.ts.connections.Add(-1)
	m.ts.idleSince = time.Now().Add(-91 * time.Second)
	if m.reportTailscale() == nil {
		t.Fatal("missing timeout")
	}
	m.stop()
	if !stopped || m.ts != nil {
		t.Fatal("Tailscale rules were not cleaned up")
	}
}
