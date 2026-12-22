// Local mode ("-lan"): no Cloudflare. The helper reaches this computer directly, over the
// local network or over Tailscale.
package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	lanPort = 7443
	pinMark = "#pin=" // the certificate's fingerprint rides on the link; browsers ignore it
)

var (
	privateNetworks = []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"}
	tailscaleRange  = "100.64.0.0/10"
)

func within(ip net.IP, network string) bool {
	_, n, err := net.ParseCIDR(network)
	return err == nil && n.Contains(ip)
}

// kindOf says how an address can be offered: "tailscale" (already encrypted), "lan", or
// not at all. Some internet providers use Tailscale's range, so the adapter must match too.
func kindOf(adapter string, ip net.IP, system string) string {
	name := strings.ToLower(adapter)
	for _, virtual := range []string{"docker", "br-", "veth", "virbr", "vmnet", "vboxnet", "vethernet", "bridge"} {
		if strings.HasPrefix(name, virtual) {
			return ""
		}
	}
	tailscale := strings.HasPrefix(name, "tailscale") || system == "darwin" && strings.HasPrefix(name, "utun")
	if within(ip, tailscaleRange) {
		if tailscale {
			return "tailscale"
		}
		return ""
	}
	for _, network := range privateNetworks {
		if within(ip, network) {
			return "lan"
		}
	}
	return ""
}

type address struct {
	ip   net.IP
	kind string
}

func localAddresses() []address {
	adapters, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var found []address
	for _, a := range adapters {
		if a.Flags&net.FlagUp == 0 || a.Flags&net.FlagLoopback != 0 {
			continue
		}
		all, err := a.Addrs()
		if err != nil {
			continue
		}
		for _, one := range all {
			if n, ok := one.(*net.IPNet); ok && n.IP.To4() != nil {
				if kind := kindOf(a.Name, n.IP, runtime.GOOS); kind != "" {
					found = append(found, address{n.IP, kind})
				}
			}
		}
	}
	return found
}

// selfSigned makes a certificate for this run only, and gives its fingerprint.
func selfSigned(ips []net.IP) (tls.Certificate, string, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		return tls.Certificate{}, "", err
	}
	template := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: "RSD"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour), IPAddresses: ips,
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, fingerprint(der), nil
}

func fingerprint(certificate []byte) string {
	sum := sha256.Sum256(certificate)
	return hex.EncodeToString(sum[:])
}

type link struct{ url, kind string }

// listenLocal opens one door on each address, and nowhere else.
func listenLocal(found []address, port int) (links []link, listeners []net.Listener, mark string, err error) {
	var lan []net.IP
	for _, a := range found {
		if a.kind == "lan" {
			lan = append(lan, a.ip)
		}
	}
	var certificate tls.Certificate
	if len(lan) > 0 {
		if certificate, mark, err = selfSigned(lan); err != nil {
			return nil, nil, "", err
		}
	}
	for _, a := range found {
		listener, err := net.Listen("tcp", net.JoinHostPort(a.ip.String(), strconv.Itoa(port)))
		if err != nil { // the usual port is taken
			if listener, err = net.Listen("tcp", net.JoinHostPort(a.ip.String(), "0")); err != nil {
				continue
			}
		}
		url := "http://" + listener.Addr().String()
		if a.kind == "lan" {
			url = "https://" + listener.Addr().String() + pinMark + mark[:32]
			listener = tls.NewListener(listener, &tls.Config{Certificates: []tls.Certificate{certificate}, MinVersion: tls.VersionTLS12})
		}
		links, listeners = append(links, link{url, a.kind}), append(listeners, listener)
	}
	// Tailscale first: it works from anywhere and needs no certificate.
	slices.SortStableFunc(links, func(a, b link) int { return strings.Compare(b.kind, a.kind) })
	if len(listeners) == 0 {
		return nil, nil, "", errors.New("found no local network or Tailscale address to listen on")
	}
	return links, listeners, mark, nil
}

// pinnedTransport accepts exactly the certificate whose fingerprint came with the link.
func pinnedTransport(pin string) http.RoundTripper {
	if pin == "" {
		return tunnelTransport
	}
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	t.TLSClientConfig = &tls.Config{
		InsecureSkipVerify: true, // nothing vouches for it; the fingerprint is checked instead
		VerifyConnection: func(state tls.ConnectionState) error {
			if len(state.PeerCertificates) == 0 || !strings.HasPrefix(fingerprint(state.PeerCertificates[0].Raw), pin) {
				return errors.New("that is not the computer the link came from (its certificate does not match)")
			}
			return nil
		},
	}
	return t
}

// splitPin separates a link from the fingerprint on the end of it.
func splitPin(url string) (string, string, error) {
	url, pin, found := strings.Cut(url, pinMark)
	if found && (len(pin) < 32 || strings.Trim(pin, "0123456789abcdef") != "") {
		return "", "", errors.New("the end of that link is cut off; copy all of it")
	}
	return strings.TrimRight(url, "/"), pin, nil
}

// localNotes tells the person what is different about local mode.
func localNotes(links []link, mark string) string {
	var notes strings.Builder
	notes.WriteString("Local mode: your helper must be on the same network, or on your Tailscale.\n")
	for _, l := range links {
		if l.kind == "lan" {
			fmt.Fprintf(&notes, "Their browser will warn about the https:// link. The certificate's SHA-256 should start with:\n  %s\n",
				strings.ToUpper(spaced(mark[:32])))
			break
		}
	}
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		notes.WriteString("If the system asks to let RSD accept connections, allow it.\n")
	}
	return notes.String() + "\n"
}

// spaced splits a fingerprint into pairs, the way browsers show it.
func spaced(hex string) string {
	var pairs []string
	for i := 0; i+2 <= len(hex); i += 2 {
		pairs = append(pairs, hex[i:i+2])
	}
	return strings.Join(pairs, " ")
}
