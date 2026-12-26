// Package report turns a finished run into something people and other tools can
// read: terminal text, a self-contained HTML page, Markdown, JSON, and the
// values advisory databases ask for.
//
// Everything in a model.Report except the numbers comes from a registry, a
// package or an advisory, and is treated as hostile by every format.
package report
