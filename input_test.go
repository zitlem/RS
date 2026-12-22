package main

import (
	"strings"
	"testing"
)

func TestKeyCode(t *testing.T) {
	for name, want := range map[string]uint16{"KeyA": 0x41, "Digit7": 0x37, "Numpad7": 0x67, "F5": 0x74, "Enter": 0x0D} {
		if got, ok := keyCode(name); !ok || got.virtual != want {
			t.Fatal(name, got, ok)
		}
	}
	for _, name := range []string{"", "Key", "KeyAB", "F0", "F13", "Digitx", "Power"} {
		if _, ok := keyCode(name); ok {
			t.Fatal("accepted", name)
		}
	}
}

func TestControlNeedsAcceptAndReleases(t *testing.T) {
	s, server, screen := testSession(true)
	defer server.Close()
	var got []event
	s.input = func(e event) error { got = append(got, e); return nil }

	click := `{"events":[{"t":"down","x":5,"y":6,"b":0},{"t":"key","code":"ShiftLeft","down":true},{"t":"text","s":"secret"}]}`
	status, body := call(t, "POST", server.URL+"/input", "", click)
	want(t, status, 403, body, "not allowed")
	if len(got) != 0 {
		t.Fatal("acted before being accepted")
	}
	call(t, "POST", server.URL+"/connect", "", `{"code":"ABCD2345"}`)
	waitState(t, s, "accepted")
	status, body = call(t, "POST", server.URL+"/input", s.token, `{"events":[{"t":"move"},{"t":"down","b":9}]}`)
	want(t, status, 400, body, "bad request")
	if len(got) != 0 {
		t.Fatal("part of a bad request was done")
	}
	status, body = call(t, "POST", server.URL+"/input", s.token, click)
	want(t, status, 200, body, `"done":3`)
	if !strings.Contains(screen.String(), "mouse and keyboard") || strings.Contains(screen.String(), "secret") {
		t.Fatal(screen)
	}
	got = nil
	s.release()
	if len(got) != 2 {
		t.Fatal(got)
	}
	for _, e := range got {
		if e.Type == "down" || e.Down {
			t.Fatal("still pressed:", e)
		}
	}
}

func TestMacKeys(t *testing.T) {
	for code := range macKeys {
		if _, ok := keyCode(code); !ok {
			t.Fatal("not a key the protocol accepts:", code)
		}
	}
	for code := range macModifiers {
		if _, ok := macKeys[code]; !ok {
			t.Fatal("no key number for", code)
		}
	}
}
