package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

// A streamed command (POST /api/command with "stream": true) answers with
// one JSON object per line, in the order the command produced them:
//
//	{"stdout": "..."}                      output as it is written
//	{"stderr": "..."}
//	{"confirm": {"prompt": "...", "nonce": "..."}}
//	                                       the command waits; answer with
//	                                       POST /api/command/answer
//	{"done": {...}}                        the final response; its stdout and
//	                                       stderr hold only what was not
//	                                       streamed (a busy refusal, "cancelled")
//
// The command runs on the request's context: a client that goes away
// (ctrl-c on the CLI) cancels it, as with a non-streamed command.

type streamEvent struct {
	Stdout  string           `json:"stdout,omitempty"`
	Stderr  string           `json:"stderr,omitempty"`
	Confirm *confirmAsk      `json:"confirm,omitempty"`
	Done    *commandResponse `json:"done,omitempty"`
}

// confirmWait is how long a streamed command waits for an answer.
const confirmWait = 2 * time.Minute

// emitter writes events to one streamed response, flushing each.
type emitter struct {
	mu  sync.Mutex
	w   http.ResponseWriter
	rc  *http.ResponseController
	enc *json.Encoder
}

func (e *emitter) send(ev streamEvent) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.enc.Encode(ev) == nil {
		e.rc.Flush()
	}
}

// streamWriter turns one output stream into events. It holds back an
// incomplete UTF-8 sequence at the end of a write, so JSON never mangles a
// character split across writes, and counts what it sent.
type streamWriter struct {
	e       *emitter
	stderr  bool
	pending []byte
	sent    int
}

func (s *streamWriter) Write(p []byte) (int, error) {
	data := append(s.pending, p...)
	cut := len(data) - incompleteTail(data)
	if cut > 0 {
		ev := streamEvent{Stdout: string(data[:cut])}
		if s.stderr {
			ev = streamEvent{Stderr: ev.Stdout}
		}
		s.e.send(ev)
		s.sent += cut
	}
	s.pending = append([]byte(nil), data[cut:]...)
	return len(p), nil // a client that went away cancels the command instead
}

// incompleteTail is the length of a UTF-8 sequence cut off at the end of b.
func incompleteTail(b []byte) int {
	for i := 1; i <= 3 && i <= len(b); i++ {
		c := b[len(b)-i]
		switch {
		case c < 0x80:
			return 0
		case c >= 0xC0: // a lead byte
			need := 2
			if c >= 0xF0 {
				need = 4
			} else if c >= 0xE0 {
				need = 3
			}
			if need > i {
				return i
			}
			return 0
		}
	}
	return 0
}

// rest is what the stream did not send: an incomplete character it held
// back, then extra (what the response adds itself: "cancelled", a busy
// refusal). The command's own output was never kept (cmdOut).
func (s *streamWriter) rest(extra string) string {
	return string(s.pending) + extra
}

func (s *Server) streamCommand(w http.ResponseWriter, r *http.Request, args []string) {
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	e := &emitter{w: w, rc: http.NewResponseController(w), enc: json.NewEncoder(w)}
	e.rc.Flush()
	out, errw := &streamWriter{e: e}, &streamWriter{e: e, stderr: true}
	resp := s.runCommand(r.Context(), args, cmdIO{
		stdout: out, stderr: errw,
		ask: func(ctx context.Context, prompt string) (bool, error) {
			nonce, ch := s.answers.open()
			defer s.answers.close(nonce)
			e.send(streamEvent{Confirm: &confirmAsk{Prompt: prompt, Nonce: nonce}})
			t := time.NewTimer(confirmWait)
			defer t.Stop()
			select {
			case yes := <-ch:
				return yes, nil
			case <-ctx.Done():
				return false, ctx.Err()
			case <-t.C:
				return false, fmt.Errorf("no answer within %s", confirmWait)
			}
		},
	})
	resp.Stdout, resp.Stderr = out.rest(resp.Stdout), errw.rest(resp.Stderr)
	e.send(streamEvent{Done: &resp})
}

// answerStore holds the confirmations streamed commands are waiting on.
type answerStore struct {
	mu sync.Mutex
	m  map[string]chan bool
}

func (a *answerStore) open() (string, chan bool) {
	var b [16]byte
	rand.Read(b[:])
	n := hex.EncodeToString(b[:])
	ch := make(chan bool, 1)
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.m == nil {
		a.m = map[string]chan bool{}
	}
	a.m[n] = ch
	return n, ch
}

func (a *answerStore) close(nonce string) {
	a.mu.Lock()
	delete(a.m, nonce)
	a.mu.Unlock()
}

// answer delivers yes or no to the command waiting on nonce, once.
func (a *answerStore) answer(nonce string, yes bool) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	ch, ok := a.m[nonce]
	if ok {
		delete(a.m, nonce)
		ch <- yes
	}
	return ok
}

func (s *Server) handleAnswer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Nonce string `json:"nonce"`
		Yes   bool   `json:"yes"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&req); err != nil {
		apiError(w, http.StatusBadRequest, err)
		return
	}
	if !s.answers.answer(req.Nonce, req.Yes) {
		apiError(w, http.StatusNotFound, errors.New("no command is waiting on that confirmation (answered, timed out or cancelled)"))
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}
