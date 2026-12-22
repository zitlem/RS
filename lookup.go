// Finding a new link. A tunnel's name takes a while to reach every DNS server, and a
// computer that asks too early can remember "no such host" for many minutes. So the
// helper's side asks Cloudflare, which made the name, before asking this computer's DNS.
package main

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var (
	tunnelDomain = ".trycloudflare.com"
	lookupURL    = "https://cloudflare-dns.com/dns-query"
	lookupClient = &http.Client{Timeout: 8 * time.Second}
)

// lookup gives the addresses of a tunnel's name. answered is false when Cloudflare
// could not be asked, as opposed to not knowing the name.
func lookup(ctx context.Context, host string) (addresses []string, answered bool) {
	req, err := http.NewRequestWithContext(ctx, "GET", lookupURL+"?type=A&name="+url.QueryEscape(host), nil)
	if err != nil {
		return nil, false
	}
	req.Header.Set("Accept", "application/dns-json")
	response, err := lookupClient.Do(req)
	if err != nil {
		return nil, false
	}
	defer response.Body.Close()
	var found struct {
		Answer []struct {
			Type int
			Data string
		}
	}
	if response.StatusCode != 200 || json.NewDecoder(response.Body).Decode(&found) != nil {
		return nil, false
	}
	for _, a := range found.Answer {
		if a.Type == 1 && net.ParseIP(a.Data) != nil {
			addresses = append(addresses, a.Data)
		}
	}
	return addresses, true
}

// waitForName returns once a new link's name is known, so that nobody is handed a link
// that does not work yet. It reports false if that could not be seen: after limit, or
// soon when Cloudflare cannot be asked at all.
func waitForName(ctx context.Context, host string, limit, every time.Duration) bool {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	for unanswered := 0; unanswered < 3; {
		addresses, answered := lookup(ctx, host)
		if len(addresses) > 0 {
			return true
		}
		if answered {
			unanswered = 0
		} else {
			unanswered++
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(every):
		}
	}
	return false
}

// dial connects to a tunnel by the address Cloudflare gives, and to anything else, or
// when that does not work, in the usual way. Certificates are still checked by name.
func dial(ctx context.Context, network, address string) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	host, port, err := net.SplitHostPort(address)
	if err == nil && strings.HasSuffix(host, tunnelDomain) {
		addresses, _ := lookup(ctx, host)
		for _, ip := range addresses {
			if conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip, port)); err == nil {
				return conn, nil
			}
		}
	}
	return dialer.DialContext(ctx, network, address)
}

// tunnelTransport is used for everything the helper's side sends.
var tunnelTransport = func() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.DialContext = dial
	return t
}()
