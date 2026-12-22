// Mouse and keyboard: the helper's page sends what was done on its picture of the screen.
package main

import (
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxEvents = 200
	maxText   = 1000
)

// event is one thing the helper did.
type event struct {
	Type   string `json:"t"` // move, down, up, wheel, key or text
	X      int    `json:"x"` // where on the picture
	Y      int    `json:"y"`
	Button int    `json:"b"`  // 0 left, 1 middle, 2 right
	DX     int    `json:"dx"` // wheel turns, one notch is 120; up and right are positive
	DY     int    `json:"dy"`
	Code   string `json:"code"` // which key, as browsers name it
	Down   bool   `json:"down"`
	Text   string `json:"s"` // characters to type
}

func (e event) valid() bool {
	switch e.Type {
	case "move":
		return true
	case "down", "up":
		return e.Button >= 0 && e.Button <= 2
	case "wheel":
		return abs(e.DX) <= 1200 && abs(e.DY) <= 1200
	case "key":
		_, known := keyCode(e.Code)
		return known
	case "text":
		return len(e.Text) <= maxText
	}
	return false
}

func abs(n int) int { return max(n, -n) }

type key struct {
	virtual  uint16
	extended bool // Windows tells these apart from their number pad twins
}

var namedKeys = map[string]key{
	"Backspace": {0x08, false}, "Tab": {0x09, false}, "Enter": {0x0D, false}, "NumpadEnter": {0x0D, true},
	"ShiftLeft": {0xA0, false}, "ShiftRight": {0xA1, false}, "ControlLeft": {0xA2, false}, "ControlRight": {0xA3, true},
	"AltLeft": {0xA4, false}, "AltRight": {0xA5, true}, "MetaLeft": {0x5B, true}, "MetaRight": {0x5C, true},
	"ContextMenu": {0x5D, true}, "CapsLock": {0x14, false}, "Escape": {0x1B, false}, "Space": {0x20, false},
	"PageUp": {0x21, true}, "PageDown": {0x22, true}, "End": {0x23, true}, "Home": {0x24, true},
	"ArrowLeft": {0x25, true}, "ArrowUp": {0x26, true}, "ArrowRight": {0x27, true}, "ArrowDown": {0x28, true},
	"ScrollLock": {0x91, false}, "Pause": {0x13, false}, "Insert": {0x2D, true}, "Delete": {0x2E, true}, "PrintScreen": {0x2C, true},
	"Semicolon": {0xBA, false}, "Equal": {0xBB, false}, "Comma": {0xBC, false}, "Minus": {0xBD, false},
	"Period": {0xBE, false}, "Slash": {0xBF, false}, "Backquote": {0xC0, false}, "BracketLeft": {0xDB, false},
	"Backslash": {0xDC, false}, "BracketRight": {0xDD, false}, "Quote": {0xDE, false},
	"NumpadMultiply": {0x6A, false}, "NumpadAdd": {0x6B, false}, "NumpadSubtract": {0x6D, false},
	"NumpadDecimal": {0x6E, false}, "NumpadDivide": {0x6F, true},
}

// keyCode turns a browser's key name into the Windows key.
func keyCode(name string) (key, bool) {
	if k, ok := namedKeys[name]; ok {
		return k, true
	}
	if rest, ok := strings.CutPrefix(name, "Key"); ok && len(rest) == 1 && rest[0] >= 'A' && rest[0] <= 'Z' {
		return key{uint16(rest[0]), false}, true
	}
	for prefix, first := range map[string]uint16{"Digit": '0', "Numpad": 0x60} {
		if rest, ok := strings.CutPrefix(name, prefix); ok && len(rest) == 1 && rest[0] >= '0' && rest[0] <= '9' {
			return key{first + uint16(rest[0]-'0'), false}, true
		}
	}
	if rest, ok := strings.CutPrefix(name, "F"); ok {
		if n, err := strconv.Atoi(rest); err == nil && n >= 1 && n <= 12 {
			return key{0x70 + uint16(n-1), false}, true
		}
	}
	return key{}, false
}

// held remembers what is pressed, so nothing stays stuck when the session ends.
type held map[string]event

func (h held) note(e event) {
	switch e.Type {
	case "down":
		h["button"+strconv.Itoa(e.Button)] = e
	case "up":
		delete(h, "button"+strconv.Itoa(e.Button))
	case "key":
		if e.Down {
			h[e.Code] = e
		} else {
			delete(h, e.Code)
		}
	}
}

// narrate shows the person what an AI assistant is doing. Typed text is not
// repeated: it may be a password.
func (s *session) narrate(e event) {
	switch {
	case e.Type == "down":
		s.log.add("  AI clicked the %s button at %d, %d", [3]string{"left", "middle", "right"}[e.Button], e.X, e.Y)
	case e.Type == "wheel":
		s.log.add("  AI scrolled")
	case e.Type == "key" && e.Down:
		s.log.add("  AI pressed %s", e.Code)
	case e.Type == "text":
		s.log.add("  AI typed %d characters", utf8.RuneCountInString(e.Text))
	}
}

func (s *session) release() {
	s.typing.Lock()
	defer s.typing.Unlock()
	for _, e := range s.pressed {
		if e.Type == "down" {
			e.Type = "up"
		}
		e.Down = false
		s.input(e)
	}
	clear(s.pressed)
}

func (s *session) control(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	allowed := s.state == "accepted" && equal(r.Header.Get("X-Support-Token"), s.token)
	s.mu.Unlock()
	if !allowed {
		fail(w, 403, "not allowed")
		return
	}
	if s.input == nil {
		fail(w, 404, "control is not available on this system yet")
		return
	}
	var body struct {
		Events []event `json:"events"`
	}
	if !decode(w, r, &body) {
		return
	}
	if len(body.Events) > maxEvents {
		fail(w, 413, "too large")
		return
	}
	for _, e := range body.Events {
		if !e.valid() {
			fail(w, 400, "bad request")
			return
		}
	}
	s.typing.Lock() // keeps events in order
	defer s.typing.Unlock()
	if s.ctx.Err() != nil || !time.Now().Before(s.deadline) {
		fail(w, 403, "access has ended")
		return
	}
	// What is typed is not logged: it may be a password.
	if time.Since(s.typed) > 30*time.Second {
		s.log.add("Helper is using your mouse and keyboard")
	}
	s.typed = time.Now()
	if s.pressed == nil {
		s.pressed = held{}
	}
	for _, e := range body.Events {
		s.pressed.note(e)
		if s.ai {
			s.narrate(e)
		}
		if err := s.input(e); err != nil {
			fail(w, 503, err.Error())
			return
		}
	}
	reply(w, 200, map[string]int{"done": len(body.Events)})
}
