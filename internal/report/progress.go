package report

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kubaleroy/whichver/internal/model"
)

// Progress shows how far a run is. Its methods may be called from several
// goroutines.
type Progress struct {
	mu     sync.Mutex
	w      io.Writer
	tty    bool
	total  int
	width  int
	now    func() time.Time
	start  time.Time
	done   int
	run    int // results that were neither cached nor skipped, for the estimate
	count  map[model.Verdict]int
	status string
	last   time.Time // last plain line
	lastN  int       // done at that time
	ended  bool
	stop   chan struct{}
}

// NewProgress returns a view that redraws in place when tty is true, and
// writes plain lines now and then otherwise. total is the number of releases.
func NewProgress(w io.Writer, tty bool, total int) *Progress {
	p := newProgress(w, tty, total, time.Now)
	if tty {
		go p.tick()
	}
	return p
}

func newProgress(w io.Writer, tty bool, total int, now func() time.Time) *Progress {
	p := &Progress{
		w: w, tty: tty, total: total, now: now, start: now(), width: 79,
		count: map[model.Verdict]int{}, stop: make(chan struct{}),
	}
	if n, err := strconv.Atoi(os.Getenv("COLUMNS")); err == nil && n >= 20 && n <= 1000 {
		p.width = n - 1
	}
	return p
}

func (p *Progress) tick() {
	t := time.NewTicker(150 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-p.stop:
			return
		case <-t.C:
			p.mu.Lock()
			p.draw()
			p.mu.Unlock()
		}
	}
}

// Update records the final result of one release.
func (p *Progress) Update(r model.Result) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ended {
		return
	}
	p.done++
	p.count[effective(r)]++
	if !r.Cached && r.Verdict != model.Skipped {
		p.run++
	}
	if p.tty {
		return // the ticker draws
	}
	step := max(p.total/10, 1)
	since := p.now().Sub(p.last)
	if p.done < p.total && (p.lastN/step != p.done/step && since >= time.Second || since >= 30*time.Second) {
		p.plain(p.counts() + p.eta())
	}
}

// Status says what is happening now, for example "pulling node:22".
func (p *Progress) Status(s string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s = cleanTo(s, 200)
	if p.ended || s == p.status {
		return
	}
	p.status = s
	if !p.tty && s != "" && p.now().Sub(p.last) >= 10*time.Second {
		p.plain(s)
	}
}

// Done removes the live view, or writes the last line.
func (p *Progress) Done() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ended {
		return
	}
	p.ended = true
	close(p.stop)
	if p.tty {
		io.WriteString(p.w, "\r\x1b[2K")
		return
	}
	p.plain(p.counts() + " in " + duration(p.now().Sub(p.start).Round(time.Second)))
}

func (p *Progress) plain(s string) {
	p.last, p.lastN = p.now(), p.done
	io.WriteString(p.w, s+"\n")
}

func (p *Progress) counts() string {
	s := fmt.Sprintf("%d of %d releases done: %d affected, %d not affected", p.done, max(p.total, p.done),
		p.count[model.Affected], p.count[model.Unaffected]+p.count[model.Absent])
	if n := p.count[model.Unknown]; n > 0 {
		s += fmt.Sprintf(", %d unknown", n)
	}
	return s
}

// eta estimates the time left from the releases that were really run.
func (p *Progress) eta() string {
	left := p.total - p.done
	spent := p.now().Sub(p.start)
	if left <= 0 || p.run < 3 || spent < 5*time.Second {
		return ""
	}
	d := time.Duration(float64(spent) / float64(p.run) * float64(left))
	unit := time.Second
	if d > 2*time.Minute {
		unit = time.Minute
	}
	text := strings.TrimSuffix(max(d.Round(unit), unit).String(), "0s")
	if unit == time.Second || text == "" {
		text = max(d.Round(unit), unit).String()
	}
	return ", about " + text + " left"
}

func (p *Progress) draw() {
	if p.ended {
		return
	}
	const bar = 16
	full := bar
	if p.total > 0 {
		full = min(p.done*bar/p.total, bar)
	} else {
		full = 0
	}
	s := "[" + strings.Repeat("#", full) + strings.Repeat("-", bar-full) + "] "
	s += fmt.Sprintf("%d/%d", p.done, max(p.total, p.done))
	if n := p.count[model.Affected]; n > 0 {
		s += fmt.Sprintf("  %d affected", n)
	}
	if n := p.count[model.Unknown]; n > 0 {
		s += fmt.Sprintf("  %d unknown", n)
	}
	s += "  " + strings.TrimPrefix(duration(p.now().Sub(p.start).Truncate(time.Second))+p.eta(), ", ")
	if p.status != "" {
		s += "  " + p.status
	}
	// Autowrap is off while drawing, so a narrow terminal cannot scroll.
	io.WriteString(p.w, "\r\x1b[?7l\x1b[2K"+cut(s, p.width)+"\x1b[?7h")
}
