package sandbox

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// pull is one image being resolved, shared by everybody who asks for it.
type pull struct {
	done    chan struct{}
	id      string
	err     error
	waiting int
	cancel  context.CancelFunc
}

func (e *engine) EnsureImage(ctx context.Context, image string) (string, error) {
	if err := checkImage(image); err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	e.imagesMu.Lock()
	p := e.images[image]
	if p == nil {
		// The pull goes on while anybody waits for it, whoever asked first.
		pctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
		p = &pull{done: make(chan struct{}), cancel: cancel}
		e.images[image] = p
		go func() {
			p.id, p.err = e.resolve(pctx, image)
			cancel()
			e.imagesMu.Lock()
			if p.err != nil && e.images[image] == p {
				delete(e.images, image) // let a later call try again
			}
			e.imagesMu.Unlock()
			close(p.done)
		}()
	}
	p.waiting++
	e.imagesMu.Unlock()
	defer func() {
		e.imagesMu.Lock()
		defer e.imagesMu.Unlock()
		p.waiting--
		select {
		case <-p.done:
		default:
			if p.waiting == 0 {
				p.cancel()
				if e.images[image] == p {
					delete(e.images, image)
				}
			}
		}
	}()
	select {
	case <-p.done:
		return p.id, p.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func (e *engine) imageID(ctx context.Context, image string) (string, error) {
	b, err := e.command(ctx, "image", "inspect", "--format", "{{.Id}}", image)
	if err != nil {
		return "", err
	}
	id := string(b)
	if checkImage(id) != nil {
		return "", fmt.Errorf("%s gave no usable ID for image %s", e.Name(), image)
	}
	return id, nil
}

func (e *engine) resolve(ctx context.Context, image string) (string, error) {
	id, err := e.imageID(ctx, image)
	if err == nil {
		return id, nil
	}
	if m := strings.ToLower(err.Error()); !strings.Contains(m, "no such image") &&
		!strings.Contains(m, "not found") && !strings.Contains(m, "not known") {
		return "", fmt.Errorf("image %s: %w", image, err)
	}
	e.logf("pulling image %s", image)
	const tries = 4
	for try := 1; ; try++ {
		pctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
		_, err = e.command(pctx, "pull", "--quiet", image)
		cancel()
		if err == nil {
			return e.imageID(ctx, image)
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if hint, permanent := pullProblem(err); permanent || try == tries {
			return "", fmt.Errorf("cannot pull image %s: %w%s", image, err, hint)
		}
		e.logf("pulling image %s failed, trying again: %v", image, err)
		select {
		case <-time.After(e.pullDelay << (2 * (try - 1))):
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
}

func pullProblem(err error) (hint string, permanent bool) {
	if errors.Is(err, context.DeadlineExceeded) {
		return "", true
	}
	m := strings.ToLower(err.Error())
	has := func(l ...string) bool {
		for _, s := range l {
			if strings.Contains(m, s) {
				return true
			}
		}
		return false
	}
	switch {
	case has("toomanyrequests", "too many requests", "rate limit"):
		return " (the registry limits anonymous downloads: log in to it, or wait)", false
	case has("no space left"):
		return " (the engine's disk is full)", true
	case has("no matching manifest", "no image found in"):
		return " (the image is not published for this machine's architecture)", true
	case has("access denied", "access to the resource is denied", "unauthorized", "authentication required"):
		return " (it does not exist or needs a login)", true
	case has("manifest unknown", "not found", "invalid reference", "name unknown", "forbidden"):
		return "", true
	case has("cannot connect to the", "daemon running", "permission denied"):
		return "", true
	}
	return "", false
}
