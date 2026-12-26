package sandbox

import (
	"context"
	"errors"
)

// Options configures Detect.
type Options struct {
	Engine         string // "" = first that works, "docker" or "podman"
	CACert         string // extra CA certificates (PEM file) for network steps
	InstallNetwork string // container network for network steps; "" = auto
	Logf           func(string, ...any)
}

// Detect finds a working container engine.
func Detect(ctx context.Context, o Options) (Runner, error) {
	return nil, errors.New("sandbox: not implemented yet")
}

// PrepareDir makes a host work directory usable by the container user. Call it
// again after adding files.
func PrepareDir(dir string) error { return errors.New("sandbox: not implemented yet") }

// CleanupOrphans removes containers left behind by whichver processes that
// were killed. It touches nothing else.
func CleanupOrphans(ctx context.Context) error { return errors.New("sandbox: not implemented yet") }
