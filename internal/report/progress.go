package report

import (
	"io"

	"github.com/kubaleroy/whichver/internal/model"
)

// Progress shows how far a run is. Its methods may be called from several
// goroutines.
type Progress struct{}

// NewProgress returns a view that redraws in place when tty is true, and
// writes plain lines now and then otherwise. total is the number of releases.
func NewProgress(w io.Writer, tty bool, total int) *Progress { return &Progress{} }

// Update records the final result of one release.
func (p *Progress) Update(r model.Result) {}

// Status says what is happening now, for example "pulling node:22".
func (p *Progress) Status(s string) {}

// Done removes the live view, or writes the last line.
func (p *Progress) Done() {}
