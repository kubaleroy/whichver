// Package sandbox runs untrusted commands in locked-down containers.
package sandbox

import (
	"context"
	"time"
)

// Mount binds a host path into the container.
type Mount struct {
	Host, Container string
	Writable        bool
}

// Spec is one command to run.
type Spec struct {
	Image  string
	Argv   []string
	Env    map[string]string
	Dir    string // working directory inside the container
	Mounts []Mount
	// Network allows outbound network. Trusted marks a command that executes
	// only the image's own tools (npm, uv, ...) and never code from a package.
	// Runner.Run must refuse a Spec with Network && !Trusted.
	Network bool
	Trusted bool
	Timeout time.Duration
	// Zero values mean the runner's defaults.
	MemoryMB  int
	PIDs      int
	CPUs      float64
	// MaxOutput is the bytes kept per stream: the first half and the last
	// half of it, with the middle read and dropped.
	MaxOutput int
}

// Outcome is what happened. A command that fails is an Outcome, not an error;
// errors are for a sandbox that could not do its job.
type Outcome struct {
	ExitCode  int
	TimedOut  bool
	OOMKilled bool
	Stdout    []byte
	Stderr    []byte
	Truncated bool
	Duration  time.Duration
}

// Runner is a container engine.
type Runner interface {
	Name() string // "docker" or "podman"
	// EnsureImage pulls image if needed and returns an immutable ID for it.
	// Safe for concurrent use; the same image is pulled once.
	EnsureImage(ctx context.Context, image string) (id string, err error)
	Run(ctx context.Context, s Spec) (Outcome, error)
}
