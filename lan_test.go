package main

import (
	"net"
	"net/http"
	"strings"
	"testing"
)

func TestKindOf(t *testing.T) {
	for _, c := range []struct{ adapter, ip, system, want string }{
		{"en0", "192.168.1.5", "darwin", "lan"}, {"Ethernet", "10.1.2.3", "windows", "lan"},
		{"docker0", "172.17.0.1", "linux", ""}, {"vEthernet (WSL)", "172.20.0.1", "windows", ""},
		{"tailscale0", "100.101.1.2", "linux", "tailscale"}, {"Tailscale", "100.101.1.2", "windows", "tailscale"},
		{"utun4", "100.101.1.2", "darwin", "tailscale"}, {"eth0", "100.101.1.2", "linux", ""},
		{"eth0", "8.8.8.8", "linux", ""}, {"en0", "169.254.1.1", "darwin", ""},
	} {
		if got := kindOf(c.adapter, net.ParseIP(c.ip), c.system); got != c.want {
			t.Error(c, got)
		}
	}
}

func TestLocalModeChecksTheCertificate(t *testing.T) {
	s, unused, _ := testSession(true)
	unused.Close()
	links, listeners, mark, err := listenLocal([]address{{net.ParseIP("127.0.0.1"), "lan"}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: s.handler()}
	defer server.Close()
	go server.Serve(listeners[0])
	url := links[0].url
	if !strings.HasPrefix(url, "https://127.0.0.1:") || !strings.HasSuffix(url, pinMark+mark[:32]) {
		t.Fatal(url)
	}
	old := client.Transport
	defer func() { client.Transport = old }()

	plain, _, _ := strings.Cut(url, pinMark)
	for what, bad := range map[string]string{"no fingerprint": plain, "another fingerprint": plain + pinMark + strings.Repeat("0", 32),
		"a cut-off one": plain + pinMark + "abc"} {
		h, screen := testHelper(t)
		if code := h.command([]string{"connect", bad, "ABCD2345"}); code != 1 {
			t.Fatal(what, "was accepted", screen)
		}
	}
	h, screen := testHelper(t)
	if code := h.command([]string{"connect", url, "ABCD2345"}); code != 0 {
		t.Fatal(screen)
	}
	screen.Reset()
	client.Transport = old // a later "rsd run" is a new process, which reads the fingerprint back
	if code := h.command([]string{"run", "echo over-the-lan"}); code != 0 || !strings.Contains(screen.String(), "over-the-lan") {
		t.Fatal(screen)
	}
}
