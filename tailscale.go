package main

import (
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"time"
)

func (c config) usesTailscale() bool { return c.Mode == "tailscale" || c.Mode == "both" }
func (c config) usesWireGuard() bool { return c.Mode == "wireguard" || c.Mode == "both" }

func tailscaleReady() error {
	var state struct{ BackendState string }
	data, err := run("tailscale", "status", "--json", "--peers=false")
	if err != nil || json.Unmarshal(data, &state) != nil || state.BackendState != "Running" {
		return errors.New("Start Tailscale on the router and sign in first.")
	}
	rules, err := run("ip", "-4", "rule", "show")
	if err != nil || !strings.Contains(string(rules), "fwmark 0x80000/0xff0000 lookup main") {
		return errors.New("Tailscale's Linux routing mark is missing.")
	}
	return nil
}

type tailscaleRelay struct {
	stop        func()
	connections atomic.Int32
	idleSince   time.Time
}

func (t *tailscaleRelay) connected(now time.Time) (bool, error) {
	if t.connections.Load() > 0 {
		t.idleSince = time.Time{}
		return true, nil
	}
	if t.idleSince.IsZero() {
		t.idleSince = now
	}
	if now.Sub(t.idleSince) >= 90*time.Second {
		return false, errors.New("No Tailscale TCP connection through SOCKS5 in 90 seconds. Restoring normal routing.")
	}
	return false, nil
}
