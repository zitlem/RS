package main

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func lines(all ...string) func(string) (string, error) {
	return func(string) (string, error) {
		if len(all) == 0 {
			return "", io.EOF
		}
		line := all[0]
		all = all[1:]
		return line, nil
	}
}

func TestShellKeepsTheFolder(t *testing.T) {
	_, server, window := testSession(true)
	defer server.Close()
	h, screen := testHelper(t)
	if code := h.command([]string{"connect", server.URL, "ABCD2345"}); code != 0 {
		t.Fatal(screen)
	}
	folder := filepath.Join(t.TempDir(), "it's here")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	screen.Reset()
	quoted := `'` + strings.ReplaceAll(folder, `'`, `''`) + `'`
	if shellName != "powershell" {
		quoted = quoteSh(folder)
	}
	code, err := h.shell(lines("cd "+quoted, "echo marker-one > made-here.txt", "echo marker-two", "exit 3", "echo still-there", "exit"))
	if err != nil || code != 0 {
		t.Fatal(code, err, screen)
	}
	if _, err := os.Stat(filepath.Join(folder, "made-here.txt")); err != nil {
		t.Fatal("the folder was not kept:", err, screen)
	}
	got := screen.String()
	if !strings.Contains(got, "marker-two") || !strings.Contains(got, "still-there") || strings.Contains(got, folderMark) {
		t.Fatalf("%q", got)
	}
	// Their window shows what was typed, not the lines added around it.
	log := window.String()
	if !strings.Contains(log, "echo marker-two") || !strings.Contains(log, "it's here): exit 3") ||
		strings.Contains(log, folderMark) || strings.Contains(log, "trap ") || strings.Contains(log, "finally") {
		t.Fatal(log)
	}
}

func TestGUIHandsOverOnce(t *testing.T) {
	_, server, _ := testSession(true)
	defer server.Close()
	h, screen := testHelper(t)
	h.command([]string{"connect", server.URL, "ABCD2345"})

	old := openWindow
	defer func() { openWindow = old }()
	var first, second string
	stay := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	openWindow = func(address string) error {
		if strings.Contains(address, "token") {
			t.Error("the token is on the command line:", address)
		}
		for _, into := range []*string{&first, &second} {
			response, err := stay.Get(address)
			if err != nil {
				return err
			}
			response.Body.Close()
			*into = response.Header.Get("Location")
		}
		return nil
	}
	began := time.Now()
	if code, err := h.gui(); code != 0 || err != nil {
		t.Fatal(code, err, screen)
	}
	if !strings.HasPrefix(first, server.URL+"/#token=") || second != "" || time.Since(began) > 10*time.Second {
		t.Fatal(first, second)
	}
}

func TestPlainErrors(t *testing.T) {
	raw := "#< CLIXML\r\n<Objs Version=\"1.1.0.1\" xmlns=\"x\"><S S=\"Error\">nope : &lt;bad&gt;_x000D__x000A_</S><S S=\"Error\">At line:1_x000D__x000A_</S></Objs>"
	if got := plainErrors(raw); got != "nope : <bad>\nAt line:1\n" {
		t.Fatalf("%q", got)
	}
	if got := plainErrors("ordinary <Objs> text"); got != "ordinary <Objs> text" {
		t.Fatalf("%q", got)
	}
}

func TestConnectWaitsForANewLink(t *testing.T) {
	h, screen := testHelper(t)
	h.newLink = 200 * time.Millisecond
	code := h.command([]string{"connect", "http://nothing-here.invalid", "ABCD2345"})
	if code != 1 || !strings.Contains(screen.String(), "Waiting for the new link") {
		t.Fatal(code, screen)
	}
}
