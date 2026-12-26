// Command whichver finds out which published releases of a package have a bug,
// by running a script that reproduces the bug against every one of them.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
)

// Version is set at build time with -ldflags "-X main.Version=...".
var Version = "0.1.0"

const usage = `whichver finds out which published releases of a package have a bug,
by running your reproducer against every one of them in a sandbox.

Usage:
  whichver init  PACKAGE                   write a starter reproducer
  whichver run   SCRIPT [flags]            test every release
  whichver check ADVISORY SCRIPT [flags]   test, then compare with a published advisory
  whichver list  PACKAGE                   list the releases that would be tested
  whichver show  REPORT.json [flags]       print a saved report in another format
  whichver doctor                          check that the sandbox works

PACKAGE is written like npm:lodash or pypi:requests.
Run "whichver COMMAND -h" for a command's flags.
`

// Exit codes, documented in the README.
const (
	exitOK       = 0
	exitMismatch = 1 // check: the advisory misses affected releases
	exitUsage    = 2
	exitFailed   = 3
)

type usageError struct{ error }

func usagef(format string, a ...any) error { return usageError{fmt.Errorf(format, a...)} }

// errMismatch makes check exit with exitMismatch without printing an error.
var errMismatch = errors.New("the advisory does not match")

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	go func() { // a second Ctrl-C kills at once
		<-ctx.Done()
		stop()
	}()
	os.Exit(dispatch(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

func dispatch(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return exitUsage
	}
	cmds := map[string]func(context.Context, []string, io.Writer, io.Writer) error{
		"run": cmdRun, "check": cmdCheck, "list": cmdList, "show": cmdShow, "init": cmdInit, "doctor": cmdDoctor,
	}
	var err error
	switch args[0] {
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
	case "version", "--version":
		fmt.Fprintln(stdout, "whichver", Version)
	default:
		cmd := cmds[args[0]]
		if cmd == nil {
			err = usagef("unknown command %q; run \"whichver help\"", args[0])
			break
		}
		err = cmd(ctx, args[1:], stdout, stderr)
	}
	var ue usageError
	switch {
	case err == nil, errors.Is(err, errHelp):
		return exitOK
	case errors.Is(err, errMismatch):
		return exitMismatch
	}
	fmt.Fprintln(stderr, "whichver:", err)
	if errors.As(err, &ue) {
		return exitUsage
	}
	return exitFailed
}
