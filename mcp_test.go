package main

import (
	"context"
	"encoding/json"
	"image"
	"strings"
	"testing"
	"time"
)

func TestShrink(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 2944, 1080))
	if got := shrink(img, image.Rect(1024, 0, 2944, 1080), 1280).Bounds(); got != image.Rect(0, 0, 1280, 720) {
		t.Fatal(got)
	}
	if got := shrink(img, image.Rect(0, 0, 800, 600), 1280).Bounds(); got != image.Rect(0, 0, 800, 600) {
		t.Fatal(got)
	}
}

func TestShortcutAndTyping(t *testing.T) {
	got, err := shortcut("Ctrl+Shift+Esc")
	if err != nil || len(got) != 6 || got[0].Code != "ControlLeft" || !got[0].Down || got[5].Code != "ControlLeft" || got[5].Down {
		t.Fatal(got, err)
	}
	if _, err := shortcut("ctrl+banana"); err == nil {
		t.Fatal("accepted an unknown key")
	}
	events := typing(strings.Repeat("é", 600) + "\r\n")
	if len(events) != 5 || events[3].Code != "Enter" {
		t.Fatal(events)
	}
	for _, e := range events {
		if !e.valid() {
			t.Fatal("invalid:", e)
		}
	}
}

func TestAssistantSession(t *testing.T) {
	s, server, screen := testSession(true)
	defer server.Close()
	var asked bool
	s.ask = func(_ context.Context, ai bool) bool { asked = ai; return true }
	s.grab = func() (*image.RGBA, error) { return image.NewRGBA(image.Rect(0, 0, 2944, 1080)), nil }
	s.monitors = func() []image.Rectangle {
		return []image.Rectangle{image.Rect(1024, 0, 2944, 1080), image.Rect(0, 0, 1024, 768)}
	}
	var got []event
	s.input = func(e event) error { got = append(got, e); return nil }

	a := newAssistant()
	a.helper.pause, a.gap = 10*time.Millisecond, 0
	requests := []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"click","arguments":{"x":1,"y":1}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"connect","arguments":{"link":"` + server.URL + `","code":"abcd-2345"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"screenshot","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"click","arguments":{"x":640,"y":360}}}`,
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"type","arguments":{"text":"secret"}}}`,
		`{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"run","arguments":{"command":"echo hi"}}}`,
		`{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"screenshot","arguments":{"monitor":3}}}`,
	}
	out := &strings.Builder{}
	if err := a.serve(strings.NewReader(strings.Join(requests, "\n")), out); err != nil {
		t.Fatal(err)
	}
	type answer struct {
		Result struct {
			IsError bool
			Content []struct{ Type, Text string }
			Tools   []any
		}
	}
	var replies []answer
	for decoder := json.NewDecoder(strings.NewReader(out.String())); decoder.More(); {
		var one answer
		if err := decoder.Decode(&one); err != nil {
			t.Fatal(err)
		}
		replies = append(replies, one)
	}
	if len(replies) != 9 || len(replies[1].Result.Tools) != len(tools) {
		t.Fatal(out)
	}
	for i, wantError := range []bool{false, false, true, false, false, false, false, false, true} {
		if replies[i].Result.IsError != wantError {
			t.Fatal("reply", i, replies[i])
		}
	}
	if !asked {
		t.Fatal("the person was not told it is an AI assistant")
	}
	if replies[4].Result.Content[0].Type != "image" {
		t.Fatal(replies[4])
	}
	// (640, 360) in a half-size picture of the first monitor.
	if len(got) != 4 || got[1].Type != "down" || got[1].X < 1984 || got[1].X > 1985 || got[1].Y < 540 || got[1].Y > 541 {
		t.Fatal(got)
	}
	log := screen.String()
	if !strings.Contains(log, "AI clicked") || !strings.Contains(log, "AI typed 6 characters") || strings.Contains(log, "secret") {
		t.Fatal(log)
	}
}
