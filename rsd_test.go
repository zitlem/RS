package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"
)

func testSession(accept bool) (*session, *httptest.Server, *strings.Builder) {
	screen := &strings.Builder{}
	s := &session{ctx: context.Background(), deadline: time.Now().Add(time.Minute), code: "ABCD2345",
		log: &journal{file: screen}, state: "idle", run: runCommand,
		ask: func(context.Context, bool) bool { return accept }}
	return s, httptest.NewServer(s.handler()), screen
}

func call(t *testing.T, method, url, token, body string) (int, string) {
	t.Helper()
	request, _ := http.NewRequest(method, url, strings.NewReader(body))
	request.Header.Set("X-Support-Token", token)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	data, _ := io.ReadAll(response.Body)
	return response.StatusCode, string(data)
}

func want(t *testing.T, status, wantStatus int, body, part string) {
	t.Helper()
	if status != wantStatus || !strings.Contains(body, part) {
		t.Fatalf("got %d %s, want %d containing %q", status, body, wantStatus, part)
	}
}

func waitState(t *testing.T, s *session, state string) {
	t.Helper()
	for range 200 {
		s.mu.Lock()
		now := s.state
		s.mu.Unlock()
		if now == state {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("never became %s", state)
}

func TestAcceptThenRun(t *testing.T) {
	s, server, screen := testSession(true)
	defer server.Close()

	status, body := call(t, "POST", server.URL+"/run", "", `{"command":"echo hi"}`)
	want(t, status, 403, body, "not allowed")
	status, body = call(t, "POST", server.URL+"/connect", "", `{"code":"abcd-2345"}`)
	want(t, status, 200, body, "request_id")
	waitState(t, s, "accepted")
	status, body = call(t, "GET", server.URL+"/connect/"+s.requestID, "", "")
	want(t, status, 200, body, s.token)
	status, body = call(t, "GET", server.URL+"/connect/wrong", "", "")
	want(t, status, 404, body, "not found")
	status, body = call(t, "POST", server.URL+"/connect", "", `{"code":"ABCD2345"}`)
	want(t, status, 409, body, "already connected")
	status, body = call(t, "POST", server.URL+"/run", "nope", `{"command":"echo hi"}`)
	want(t, status, 403, body, "not allowed")
	status, body = call(t, "POST", server.URL+"/run", s.token, `{"command":"echo hi"}`)
	want(t, status, 200, body, `"stdout":"hi`)
	status, body = call(t, "POST", server.URL+"/run", s.token, `{"command":"`+strings.Repeat("a", maxBody)+`"}`)
	want(t, status, 413, body, "too large")
	if !strings.Contains(screen.String(), "COMMAND: echo hi") {
		t.Fatal("command was not logged:", screen)
	}

	status, body = call(t, "GET", server.URL+"/alive", s.token, "")
	want(t, status, 200, body, "seconds_left")

	s.deadline = time.Now()
	status, body = call(t, "GET", server.URL+"/alive", s.token, "")
	want(t, status, 403, body, "ended")
	status, body = call(t, "POST", server.URL+"/run", s.token, `{"command":"echo late"}`)
	want(t, status, 403, body, "ended")
}

func TestRefused(t *testing.T) {
	s, server, _ := testSession(false)
	defer server.Close()
	call(t, "POST", server.URL+"/connect", "", `{"code":"ABCD2345"}`)
	waitState(t, s, "denied")
	status, body := call(t, "POST", server.URL+"/run", "", `{"command":"echo hi"}`)
	want(t, status, 403, body, "not allowed")
}

func TestWrongCodesLockOut(t *testing.T) {
	_, server, _ := testSession(true)
	defer server.Close()
	for range maxWrong {
		status, body := call(t, "POST", server.URL+"/connect", "", `{"code":"WRONG222"}`)
		want(t, status, 403, body, "wrong code")
	}
	status, body := call(t, "POST", server.URL+"/connect", "", `{"code":"ABCD2345"}`)
	want(t, status, 429, body, "too many")
}

func TestCommands(t *testing.T) {
	exit := "echo out; echo err >&2; exit 3"
	sleep := "sleep 30"
	if runtime.GOOS == "windows" {
		exit = "Write-Output out; [Console]::Error.WriteLine('err'); exit 3"
		sleep = "Start-Sleep 30"
	}
	res := runCommand(context.Background(), exit, 30*time.Second)
	if res.ExitCode != 3 || res.TimedOut || !strings.Contains(res.Stdout, "out") || !strings.Contains(res.Stderr, "err") {
		t.Fatalf("%+v", res)
	}
	began := time.Now()
	res = runCommand(context.Background(), sleep, time.Second)
	if !res.TimedOut || res.ExitCode != 1 || time.Since(began) > 15*time.Second {
		t.Fatalf("%+v after %s", res, time.Since(began))
	}
}

func TestLogHidesControlCharacters(t *testing.T) {
	screen := &strings.Builder{}
	(&journal{file: screen}).add("a\x1b[2Kb\rc\u202Ed")
	if got := screen.String(); !strings.Contains(got, "a?[2Kb?c?d") {
		t.Fatalf("%q", got)
	}
}

func TestEarlyTypingDoesNotAccept(t *testing.T) {
	reader, writer := io.Pipe()
	defer writer.Close()
	ask := prompter(reader, "in")
	io.WriteString(writer, "y\n") // typed before anyone connected
	time.Sleep(50 * time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if ask(ctx, false) {
		t.Fatal("accepted from an early keypress")
	}
}

func TestNewCodeAndLink(t *testing.T) {
	code := newCode()
	if len(code) != 8 || cleanCode(code) != code {
		t.Fatal(code)
	}
	text := "https://api.trycloudflare.com/tunnel ... |  https://a-b-c.trycloudflare.com  |"
	if got := findLink(text); got != "https://a-b-c.trycloudflare.com" {
		t.Fatal(got)
	}
}

func TestPage(t *testing.T) {
	_, server, _ := testSession(true)
	defer server.Close()
	for path, part := range map[string]string{"/": "Enter the code", "/app.js": "X-Support-Token", "/touch.js": "Touchpad", "/agent.md": "X-Support-Token", "/style.css": "color-scheme"} {
		status, body := call(t, "GET", server.URL+path, "", "")
		want(t, status, 200, body, part)
	}
	status, body := call(t, "GET", server.URL+"/nothing", "", "")
	want(t, status, 404, body, "not found")
}

func TestShareMessage(t *testing.T) {
	got := shareMessage("https://a-b.trycloudflare.com", "ABCD-2345")
	want := "https://a-b.trycloudflare.com\nCode: ABCD-2345\nAI helper: read https://a-b.trycloudflare.com/agent.md first\n"
	if got != want {
		t.Fatalf("%q", got)
	}
}
