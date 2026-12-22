package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTunnelNameIsAskedOfCloudflare(t *testing.T) {
	asked := ""
	names := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.Query().Get("name")
		w.Write([]byte(`{"Answer":[{"type":5,"data":"elsewhere."},{"type":1,"data":"127.0.0.1"}]}`))
	}))
	defer names.Close()
	_, server, _ := testSession(true)
	defer server.Close()
	old := lookupURL
	defer func() { lookupURL = old }()
	lookupURL = names.URL

	// A name this computer's DNS does not know.
	port := server.URL[strings.LastIndex(server.URL, ":"):]
	h, screen := testHelper(t)
	if code := h.command([]string{"connect", "http://made-up-name.trycloudflare.com" + port, "ABCD2345"}); code != 0 {
		t.Fatal(screen)
	}
	if asked != "made-up-name.trycloudflare.com" {
		t.Fatal(asked)
	}
	// Other names are not sent anywhere.
	asked = ""
	h.command([]string{"connect", "http://nothing-here.invalid", "ABCD2345"})
	if asked != "" {
		t.Fatal("asked about", asked)
	}
}
