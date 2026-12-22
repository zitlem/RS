package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"strings"
	"testing"
)

func TestChanged(t *testing.T) {
	before := image.NewRGBA(image.Rect(0, 0, 300, 200))
	now := image.NewRGBA(before.Bounds())
	if got := changed(nil, now); len(got) != 2 || got[0] != image.Rect(0, 0, 300, 128) {
		t.Fatal("first look should send everything:", got)
	}
	if got := changed(before, now); len(got) != 0 {
		t.Fatal("nothing changed:", got)
	}
	now.Set(299, 199, color.White)
	if got := changed(before, now); len(got) != 1 || got[0] != image.Rect(256, 128, 300, 200) {
		t.Fatal(got)
	}
}

func TestPack(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 300, 200))
	data, err := pack(img, []image.Rectangle{image.Rect(128, 128, 300, 200)})
	if err != nil {
		t.Fatal(err)
	}
	n := binary.BigEndian.Uint16
	if n(data) != 300 || n(data[2:]) != 200 || n(data[4:]) != 1 || n(data[6:]) != 128 || n(data[8:]) != 128 {
		t.Fatal(data[:10])
	}
	tile, err := jpeg.Decode(bytes.NewReader(data[14:]))
	if err != nil || tile.Bounds().Dx() != 172 || tile.Bounds().Dy() != 72 {
		t.Fatal(tile.Bounds(), err)
	}
}

func TestScreenNeedsAccept(t *testing.T) {
	s, server, screen := testSession(true)
	defer server.Close()
	looks := 0
	s.grab = func() (*image.RGBA, error) {
		looks++
		return image.NewRGBA(image.Rect(0, 0, 10, 10)), nil
	}
	status, body := call(t, "GET", server.URL+"/screen", "", "")
	want(t, status, 403, body, "not allowed")
	if looks != 0 {
		t.Fatal("looked at the screen before being accepted")
	}
	call(t, "POST", server.URL+"/connect", "", `{"code":"ABCD2345"}`)
	waitState(t, s, "accepted")
	status, body = call(t, "GET", server.URL+"/screen?full=1", s.token, "")
	want(t, status, 200, body, "")
	if looks == 0 || !strings.Contains(screen.String(), "looking at your screen") {
		t.Fatal(looks, screen)
	}
	s.grab = nil
	status, body = call(t, "GET", server.URL+"/screen", s.token, "")
	want(t, status, 404, body, "not available")
}
