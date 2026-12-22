package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func testHelper(t *testing.T) (helper, *strings.Builder) {
	screen := &strings.Builder{}
	return helper{sessionFile: filepath.Join(t.TempDir(), "rsd", "session.json"),
		out: screen, errOut: screen, wait: 5 * time.Second, pause: 10 * time.Millisecond}, screen
}

func TestHelperConnectAndRun(t *testing.T) {
	_, server, _ := testSession(true)
	defer server.Close()
	h, screen := testHelper(t)

	if code := h.command([]string{"run", "echo early"}); code != 1 || !strings.Contains(screen.String(), "not connected") {
		t.Fatal(code, screen)
	}
	if code := h.command([]string{"connect", server.URL + "/", "abcd-2345"}); code != 0 {
		t.Fatal(code, screen)
	}
	if !strings.Contains(screen.String(), "Send "+shellName+" commands") {
		t.Fatal(screen)
	}
	info, err := os.Stat(h.sessionFile)
	if err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
		t.Fatal(info, err)
	}
	screen.Reset()
	if code := h.command([]string{"run", "exit 3"}); code != 3 {
		t.Fatal(code, screen)
	}
	if code := h.command([]string{"run", "echo hi", "30"}); code != 0 || !strings.Contains(screen.String(), "hi") {
		t.Fatal(code, screen)
	}
}

func TestHelperRefusedAndWrongCode(t *testing.T) {
	_, server, _ := testSession(false)
	defer server.Close()
	h, screen := testHelper(t)
	if code := h.command([]string{"connect", server.URL, "WRONG222"}); code != 1 || !strings.Contains(screen.String(), "403") {
		t.Fatal(code, screen)
	}
	if code := h.command([]string{"connect", server.URL, "ABCD2345"}); code != 1 || !strings.Contains(screen.String(), "Refused") {
		t.Fatal(code, screen)
	}
	if code := h.command([]string{"run"}); code != 2 {
		t.Fatal(code)
	}
}

func TestHelperSaysItIsAnAssistant(t *testing.T) {
	s, server, _ := testSession(true)
	defer server.Close()
	asked := make(chan bool, 1)
	s.ask = func(_ context.Context, ai bool) bool { asked <- ai; return true }
	h, screen := testHelper(t)
	if code := h.command([]string{"connect", "-ai", server.URL, "ABCD2345"}); code != 0 || !<-asked {
		t.Fatal(code, screen)
	}
}
