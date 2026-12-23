// What the helper can ask of the session itself: whether it is still on, more time, and to end it.
package main

import (
	"context"
	"net/http"
	"runtime"
	"time"
)

const moreTime = 30 * time.Minute

// warnAt are the times left at which the person is warned, the shortest first.
var warnAt = []time.Duration{5 * time.Minute, 10 * time.Minute}

// warning gives the minutes to warn about when the time left has gone from before
// to now, or 0. More time raises what is left, so the warnings then come again.
func warning(before, now time.Duration) int {
	for _, at := range warnAt {
		if before > at && now <= at && now > 0 {
			return int(at / time.Minute)
		}
	}
	return 0
}

// last is the latest the access may be extended to.
func (s *session) last() time.Time { return s.started.Add(maxMinutes * time.Minute) }

// addTime moves the deadline on, but never past last. The caller holds s.mu.
func (s *session) addTime() {
	s.deadline = s.deadline.Add(moreTime)
	if s.deadline.After(s.last()) {
		s.deadline = s.last()
	}
	if s.timer != nil {
		s.timer.Reset(time.Until(s.deadline))
	}
	s.log.add("Access now ends at %s", s.deadline.Format("15:04"))
}

// keep is the person at this computer adding time, which needs nobody's approval.
func (s *session) keep() {
	over := s.over()
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case over:
	case s.deadline.IsZero():
		s.log.add("There is no time limit on this session")
	case !s.deadline.Before(s.last()):
		s.log.add("Access cannot last longer than 4 hours")
	default:
		s.addTime()
	}
}

// warn tells the person when access is about to end, until the session is over.
func (s *session) warn(every time.Duration) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	before := time.Until(s.ends())
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
		}
		deadline := s.ends()
		now := time.Until(deadline)
		if minutes := warning(before, now); minutes != 0 {
			hint := ""
			if deadline.Before(s.last()) {
				hint = " Type + and press Enter for 30 more."
			}
			s.log.add("%d minutes left.%s", minutes, hint)
		}
		before = now
	}
}

// allowed reports whether the request comes from the helper who was let in.
func (s *session) allowed(r *http.Request) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.token != "" && equal(r.Header.Get("X-Support-Token"), s.token)
}

func (s *session) ends() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.deadline
}

// timeUp reports whether the deadline has passed. A zero deadline means there is none.
func timeUp(deadline time.Time) bool { return !deadline.IsZero() && !time.Now().Before(deadline) }

func (s *session) over() bool { return s.ctx.Err() != nil || timeUp(s.ends()) }

// secondsLeft is -1 when there is no time limit. The caller holds s.mu.
func (s *session) secondsLeft() int {
	if s.deadline.IsZero() {
		return -1
	}
	return int(time.Until(s.deadline).Seconds())
}

func (s *session) connect(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code string `json:"code"`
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
	case s.asking:
		fail(w, 409, "they are being asked a question; try again when they have answered")
	default:
		// Someone already let in can be replaced, but only if the person says yes again.
		question := "Someone entered your code. Let them " + s.what + "?"
		if s.token != "" {
			question = "Someone entered your code again. Let them " + s.what + "? The earlier connection will be closed."
		}
		s.state, s.requestID, s.asking = "pending", secret(16), true
		reply(w, 200, map[string]string{"request_id": s.requestID})
		go s.decide(question)
	}
}

func (s *session) decide(question string) {
	yes := s.ask(s.ctx, question) && !s.over()
	if yes && s.input != nil {
		s.release() // nothing the earlier helper held stays pressed
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asking = false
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
		"seconds_left": s.secondsLeft(),
		"system":       runtime.GOOS + "/" + runtime.GOARCH,
		"shell":        shellName,
		"screen":       s.grab != nil,
		"control":      s.input != nil,
	})
}

// alive lets the helper's page notice that access has ended.
func (s *session) alive(w http.ResponseWriter, r *http.Request) {
	if !s.allowed(r) || s.over() {
		fail(w, 403, "access has ended")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	reply(w, 200, map[string]any{"seconds_left": s.secondsLeft(), "asking": s.asking,
		"system": runtime.GOOS + "/" + runtime.GOARCH, "shell": shellName,
		"screen": s.grab != nil, "control": s.input != nil})
}

// more asks the person for another half hour. The answer shows up in seconds_left.
func (s *session) more(w http.ResponseWriter, r *http.Request) {
	if !s.allowed(r) || s.over() {
		fail(w, 403, "access has ended")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.asking:
		fail(w, 409, "they are being asked a question already")
	case s.deadline.IsZero():
		fail(w, 409, "there is no time limit on this session")
	case !s.deadline.Before(s.last()):
		fail(w, 409, "access cannot last longer than 4 hours; start again after that")
	default:
		s.asking = true
		reply(w, 202, map[string]string{"state": "pending"})
		go s.extend()
	}
}

func (s *session) extend() {
	ctx, cancel := context.WithTimeout(s.ctx, 5*time.Minute)
	defer cancel()
	yes := s.ask(ctx, "Your helper asks for 30 more minutes. Allow it?") && !s.over()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asking = false
	if !yes {
		s.log.add("No extra time")
		return
	}
	s.addTime()
}

// end lets the helper finish, which closes the tunnel and stops the program.
func (s *session) end(w http.ResponseWriter, r *http.Request) {
	if !s.allowed(r) {
		fail(w, 403, "not allowed")
		return
	}
	s.mu.Lock()
	s.token = "" // nothing more is done for this helper
	s.mu.Unlock()
	s.log.add("The helper ended the session")
	reply(w, 200, map[string]string{"state": "ended"})
	if s.stop != nil {
		time.AfterFunc(500*time.Millisecond, s.stop) // once the reply has gone
	}
}
