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
	"slices"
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
	ask      func(ctx context.Context, question string) bool // asks the person at this computer
	run      func(context.Context, string, time.Duration) result

	mu        sync.Mutex
	wrong     int
	state     string // the latest request to connect: idle, pending, accepted or denied
	requestID string
	token     string // the helper who is in now
	asking    bool   // a question is on the screen
	what      string // what a helper is let do, in the question's words
	started   time.Time
	timer     *time.Timer // ends access at the deadline
	stop      func()      // ends access now
	browsed   time.Time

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
	mux.HandleFunc("POST /more", s.more)
	mux.HandleFunc("POST /end", s.end)
	mux.HandleFunc("GET /files", s.list)
	mux.HandleFunc("GET /file", s.download)
	mux.HandleFunc("POST /file", s.upload)
	mux.HandleFunc("POST /run", s.command)
	mux.HandleFunc("GET /screen", s.screen)
	mux.HandleFunc("GET /shot", s.picture)
	mux.HandleFunc("POST /input", s.control)
	files := page()
	for _, path := range []string{"GET /{$}", "GET /app.js", "GET /touch.js", "GET /files.js", "GET /style.css", "GET /agent.md"} {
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

func (s *session) command(w http.ResponseWriter, r *http.Request) {
	if !s.allowed(r) {
		fail(w, 403, "not allowed")
		return
	}
	var body struct {
		Command string  `json:"command"`
		Timeout int     `json:"timeout"`
		Folder  *string `json:"folder"` // run there, and say where it ended up
	}
	if !decode(w, r, &body) {
		return
	}
	s.running.Lock()
	defer s.running.Unlock()
	if s.over() {
		fail(w, 403, "access has ended")
		return
	}
	seconds := body.Timeout
	if seconds == 0 {
		seconds = 60
	}
	seconds = max(1, min(seconds, maxSeconds))
	command, mark := body.Command, ""
	if body.Folder != nil {
		mark = folderMark + secret(4)
		command = inFolder(shellName, *body.Folder, body.Command, mark)
	}
	switch {
	case body.Folder == nil || *body.Folder == "" && body.Command != "":
		s.log.add("COMMAND: %s", body.Command)
	case body.Command != "":
		s.log.add("COMMAND (in %s): %s", *body.Folder, body.Command)
	}
	res := s.run(s.ctx, command, time.Duration(seconds)*time.Second)
	if body.Folder != nil {
		res.Stdout, res.Folder = outcome(mark, res.Stdout)
		if res.Folder == "" {
			res.Folder = *body.Folder
		}
	}
	if body.Command != "" {
		s.log.add("  finished, exit code %d", res.ExitCode)
	}
	reply(w, 200, res)
}

// prompter asks the person yes or no. Anything typed before a question is asked
// is thrown away, so an early keypress cannot let someone in. A line with only +
// calls more at any time, and never answers a question.
func prompter(input io.Reader, more func()) func(context.Context, string) bool {
	lines := make(chan string)
	go func() {
		scanner := bufio.NewScanner(input)
		for scanner.Scan() {
			if strings.TrimSpace(scanner.Text()) == "+" {
				more()
				continue
			}
			select {
			case lines <- scanner.Text():
			default: // nobody is asking
			}
		}
		close(lines)
	}()
	return func(ctx context.Context, question string) bool {
		fmt.Printf("\n%s (y/n): ", question)
		select {
		case line := <-lines:
			answer := strings.ToLower(strings.TrimSpace(line))
			return answer == "y" || answer == "yes"
		case <-ctx.Done():
			return false
		}
	}
}

func start(minutes int, dir string, lan bool) error {
	if minutes == 0 && !lan {
		return errors.New("-minutes 0 (no time limit) works only in local mode: add -lan")
	}
	if minutes != 0 {
		minutes = max(1, min(minutes, maxMinutes))
	}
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

	var links []link
	var listeners []net.Listener
	var mark string
	var exited chan struct{} // closed if the tunnel stops; local mode has none
	ready := true
	if lan {
		if links, listeners, mark, err = listenLocal(localAddresses(), lanPort); err != nil {
			return err
		}
	} else {
		cloudflared, err := findCloudflared(stopped, dir)
		if err != nil {
			return err
		}
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return err
		}
		listeners = []net.Listener{listener}
		tunnel, err := openTunnel(stopped, cloudflared, "http://"+listener.Addr().String())
		if err != nil {
			return err
		}
		defer tunnel.close()
		links, exited = []link{{url: tunnel.url}}, tunnel.exited

		fmt.Println("Preparing your link. This can take a few minutes...")
		ready = waitForName(stopped, strings.TrimPrefix(tunnel.url, "https://"), 4*time.Minute, 5*time.Second)
		if stopped.Err() != nil {
			return nil
		}
		select {
		case <-exited:
			return errors.New("the Cloudflare tunnel stopped")
		default:
		}
	}

	what, allows := "control this computer", "do anything on this computer that you can"
	if grabScreen != nil {
		what, allows = "see your screen and control this computer", "see your screen and "+allows
	}
	missing := prepare()
	started := time.Now()
	length := time.Duration(minutes) * time.Minute
	ctx, cancel := context.WithCancel(stopped)
	defer cancel()
	var deadline time.Time // zero: no time limit
	var timer *time.Timer
	if minutes != 0 {
		deadline = started.Add(length)
		timer = time.AfterFunc(length, cancel)
		defer timer.Stop()
	}
	var s *session
	s = &session{ctx: ctx, deadline: deadline, code: newCode(), log: journal, what: what,
		started: started, timer: timer, stop: cancel, run: runCommand, grab: grabScreen, monitors: listMonitors, input: inputEvent, state: "idle"}
	s.ask = prompter(os.Stdin, func() { s.keep() })
	if s.input != nil {
		defer s.release()
	}
	server := &http.Server{Handler: s.handler(), ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout: 30 * time.Second, ErrorLog: log.New(io.Discard, "", 0)}
	defer server.Close()
	served := make(chan error, len(listeners))
	for _, listener := range listeners {
		go func() { served <- server.Serve(listener) }()
	}

	fmt.Printf("\n=== RSD remote shell desktop %s ===\n", version)
	fmt.Println("If you accept a helper, they can " + allows + ".")
	fmt.Println("Only give the link and code to someone you trust. Close this window to stop.")
	var urls []string
	for _, l := range links {
		urls = append(urls, l.url)
	}
	message := shareMessage(s.code[:4]+"-"+s.code[4:], urls...)
	heading := "Select these lines and send them to your helper:"
	if copyText(message) {
		heading = "Copied. Paste this to your helper:"
	}
	fmt.Printf("\n%s\n\n  %s\n", heading, strings.ReplaceAll(strings.TrimSpace(message), "\n", "\n  "))
	ends := fmt.Sprintf("Ends in %d minutes.", minutes)
	if minutes == 0 {
		ends = "No time limit: access lasts until you close this window."
		journal.add("No time limit")
	}
	fmt.Printf("\n  %s Log: %s\n\n", ends, logPath)
	if minutes != 0 {
		fmt.Printf("For 30 more minutes at any time, type + and press Enter.\n\n")
	}
	if !ready {
		fmt.Printf("If the link does not open yet, wait a minute and try it again.\n\n")
	}
	if lan {
		fmt.Print(localNotes(links, mark))
	}
	if missing != "" {
		fmt.Printf("%s\n\n", missing)
	}
	journal.add("Waiting for the helper")
	defer journal.add("Access ended")
	if minutes != 0 {
		go s.warn(time.Second)
	}

	select {
	case <-ctx.Done():
		if stopped.Err() == nil && timeUp(s.ends()) {
			journal.add("Time limit reached")
		}
	case <-exited:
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
	if len(os.Args) > 1 && (slices.Contains([]string{"connect", "shell", "gui", "run", "get", "put", "end"}, os.Args[1])) {
		h := helper{sessionFile: filepath.Join(home, ".rsd", "session.json"),
			out: os.Stdout, errOut: os.Stderr, wait: 5 * time.Minute, pause: 2 * time.Second, newLink: 4 * time.Minute}
		os.Exit(h.command(os.Args[1:]))
	}
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, usage+"\n\nOptions:")
		flag.PrintDefaults()
	}
	minutes := flag.Int("minutes", 60, "how long access lasts (at most 240; 0 for no limit, with -lan only)")
	dir := flag.String("dir", filepath.Join(home, ".rsd"), "folder for rsd.log and cloudflared")
	lan := flag.Bool("lan", os.Getenv("RSD_LAN") == "1", "no Cloudflare: be reached over the local network or Tailscale")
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
	if err := start(*minutes, *dir, *lan); err != nil {
		fmt.Fprintln(os.Stderr, "RSD:", err)
		os.Exit(1)
	}
}
