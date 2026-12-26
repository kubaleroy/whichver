// Package report turns a finished run into something people and other tools can
// read: terminal text, a self-contained HTML page, Markdown, JSON, and the
// values advisory databases ask for.
//
// Everything in a model.Report except the numbers comes from a registry, a
// package or an advisory, and is treated as hostile by every format.
package report

import (
	"errors"
	"io"

	"github.com/kubaleroy/whichver/internal/model"
)

// TermOptions controls Terminal.
type TermOptions struct {
	Color   bool // use ANSI colours; verdicts are readable without them
	Width   int  // columns; 0 means 80
	Verbose bool // also list every release with its runtime and reason
}

var errTODO = errors.New("report: not written yet")

// Terminal writes the report for a person at a terminal.
func Terminal(w io.Writer, r *model.Report, opt TermOptions) error { return errTODO }

// HTML writes one self-contained page that makes no external requests.
func HTML(w io.Writer, r *model.Report) error { return errTODO }

// Markdown writes text ready to paste into a GitHub issue, advisory or PR.
func Markdown(w io.Writer, r *model.Report) error { return errTODO }

// OSV writes the "affected" part of an OSV 1.x record as JSON.
func OSV(w io.Writer, r *model.Report) error { return errTODO }

// GHSA writes the values for GitHub's advisory form, one block per interval.
func GHSA(w io.Writer, r *model.Report) error { return errTODO }

// JSON writes the report in the form ReadJSON reads back.
func JSON(w io.Writer, r *model.Report) error { return errTODO }

// ReadJSON reads a report written by JSON and checks its schema.
func ReadJSON(rd io.Reader) (*model.Report, error) { return nil, errTODO }
