package sandbox

import (
	"bufio"
	"encoding/json"
	"os/exec"
	"strconv"
	"sync"
	"time"
)

// watch follows one docker container.
type watch struct {
	started, died chan struct{} // closed when it happens

	mu        sync.Mutex
	startNano int64
	diedNano  int64
	code      int
	oom       bool
}

func newWatch() *watch {
	return &watch{started: make(chan struct{}), died: make(chan struct{})}
}

// eventStream is one `docker events` process shared by all running containers.
// Only the daemon's events tell reliably whether a container started, how its
// process ended and whether it ran out of memory; with --rm there is nothing
// left to inspect afterwards.
type eventStream struct {
	e       *engine
	mu      sync.Mutex
	watches map[string]*watch
	quit    chan struct{} // ends the current stream
	ended   chan struct{} // closed when that has happened
}

func (s *eventStream) add(name string) *watch {
	s.mu.Lock()
	defer s.mu.Unlock()
	w := newWatch()
	if s.watches == nil {
		s.watches = map[string]*watch{}
	}
	s.watches[name] = w
	if s.quit == nil {
		s.quit, s.ended = make(chan struct{}), make(chan struct{})
		go s.follow(s.quit, s.ended)
	}
	return w
}

func (s *eventStream) remove(name string) {
	s.mu.Lock()
	delete(s.watches, name)
	var ended chan struct{}
	if len(s.watches) == 0 && s.quit != nil {
		close(s.quit)
		s.quit, ended = nil, s.ended
	}
	s.mu.Unlock()
	if ended != nil {
		<-ended // whichver may exit right after this
	}
}

func (s *eventStream) follow(quit, ended chan struct{}) {
	defer close(ended)
	for {
		s.stream(quit)
		select {
		case <-quit:
			return
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func (s *eventStream) stream(quit chan struct{}) {
	// The daemon replays recent events since the given time, so nothing is
	// lost while the stream starts. The end limits how long the client can
	// outlive a killed whichver.
	cmd := s.e.prepare("events",
		"--since=1", "--until="+strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10),
		"--filter=type=container", "--filter=label="+ownerLabel+"="+ownerID(),
		"--filter=event=start", "--filter=event=oom", "--filter=event=die",
		"--format={{json .}}")
	dieWithParent(cmd) // if that hits too early, follow reconnects
	out, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return
	}
	done := make(chan struct{})
	defer close(done)
	go func(cmd *exec.Cmd) {
		select {
		case <-quit:
			cmd.Process.Kill()
		case <-done:
		}
	}(cmd)
	sc := bufio.NewScanner(out)
	sc.Buffer(nil, 4<<20)
	for sc.Scan() {
		s.event(sc.Bytes())
	}
	cmd.Process.Kill()
	cmd.Wait()
}

func (s *eventStream) event(line []byte) {
	var ev struct {
		Action string
		Actor  struct {
			Attributes struct {
				Name     string `json:"name"`
				ExitCode string `json:"exitCode"`
			}
		}
		TimeNano int64 `json:"timeNano"`
	}
	if json.Unmarshal(line, &ev) != nil {
		return
	}
	s.mu.Lock()
	w := s.watches[ev.Actor.Attributes.Name]
	s.mu.Unlock()
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	switch ev.Action { // may repeat after a reconnect
	case "start":
		if w.startNano == 0 {
			w.startNano = ev.TimeNano
			close(w.started)
		}
	case "oom":
		w.oom = true
	case "die":
		code, err := strconv.Atoi(ev.Actor.Attributes.ExitCode)
		if err == nil && w.diedNano == 0 {
			w.code, w.diedNano = code, ev.TimeNano
			close(w.died)
		}
	}
}
