package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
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

func TestWaitForName(t *testing.T) {
	asked := 0
	names := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if asked++; asked < 5 {
			w.Write([]byte(`{"Status":3}`))
			return
		}
		w.Write([]byte(`{"Answer":[{"type":1,"data":"127.0.0.1"}]}`))
	}))
	defer names.Close()
	old := lookupURL
	defer func() { lookupURL = old }()
	lookupURL = names.URL

	ctx := context.Background()
	// "Not known" answers, however many, do not end the wait.
	if !waitForName(ctx, "a.trycloudflare.com", 10*time.Second, time.Millisecond) || asked != 5 {
		t.Fatal("asked", asked)
	}
	asked = 0
	if waitForName(ctx, "a.trycloudflare.com", 20*time.Millisecond, 15*time.Millisecond) {
		t.Fatal("the limit was ignored")
	}
	// When Cloudflare cannot be reached, do not keep the person waiting.
	names.Close()
	began := time.Now()
	if waitForName(ctx, "a.trycloudflare.com", time.Minute, time.Millisecond) || time.Since(began) > 20*time.Second {
		t.Fatal("waited", time.Since(began))
	}
}
