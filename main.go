package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var statusFile = "/var/run/autosocks.json"

const checkInterval = 30 * time.Second

type config struct{ Enabled, Host, Port, Mode string }
type link struct{ Proxy, Device, Source, Gateway string }
type status struct {
	State    string  `json:"state"`
	Message  string  `json:"message"`
	Endpoint string  `json:"endpoint"`
	Updated  int64   `json:"updated"`
	OK       bool    `json:"ok"`
	Config   *config `json:"config,omitempty"`
}

func run(name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, name, args...).Output()
}

func saveJSON(path string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if err = os.WriteFile(path+".new", data, 0600); err != nil {
		return err
	}
	return os.Rename(path+".new", path)
}

func settings() (config, error) {
	var response struct{ Values config }
	data, err := run("ubus", "call", "uci", "get", `{"config":"autosocks","section":"main"}`)
	if err != nil || json.Unmarshal(data, &response) != nil || response.Values.Enabled == "" {
		return config{}, errors.New("Cannot read Auto SOCKS settings.")
	}
	return response.Values, nil
}

func uplink(c config) (link, error) {
	args := []string{"-4", "route", "get", "1.1.1.1"}
	if c.usesTailscale() {
		args = append(args, "mark", "0x80000")
	}
	data, err := run("ip", args...)
	if err != nil {
		return link{}, errors.New("Waiting for an IPv4 uplink.")
	}
	return parseRoute(c, string(data))
}

func parseRoute(c config, route string) (link, error) {
	var l link
	f := strings.Fields(route)
	for i := 0; i+1 < len(f); i++ {
		switch f[i] {
		case "via":
			l.Gateway = f[i+1]
		case "dev":
			l.Device = f[i+1]
		case "src":
			l.Source = f[i+1]
		}
	}
	if l.Device == "" || l.Device == "lo" || strings.HasPrefix(l.Device, "br-") || strings.HasPrefix(l.Device, "wg") || strings.HasPrefix(l.Device, "tun") || strings.HasPrefix(l.Device, "tailscale") {
		return link{}, errors.New("Waiting for a physical IPv4 uplink.")
	}
	host := c.Host
	if host == "" {
		host = l.Gateway
	}
	ip, err := netip.ParseAddr(host)
	if err != nil || !ip.Is4() || !ip.IsGlobalUnicast() || ip.As4()[0] == 0 || ip.As4()[0] >= 224 || host == l.Source {
		return link{}, errors.New("No usable proxy address. Specify an IPv4 address or check the gateway.")
	}
	port, err := strconv.ParseUint(c.Port, 10, 16)
	if err != nil || port == 0 || (!c.usesWireGuard() && !c.usesTailscale() && c.Mode != "tcp") {
		return link{}, errors.New("Check the proxy port and mode.")
	}
	l.Proxy = netip.AddrPortFrom(ip, uint16(port)).String()
	return l, nil
}

func probe(ctx context.Context, option, value, url, expected string) bool {
	out, err := exec.CommandContext(ctx, "curl", "-q", "--silent", "--noproxy", "", "--connect-timeout", "3", "--max-time", "5", "--output", "/dev/null", "--write-out", "%{http_code}", option, value, url).Output()
	return err == nil && string(out) == expected
}

func httpsOK(ctx context.Context, proxy string) bool {
	return probe(ctx, "--proxy", "socks5h://"+proxy, "https://connectivitycheck.gstatic.com/generate_204", "204")
}

func testProxy(ctx context.Context, c config) status {
	l, err := uplink(c)
	s := status{Endpoint: l.Proxy}
	if err != nil {
		s.Message = err.Error()
		return s
	}
	if !httpsOK(ctx, l.Proxy) {
		s.Message = "HTTPS through SOCKS5 failed. Check the address, port and internet access."
		return s
	}
	s.Message = "HTTPS through SOCKS5 works."
	if c.usesTailscale() {
		if err := tailscaleReady(); err != nil {
			s.Message = err.Error()
			return s
		}
		s.Message = "HTTPS works and Tailscale is running. Apply to connect through the proxy."
	}
	if c.usesWireGuard() {
		conn, _, err := associate(ctx, l.Proxy)
		if err != nil {
			s.Message = "HTTPS works, but this proxy did not accept UDP relay."
			return s
		}
		conn.Close()
		if _, err := peer(); err != nil {
			s.Message = "Proxy available. " + err.Error()
			return s
		}
		s.Message = "HTTPS works and the proxy accepted UDP. Enabling tests the VPN path."
	}
	s.OK = true
	return s
}

type monitor struct {
	config   config
	link     link
	wg       *relay
	ts       *tailscaleRelay
	stopTCP  func()
	next     time.Time
	failures int
	last     status
}

func (m *monitor) report(state, msg string) {
	cfg := m.config
	s := status{State: state, Message: msg, Endpoint: m.link.Proxy, Updated: time.Now().Unix(), Config: &cfg}
	if m.last.Config != nil && cfg == *m.last.Config && s.State == m.last.State && s.Message == m.last.Message && s.Endpoint == m.last.Endpoint && s.Updated-m.last.Updated < 25 && s.Updated >= m.last.Updated {
		return
	}
	if err := saveJSON(statusFile, s); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return
	}
	m.last = s
}

func (m *monitor) stop() {
	if m.ts != nil {
		m.ts.stop()
		m.ts = nil
	}
	if m.stopTCP != nil {
		m.stopTCP()
		m.stopTCP = nil
	}
	if m.wg != nil {
		m.wg.close()
		m.wg = nil
	}
	m.next = time.Time{}
	m.failures = 0
	if err := restorePeer(); err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
}

func (m *monitor) connect(ctx context.Context) error {
	c, proxy := m.config, m.link.Proxy
	var err error
	if c.Mode == "tcp" {
		if m.stopTCP == nil {
			m.stopTCP, err = startTCP(ctx, proxy)
			if err != nil {
				return err
			}
		}
		m.report("active", "LAN IPv4 TCP and DNS use SOCKS5.")
		return nil
	}
	if c.usesTailscale() {
		if err := tailscaleReady(); err != nil {
			return err
		}
	}
	if c.usesWireGuard() {
		if m.wg == nil {
			m.wg, err = startRelay(ctx, proxy)
			if err != nil {
				return err
			}
		}
		if !m.wg.check(ctx) {
			return errors.New("VPN check failed. Restoring normal routing. Check SOCKS5 UDP forwarding.")
		}
	}
	if c.usesTailscale() {
		if m.ts == nil {
			m.ts, err = startTailscale(ctx, proxy)
			if err != nil {
				return err
			}
		} else if _, err := run("nft", "list", "table", "inet", "auto_socks_ts"); err != nil {
			return errors.New("Tailscale forwarding rules are missing. Retrying.")
		}
		return m.reportTailscale()
	}
	m.report("active", "WireGuard is connected through SOCKS5.")
	return nil
}

func (m *monitor) reportTailscale() error {
	online, err := m.ts.connected(time.Now())
	if err != nil {
		return err
	}
	if !online {
		m.report("checking", "Waiting for Tailscale to open a TCP connection through SOCKS5.")
	} else if m.wg != nil {
		m.report("active", "WireGuard and Tailscale TCP are connected through SOCKS5.")
	} else {
		m.report("active", "Tailscale TCP is connected through SOCKS5.")
	}
	return nil
}

func (m *monitor) step(ctx context.Context) {
	c, err := settings()
	var l link
	if err == nil && c.Enabled == "1" {
		l, err = uplink(c)
	}
	if c != m.config || l != m.link {
		m.stop()
		m.link, m.config = l, c
	}
	if m.wg == nil {
		if recoveryErr := restorePeer(); recoveryErr != nil {
			m.report("error", "Cannot restore the original WireGuard endpoint. Check wgclient2.")
			return
		}
	}
	if err != nil {
		m.report("waiting", err.Error())
		return
	}
	if c.Enabled != "1" {
		m.report("disabled", "Auto SOCKS is off.")
		return
	}
	if m.wg != nil {
		p, e := peer()
		if e != nil || p.Key != m.wg.change.Key || p.Original != m.wg.change.Local {
			m.stop()
		}
	}
	if time.Now().Before(m.next) {
		if m.ts != nil && m.failures == 0 {
			if err := m.reportTailscale(); err != nil {
				m.stop()
				m.report("error", err.Error())
				m.next = time.Now().Add(checkInterval)
			}
		}
		return
	}
	active := m.wg != nil || m.ts != nil || m.stopTCP != nil
	if !active {
		m.report("checking", "Checking internet access through SOCKS5.")
	}
	if !httpsOK(ctx, l.Proxy) {
		m.failures++
		if active && m.failures < 3 {
			m.report("checking", fmt.Sprintf("Proxy check failed (%d of 3). Retrying.", m.failures))
			m.next = time.Now().Add(4 * time.Second)
			return
		}
		m.stop()
		m.report("waiting", "No working SOCKS5 proxy. Using normal routing.")
	} else {
		m.failures = 0
		// A successful probe on the previous network must not activate a new route.
		current, e := uplink(c)
		saved, se := settings()
		if ctx.Err() != nil || e != nil || current != l || se != nil || saved != c {
			m.stop()
			return
		}
		if err := m.connect(ctx); err != nil {
			m.stop()
			m.report("error", err.Error())
		}
	}
	m.next = time.Now().Add(checkInterval)
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer cancel()
	if len(os.Args) == 5 && os.Args[1] == "test" {
		ctx, done := context.WithTimeout(ctx, 11*time.Second)
		defer done()
		json.NewEncoder(os.Stdout).Encode(testProxy(ctx, config{Host: os.Args[2], Port: os.Args[3], Mode: os.Args[4]}))
		return
	}
	if len(os.Args) != 2 || os.Args[1] != "run" {
		os.Exit(2)
	}
	if _, err := run("nft", "list", "table", "ip", "auto_socks"); err == nil {
		clearTCP()
	}
	if _, err := run("nft", "list", "table", "inet", "auto_socks_ts"); err == nil {
		clearTailscale()
	}
	m := monitor{}
	defer m.stop()
	defer os.Remove(statusFile)
	ticker := time.NewTicker(4 * time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		m.step(ctx)
		var dead <-chan struct{}
		if m.wg != nil {
			dead = m.wg.dead
		}
		select {
		case <-ctx.Done():
			return
		case <-dead:
			m.stop()
			m.report("waiting", "UDP relay disconnected. Using normal routing.")
			m.next = time.Now().Add(5 * time.Second)
		case <-ticker.C:
		}
	}
}
