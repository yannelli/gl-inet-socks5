package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/netip"
	"time"
)

func serveRedirect(ctx context.Context, proxy string, dns http.RoundTripper, c *net.TCPConn, dst netip.AddrPort) {
	defer c.Close()
	if dst.Port() == 53 {
		defer context.AfterFunc(ctx, func() { c.Close() })()
		serveTCPQueries(ctx, dns, c)
		return
	}
	upstream, err := dialSOCKS(ctx, proxy, dst.String())
	if err != nil {
		return
	}
	bridgeTCP(ctx, c, upstream)
}

func bridgeTCP(ctx context.Context, c *net.TCPConn, upstream net.Conn) {
	defer context.AfterFunc(ctx, func() { c.Close() })()
	defer upstream.Close()
	defer context.AfterFunc(ctx, func() { upstream.Close() })()
	done := make(chan struct{})
	go func() {
		_, err := io.Copy(upstream, c)
		if w, ok := upstream.(interface{ CloseWrite() error }); ok && err == nil {
			w.CloseWrite()
		} else {
			upstream.Close()
		}
		close(done)
	}()
	if _, err := io.Copy(c, upstream); err != nil {
		return
	}
	c.CloseWrite()
	<-done
}

func dnsTransport(proxy string) *http.Transport {
	return &http.Transport{
		DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
			return dialSOCKS(ctx, proxy, addr)
		},
		ForceAttemptHTTP2: true,
		IdleConnTimeout:   30 * time.Second,
	}
}

func dnsAnswer(ctx context.Context, dns http.RoundTripper, query []byte) []byte {
	if len(query) < 12 || query[2]&0x80 != 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://cloudflare-dns.com/dns-query", bytes.NewReader(query))
	if err != nil {
		return nil
	}
	req.Header.Set("Content-Type", "application/dns-message")
	req.Header.Set("Accept", "application/dns-message")
	resp, err := dns.RoundTrip(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/dns-message" {
		return nil
	}
	answer, err := io.ReadAll(io.LimitReader(resp.Body, 65536))
	if err != nil || len(answer) < 12 || len(answer) > 65535 || answer[2]&0x80 == 0 {
		return nil
	}
	copy(answer[:2], query[:2])
	return answer
}

func serveTCPQueries(ctx context.Context, dns http.RoundTripper, c net.Conn) {
	var size [2]byte
	for {
		c.SetDeadline(time.Now().Add(30 * time.Second))
		if _, err := io.ReadFull(c, size[:]); err != nil {
			return
		}
		query := make([]byte, binary.BigEndian.Uint16(size[:]))
		if _, err := io.ReadFull(c, query); err != nil {
			return
		}
		answer := dnsAnswer(ctx, dns, query)
		if answer == nil {
			return
		}
		binary.BigEndian.PutUint16(size[:], uint16(len(answer)))
		if _, err := c.Write(append(size[:], answer...)); err != nil {
			return
		}
	}
}

func serveUDPQueries(ctx context.Context, dns http.RoundTripper, udp net.PacketConn) {
	slots := make(chan struct{}, 32)
	var buf [4096]byte
	for {
		n, client, err := udp.ReadFrom(buf[:])
		if err != nil {
			return
		}
		select {
		case slots <- struct{}{}:
			query := bytes.Clone(buf[:n])
			go func() {
				defer func() { <-slots }()
				answer := dnsAnswer(ctx, dns, query)
				if answer == nil {
					return
				}
				// Ask clients to retry large replies over TCP instead of fragmenting.
				if len(answer) > 1232 || (len(answer) > 512 && binary.BigEndian.Uint16(query[10:]) == 0) {
					answer = query
					answer[2] |= 0x82
				}
				udp.WriteTo(answer, client)
			}()
		default:
		}
	}
}
