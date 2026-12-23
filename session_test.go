package main

import (
	"context"
	"image"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func letIn(t *testing.T, s *session, url string) string {
	t.Helper()
	status, body := call(t, "POST", url+"/connect", "", `{"code":"ABCD2345"}`)
	want(t, status, 200, body, "request_id")
	for range 200 {
		s.mu.Lock()
		asking := s.asking
		s.mu.Unlock()
		if !asking {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.token
}

func TestReconnectNeedsApprovalAndEndsTheOldOne(t *testing.T) {
	s, server, _ := testSession(true)
	defer server.Close()
	first := letIn(t, s, server.URL)
	var question string
	answer := false
	s.ask = func(_ context.Context, q string) bool { question = q; return answer }

	if now := letIn(t, s, server.URL); now != first || !strings.Contains(question, "again") {
		t.Fatal("a refusal must leave the helper who is in:", question)
	}
	status, body := call(t, "GET", server.URL+"/alive", first, "")
	want(t, status, 200, body, "seconds_left")

	answer = true
	second := letIn(t, s, server.URL)
	if second == first || second == "" {
		t.Fatal("no new token")
	}
	status, body = call(t, "GET", server.URL+"/alive", first, "")
	want(t, status, 403, body, "ended")
	status, body = call(t, "GET", server.URL+"/alive", second, "")
	want(t, status, 200, body, "seconds_left")
}

func TestMoreTime(t *testing.T) {
	s, server, _ := testSession(true)
	defer server.Close()
	token := letIn(t, s, server.URL)
	before := s.ends()
	status, body := call(t, "POST", server.URL+"/more", "wrong", "")
	want(t, status, 403, body, "ended")
	status, body = call(t, "POST", server.URL+"/more", token, "")
	want(t, status, 202, body, "pending")
	for range 200 {
		if s.ends().After(before) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if got := s.ends().Sub(before); got != 30*time.Minute {
		t.Fatal(got)
	}
	s.mu.Lock()
	s.deadline = s.started.Add(maxMinutes * time.Minute)
	s.mu.Unlock()
	status, body = call(t, "POST", server.URL+"/more", token, "")
	want(t, status, 409, body, "4 hours")
}

func TestEnd(t *testing.T) {
	s, server, _ := testSession(true)
	defer server.Close()
	stopped := make(chan bool, 1)
	s.stop = func() { stopped <- true }
	token := letIn(t, s, server.URL)
	status, body := call(t, "POST", server.URL+"/end", token, "")
	want(t, status, 200, body, "ended")
	status, body = call(t, "POST", server.URL+"/run", token, `{"command":"echo hi"}`)
	want(t, status, 403, body, "not allowed")
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("did not stop")
	}
}

func TestFiles(t *testing.T) {
	s, server, screen := testSession(true)
	defer server.Close()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	os.Mkdir(filepath.Join(home, "Downloads"), 0o755)
	os.WriteFile(filepath.Join(home, "note.txt"), []byte("theirs"), 0o644)

	for _, route := range []string{"/files", "/file?path=note.txt"} {
		status, body := call(t, "GET", server.URL+route, "", "")
		want(t, status, 403, body, "not allowed")
	}
	token := letIn(t, s, server.URL)
	status, body := call(t, "GET", server.URL+"/files", token, "")
	want(t, status, 200, body, `"name":"Downloads","dir":true`)
	status, body = call(t, "GET", server.URL+"/file?path=~/note.txt", token, "")
	want(t, status, 200, body, "theirs")
	status, body = call(t, "GET", server.URL+"/file?path=Downloads", token, "")
	want(t, status, 404, body, "not a file")

	for i, name := range []string{"a.txt", "a (1).txt"} {
		status, body = call(t, "POST", server.URL+"/file?name=a.txt", token, "mine")
		want(t, status, 200, body, "path")
		if got, err := os.ReadFile(filepath.Join(home, "Downloads", name)); err != nil || string(got) != "mine" {
			t.Fatal(i, err)
		}
	}
	for _, bad := range []string{"..%2Fescape", "a%2Fb", "..", "", "C%3Ax"} {
		status, body = call(t, "POST", server.URL+"/file?name="+bad, token, "x")
		want(t, status, 400, body, "not a file name")
	}
	if left, _ := filepath.Glob(filepath.Join(home, "Downloads", ".rsd-upload-*")); len(left) != 0 {
		t.Fatal("left behind:", left)
	}
	log := screen.String()
	if !strings.Contains(log, "took a copy") || !strings.Contains(log, "sent you a file") {
		t.Fatal(log)
	}

	// The same through the helper's commands.
	h, said := testHelper(t)
	if code := h.command([]string{"connect", server.URL, "ABCD2345"}); code != 0 {
		t.Fatal(said)
	}
	work := t.TempDir()
	saved := filepath.Join(work, "copy.txt")
	if code := h.command([]string{"get", "note.txt", saved}); code != 0 {
		t.Fatal(said)
	}
	if code := h.command([]string{"get", "note.txt", saved}); code != 1 {
		t.Fatal("wrote over a file")
	}
	if code := h.command([]string{"put", saved, "~"}); code != 0 {
		t.Fatal(said)
	}
	if got, _ := os.ReadFile(filepath.Join(home, "copy.txt")); string(got) != "theirs" {
		t.Fatalf("%q %s", got, said)
	}
}

func TestOneMonitor(t *testing.T) {
	s, server, _ := testSession(true)
	defer server.Close()
	s.grab = testPicture(300, 100)
	s.monitors = testMonitors()
	token := letIn(t, s, server.URL)
	request, _ := http.NewRequest("GET", server.URL+"/screen?full=1&monitor=2", nil)
	request.Header.Set("X-Support-Token", token)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	data, _ := io.ReadAll(response.Body)
	if response.Header.Get("X-Left") != "200" || response.Header.Get("X-Monitors") != "2" || data[1] != 100 || data[3] != 100 {
		t.Fatal(response.Header, data[:6])
	}
}

func testPicture(width, height int) func() (*image.RGBA, error) {
	return func() (*image.RGBA, error) { return image.NewRGBA(image.Rect(0, 0, width, height)), nil }
}

func testMonitors() func() []image.Rectangle {
	return func() []image.Rectangle {
		return []image.Rectangle{image.Rect(0, 0, 200, 100), image.Rect(200, 0, 300, 100)}
	}
}

func TestNoTimeLimit(t *testing.T) {
	s, server, _ := testSession(true)
	defer server.Close()
	s.deadline = time.Time{}
	token := letIn(t, s, server.URL)
	status, body := call(t, "GET", server.URL+"/alive", token, "")
	want(t, status, 200, body, `"seconds_left":-1`)
	status, body = call(t, "POST", server.URL+"/more", token, "")
	want(t, status, 409, body, "no time limit")
	if s.over() {
		t.Fatal("a session with no time limit is over")
	}
}

func TestNoTimeLimitNeedsLocalMode(t *testing.T) {
	err := start(0, t.TempDir(), false)
	if err == nil || !strings.Contains(err.Error(), "-lan") {
		t.Fatalf("got %v", err)
	}
}

func TestWarning(t *testing.T) {
	m := time.Minute
	for _, c := range []struct {
		before, now time.Duration
		want        int
	}{
		{11 * m, 10 * m, 10},
		{6 * m, 5 * m, 5},
		{9 * m, 8 * m, 0},
		{60 * m, 4 * m, 5}, // the computer slept
		{6 * m, -m, 0},
		{3 * m, 2 * m, 0}, // a session shorter than the warnings
	} {
		if got := warning(c.before, c.now); got != c.want {
			t.Errorf("warning(%v, %v) = %d, want %d", c.before, c.now, got, c.want)
		}
	}
}

func TestKeep(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := time.Now()
	s := &session{ctx: ctx, started: started, deadline: started.Add(time.Hour), log: &journal{file: io.Discard}}
	s.keep()
	if got := s.ends().Sub(started); got != 90*time.Minute {
		t.Fatalf("after one +: %v", got)
	}
	for range 10 {
		s.keep()
	}
	if got := s.ends().Sub(started); got != maxMinutes*time.Minute {
		t.Fatalf("past the limit: %v", got)
	}
	s.deadline = time.Time{}
	s.keep()
	if !s.ends().IsZero() {
		t.Fatal("a session without a limit got one")
	}
	s.deadline = started.Add(-time.Second)
	s.keep()
	if !s.over() {
		t.Fatal("an ended session was revived")
	}
}

func TestPlusNeverAnswers(t *testing.T) {
	reader, writer := io.Pipe()
	defer writer.Close()
	added := make(chan bool, 1)
	ask := prompter(reader, func() { added <- true })
	answer := make(chan bool)
	go func() { answer <- ask(context.Background(), "Let them in?") }()
	io.WriteString(writer, " + \n")
	<-added
	select {
	case <-answer:
		t.Fatal("+ answered the question")
	case <-time.After(100 * time.Millisecond):
	}
	io.WriteString(writer, "y\n")
	if !<-answer {
		t.Fatal("y after + was not heard")
	}
}
