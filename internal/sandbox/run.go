package sandbox

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

const (
	startLimit = 2 * time.Minute  // for the engine to start a container
	killLimit  = 20 * time.Second // for a killed container to go away
	diskEvery  = 500 * time.Millisecond
)

var errDiskFull = errors.New("stopped a container because the disk of its work directory is almost full")

// Run runs one command in a new container and removes the container.
//
// When Spec.Timeout passes, the Outcome has TimedOut set, ExitCode -1 and the
// output so far. When ctx ends, the same Outcome comes together with ctx's
// error, because an interrupted run says nothing about the program.
func (e *engine) Run(ctx context.Context, spec Spec) (Outcome, error) {
	s, err := spec.withDefaults()
	if err != nil {
		return Outcome{}, fmt.Errorf("sandbox: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return Outcome{}, err
	}
	var id [8]byte
	rand.Read(id[:])
	name := fmt.Sprintf("whichver-%d-%s", os.Getpid(), hex.EncodeToString(id[:]))
	out, err := e.run(ctx, s, name)
	if err != nil && ctx.Err() == nil {
		err = fmt.Errorf("%s: %w", e.Name(), err)
	}
	return out, err
}

func (e *engine) run(ctx context.Context, s Spec, name string) (Outcome, error) {
	var w *watch
	if e.podman {
		w = newWatch() // stays silent; the state is asked for instead
		defer e.discard(context.WithoutCancel(ctx), name)
	} else {
		w = e.events.add(name)
		defer e.events.remove(name)
	}

	cmd := e.prepare(e.args(s, name)...)
	stdout, stderr := newCapture(s.MaxOutput), newCapture(s.MaxOutput)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if s.Network && len(e.proxy) > 0 {
		r, pw, err := os.Pipe()
		if err != nil {
			return Outcome{}, err
		}
		defer r.Close()
		go func() {
			io.WriteString(pw, strings.Join(e.proxy, "\n")+"\n")
			pw.Close()
		}()
		cmd.ExtraFiles = []*os.File{r}
	}
	disk := watchDisk(s.Mounts)
	began := time.Now()
	if err := cmd.Start(); err != nil {
		return Outcome{}, err
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()

	limit := time.NewTimer(startLimit)
	defer limit.Stop()
	if e.podman {
		limit.Reset(s.Timeout)
	}
	diskTick := time.NewTicker(diskEvery)
	defer diskTick.Stop()

	var stopped error // why we ended the container
	var werr error    // how the client ended
	started, died := w.started, w.died
	for running := true; running && stopped == nil; {
		select {
		case werr = <-exited:
			running = false
		case <-ctx.Done():
			stopped = ctx.Err()
		case <-started:
			started = nil
			limit.Reset(s.Timeout)
		case <-died:
			// Only the client's exit is missing now.
			started, died = nil, nil
			limit.Reset(startLimit)
		case <-limit.C:
			switch {
			case e.podman:
				st, err := e.state(name)
				if left := s.Timeout - time.Since(st.StartedAt); err == nil && !st.StartedAt.IsZero() && left > 0 {
					limit.Reset(left)
				} else if (err != nil || st.StartedAt.IsZero()) && time.Since(began) < startLimit {
					limit.Reset(200 * time.Millisecond)
				} else if err != nil || st.StartedAt.IsZero() {
					stopped = errors.New("the container did not start")
				} else {
					stopped = context.DeadlineExceeded
				}
			case started != nil:
				stopped = errors.New("the container did not start")
			case died == nil:
				stopped = errors.New("the client hangs although the container has ended")
			default:
				stopped = context.DeadlineExceeded
			}
		case <-diskTick.C:
			if disk.low() {
				stopped = errDiskFull
			}
		}
	}

	if stopped != nil {
		if err := e.kill(cmd, name, exited); err != nil {
			return Outcome{}, err
		}
	}
	o := Outcome{
		Stdout: stdout.bytes(), Stderr: stderr.bytes(),
		Truncated: stdout.truncated() || stderr.truncated(),
		Duration:  time.Since(began),
	}
	end, ok := e.ending(w, name, stopped == nil)
	if ok {
		o.ExitCode, o.OOMKilled = end.code, end.oom
		if end.took > 0 {
			o.Duration = end.took
		}
	}
	switch {
	case ctx.Err() != nil && stopped != nil:
		o.TimedOut, o.ExitCode = true, -1
		return o, ctx.Err()
	case stopped == context.DeadlineExceeded:
		o.TimedOut, o.ExitCode = true, -1
		return o, nil
	case stopped != nil:
		return Outcome{}, stopped
	case !ok:
		// No program ran, or nobody can tell how it ended. All of stderr is
		// the client's own if the container never started.
		msg := clean(string(o.Stderr))
		if msg == "" && werr != nil {
			msg = werr.Error()
		}
		return Outcome{}, fmt.Errorf("could not run the container: %s", msg)
	}
	return o, nil
}

// ending is how a container's main process ended.
type ending struct {
	code int
	oom  bool
	took time.Duration
}

// ending reports how the container ended, and false if it never started or the
// engine lost it. The client's own exit code cannot tell these apart from a
// program that exits with 125.
func (e *engine) ending(w *watch, name string, wait bool) (ending, bool) {
	if e.podman {
		st, err := e.state(name)
		if err != nil || st.StartedAt.IsZero() || st.Running || st.FinishedAt.IsZero() {
			return ending{}, false
		}
		// The end comes from a coarser clock and can seem to be before the start.
		return ending{st.ExitCode, st.OOMKilled, max(st.FinishedAt.Sub(st.StartedAt), 0)}, true
	}
	patience := 3 * time.Second
	if !wait {
		patience = 200 * time.Millisecond
	}
	select {
	case <-w.died:
	case <-time.After(patience):
		return ending{}, false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.startNano == 0 { // the engine reports failed starts as died, too
		return ending{}, false
	}
	return ending{w.code, w.oom, time.Duration(w.diedNano - w.startNano)}, true
}

type podmanState struct {
	Running, OOMKilled    bool
	ExitCode              int
	StartedAt, FinishedAt time.Time
}

func (e *engine) state(name string) (podmanState, error) {
	var st podmanState
	ctx, cancel := context.WithTimeout(context.Background(), killLimit)
	defer cancel()
	b, err := e.command(ctx, "container", "inspect", "--format", "{{json .State}}", name)
	if err == nil {
		err = json.Unmarshal(b, &st)
	}
	return st, err
}

// kill ends the container and its client. The client is left alone at first:
// it may still be creating the container, and killing it halfway would leave
// one behind.
func (e *engine) kill(cmd *exec.Cmd, name string, exited <-chan error) error {
	ctx, cancel := context.WithTimeout(context.Background(), killLimit)
	defer cancel()
	for ctx.Err() == nil {
		_, _ = e.command(ctx, "kill", name)
		select {
		case <-exited:
			return nil
		case <-time.After(300 * time.Millisecond):
		case <-ctx.Done():
		}
	}
	cmd.Process.Kill()
	<-exited
	ctx, cancel = context.WithTimeout(context.Background(), killLimit)
	defer cancel()
	if err := e.discard(ctx, name); err != nil {
		return fmt.Errorf("could not remove container %s, it may still be running: %w", name, err)
	}
	return nil
}

// discard removes a container, running or not. One that is gone is fine.
func (e *engine) discard(ctx context.Context, name string) error {
	ctx, cancel := context.WithTimeout(ctx, killLimit)
	defer cancel()
	a := []string{"rm", "-f", "-v"}
	if e.podman {
		a = append(a, "-t", "0") // do not ask politely first
	}
	_, err := e.command(ctx, append(a, name)...)
	if err != nil && gone(err) {
		return nil
	}
	return err
}

func gone(err error) bool {
	m := strings.ToLower(err.Error())
	return strings.Contains(m, "no such container") || strings.Contains(m, "no container with") ||
		strings.Contains(m, "already in progress")
}
