// RSD: attended remote support. A temporary link, a one-time code, and an Accept prompt.
//
// Nothing can be run until the person at this computer types y. Every command is shown
// in their window and saved to rsd.log. Closing the window ends the access.
// Installs no service and does not start with the system.
package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
)

const (
	maxBody    = 100000
	maxOutput  = 200000
	maxWrong   = 10
	maxMinutes = 240
	maxSeconds = 90 // Cloudflare gives up near 100 s
	alphabet   = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"
)

var version = "dev"

// journal shows every line in the window and saves it to the log file.
type journal struct {
	mu   sync.Mutex
	file io.Writer
}

func (j *journal) add(format string, args ...any) {
	// Control characters are removed so nothing sent from outside can hide what is on screen.
	text := strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && (unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)) {
			return '?'
		}
		return r
	}, fmt.Sprintf(format, args...))
	line := time.Now().Format("15:04:05") + "  " + text
	j.mu.Lock()
	defer j.mu.Unlock()
	fmt.Println(line)
	fmt.Fprintln(j.file, line)
}

func secret(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func newCode() string {
	var code []byte
	one := make([]byte, 1)
	for len(code) < 8 {
		if _, err := rand.Read(one); err != nil {
			panic(err)
		}
		if one[0] < 248 { // 248 = 8 * 31, so no bias
			code = append(code, alphabet[one[0]%31])
		}
	}
	return string(code)
}

func cleanCode(s string) string {
	return strings.Map(func(r rune) rune {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			return r
		}
		return -1
	}, strings.ToUpper(s))
}

func equal(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

// session is one run of the tool: one code, at most one helper.
type session struct {
	ctx      context.Context // ends at the time limit or when the window closes
	deadline time.Time
	code     string
	log      *journal
	ask      func(ctx context.Context, ai bool) bool // asks the person at this computer
	run      func(context.Context, string, time.Duration) result

	mu        sync.Mutex
	wrong     int
	state     string // idle, pending, accepted or denied
	requestID string
	token     string
	ai        bool // the helper said it is an AI assistant

	running sync.Mutex // one command at a time

	grab     func() (*image.RGBA, error) // nil where screen view is not available
	viewing  sync.Mutex                  // guards shown and viewed
	shown    *image.RGBA                 // what the helper's page has now
	monitors func() []image.Rectangle    // the main one first
	viewed   time.Time

	input   func(event) error // nil where control is not available
	typing  sync.Mutex        // guards pressed and typed
	pressed held
	typed   time.Time
}

func reply(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}

func fail(w http.ResponseWriter, status int, message string) {
	reply(w, status, map[string]string{"error": message})
}

func (s *session) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /connect", s.connect)
	mux.HandleFunc("GET /connect/{id}", s.status)
	mux.HandleFunc("GET /alive", s.alive)
	mux.HandleFunc("POST /run", s.command)
	mux.HandleFunc("GET /screen", s.screen)
	mux.HandleFunc("GET /shot", s.picture)
	mux.HandleFunc("POST /input", s.control)
	files := page()
	for _, path := range []string{"GET /{$}", "GET /app.js", "GET /touch.js", "GET /style.css", "GET /agent.md"} {
		mux.Handle(path, files)
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) { fail(w, 404, "not found") })
	return mux
}

func decode(w http.ResponseWriter, r *http.Request, into any) bool {
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(into)
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		fail(w, 413, "too large")
	case err != nil:
		fail(w, 400, "bad request")
	}
	return err == nil
}

func (s *session) connect(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code      string `json:"code"`
		Assistant bool   `json:"assistant"`
	}
	if !decode(w, r, &body) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.wrong >= maxWrong:
		fail(w, 429, "too many wrong codes; restart the tool")
	case !equal(cleanCode(body.Code), s.code):
		s.wrong++
		fail(w, 403, "wrong code")
	case s.state == "accepted" || s.state == "pending":
		fail(w, 409, "someone is already connected")
	default:
		s.state, s.requestID, s.ai = "pending", secret(16), body.Assistant
		reply(w, 200, map[string]string{"request_id": s.requestID})
		go s.decide(body.Assistant)
	}
}

func (s *session) decide(ai bool) {
	yes := s.ask(s.ctx, ai) && s.ctx.Err() == nil && time.Now().Before(s.deadline)
	s.mu.Lock()
	defer s.mu.Unlock()
	if yes {
		s.state, s.token = "accepted", secret(32)
		s.log.add("Helper ACCEPTED")
	} else {
		s.state = "denied"
		s.log.add("Helper refused")
	}
}

func (s *session) status(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// The request id is secret and known only to whoever sent the right code.
	if s.requestID == "" || !equal(r.PathValue("id"), s.requestID) {
		fail(w, 404, "not found")
		return
	}
	if s.state != "accepted" {
		reply(w, 200, map[string]string{"state": s.state})
		return
	}
	reply(w, 200, map[string]any{
		"state":        s.state,
		"token":        s.token,
		"seconds_left": int(time.Until(s.deadline).Seconds()),
		"system":       runtime.GOOS + "/" + runtime.GOARCH,
		"shell":        shellName,
		"screen":       s.grab != nil,
		"control":      s.input != nil,
	})
}

// alive lets the helper's page notice that access has ended.
func (s *session) alive(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	allowed := s.state == "accepted" && equal(r.Header.Get("X-Support-Token"), s.token)
	s.mu.Unlock()
	if !allowed || s.ctx.Err() != nil || !time.Now().Before(s.deadline) {
		fail(w, 403, "access has ended")
		return
	}
	reply(w, 200, map[string]int{"seconds_left": int(time.Until(s.deadline).Seconds())})
}

func (s *session) command(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	allowed := s.state == "accepted" && equal(r.Header.Get("X-Support-Token"), s.token)
	s.mu.Unlock()
	if !allowed {
		fail(w, 403, "not allowed")
		return
	}
	var body struct {
		Command string `json:"command"`
		Timeout int    `json:"timeout"`
	}
	if !decode(w, r, &body) {
		return
	}
	s.running.Lock()
	defer s.running.Unlock()
	if s.ctx.Err() != nil || !time.Now().Before(s.deadline) {
		fail(w, 403, "access has ended")
		return
	}
	seconds := body.Timeout
	if seconds == 0 {
		seconds = 60
	}
	seconds = max(1, min(seconds, maxSeconds))
	s.log.add("COMMAND: %s", body.Command)
	res := s.run(s.ctx, body.Command, time.Duration(seconds)*time.Second)
	s.log.add("  finished, exit code %d", res.ExitCode)
	reply(w, 200, res)
}

// prompter returns the Accept question. Anything typed before the question is
// asked is thrown away, so an early keypress cannot let someone in.
func prompter(input io.Reader, what string) func(context.Context, bool) bool {
	lines := make(chan string)
	go func() {
		scanner := bufio.NewScanner(input)
		for scanner.Scan() {
			select {
			case lines <- scanner.Text():
			default: // nobody is asking
			}
		}
		close(lines)
	}()
	return func(ctx context.Context, ai bool) bool {
		who, them := "Someone", "them"
		if ai {
			who, them = "An AI assistant", "it"
		}
		fmt.Printf("\n%s entered your code. Let %s %s? (y/n): ", who, them, what)
		select {
		case line := <-lines:
			answer := strings.ToLower(strings.TrimSpace(line))
			return answer == "y" || answer == "yes"
		case <-ctx.Done():
			return false
		}
	}
}

func start(minutes int, dir string) error {
	minutes = max(1, min(minutes, maxMinutes))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	logPath := filepath.Join(dir, "rsd.log")
	logFile, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer logFile.Close()
	journal := &journal{file: logFile}

	// Ctrl+C, or the window closing.
	stopped, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()

	cloudflared, err := findCloudflared(stopped, dir)
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer listener.Close()

	tunnel, err := openTunnel(stopped, cloudflared, "http://"+listener.Addr().String())
	if err != nil {
		return err
	}
	defer tunnel.close()

	what, allows := "control this computer", "do anything on this computer that you can"
	if grabScreen != nil {
		what, allows = "see your screen and control this computer", "see your screen and "+allows
	}
	var missing string
	if grabScreen != nil {
		missing = prepare()
	}
	deadline := time.Now().Add(time.Duration(minutes) * time.Minute)
	ctx, cancel := context.WithDeadline(stopped, deadline)
	defer cancel()
	s := &session{ctx: ctx, deadline: deadline, code: newCode(), log: journal,
		ask: prompter(os.Stdin, what), run: runCommand, grab: grabScreen, monitors: listMonitors, input: inputEvent, state: "idle"}
	if s.input != nil {
		defer s.release()
	}
	server := &http.Server{Handler: s.handler(), ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout: 30 * time.Second, ErrorLog: log.New(io.Discard, "", 0)}
	defer server.Close()
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()

	fmt.Printf("\n=== RSD remote shell desktop %s ===\n", version)
	fmt.Println("If you accept a helper, they can " + allows + ".")
	fmt.Println("Only give the link and code to someone you trust. Close this window to stop.")
	message := shareMessage(tunnel.url, s.code[:4]+"-"+s.code[4:])
	heading := "Select these lines and send them to your helper:"
	if copyText(message) {
		heading = "Copied. Paste this to your helper:"
	}
	fmt.Printf("\n%s\n\n  %s\n", heading, strings.ReplaceAll(strings.TrimSpace(message), "\n", "\n  "))
	fmt.Printf("\n  Ends in %d minutes. Log: %s\n\n", minutes, logPath)
	if missing != "" {
		fmt.Printf("%s\n\n", missing)
	}
	journal.add("Waiting for the helper")
	defer journal.add("Access ended")

	select {
	case <-ctx.Done():
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			journal.add("Time limit reached")
		}
	case <-tunnel.exited:
		err = errors.New("the Cloudflare tunnel stopped")
	case err = <-served:
	}
	if stopped.Err() != nil { // Ctrl+C reaches cloudflared too; that is not a failure
		err = nil
	}
	cancel()         // stops a command that is still running
	s.running.Lock() // and waits until it is gone
	return err
}

func main() {
	home, _ := os.UserHomeDir()
	if len(os.Args) == 2 && os.Args[1] == "mcp" {
		if err := newAssistant().serve(os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "RSD:", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && (os.Args[1] == "connect" || os.Args[1] == "run") {
		h := helper{sessionFile: filepath.Join(home, ".rsd", "session.json"),
			out: os.Stdout, errOut: os.Stderr, wait: 5 * time.Minute, pause: 2 * time.Second}
		os.Exit(h.command(os.Args[1:]))
	}
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, usage+"\n\nOptions:")
		flag.PrintDefaults()
	}
	minutes := flag.Int("minutes", 60, "how long access lasts (at most 240)")
	dir := flag.String("dir", filepath.Join(home, ".rsd"), "folder for rsd.log and cloudflared")
	showVersion := flag.Bool("version", false, "print the version")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}
	if flag.NArg() > 0 {
		flag.Usage()
		os.Exit(2)
	}
	if err := start(*minutes, *dir); err != nil {
		fmt.Fprintln(os.Stderr, "RSD:", err)
		os.Exit(1)
	}
}
