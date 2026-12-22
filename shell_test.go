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
	_, server, _ := testSession(true)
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
