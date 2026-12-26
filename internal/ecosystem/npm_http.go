package ecosystem

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// registryGet fetches a registry document for npm and PyPI, trying again when
// the registry is busy. The caller closes the body.
func registryGet(ctx context.Context, c *http.Client, url, accept, registry, pkg string) (io.ReadCloser, error) {
	for try := 1; ; try++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", accept)
		req.Header.Set("User-Agent", "whichver")
		res, err := c.Do(req)
		if err == nil {
			if res.StatusCode == http.StatusOK {
				return res.Body, nil
			}
			res.Body.Close()
			if res.StatusCode == http.StatusNotFound {
				return nil, fmt.Errorf("%s has no package %s", registry, pkg)
			}
			err = fmt.Errorf("%s answered %d for %s", registry, res.StatusCode, pkg)
			if res.StatusCode < 500 && res.StatusCode != http.StatusTooManyRequests {
				return nil, err
			}
		}
		if try == 3 || ctx.Err() != nil {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Duration(try) * time.Second):
		}
	}
}

// checkMain makes sure that the file to run exists, stays in its directory and
// has an extension that the ecosystem can run.
func checkMain(r Request, exts []string) error {
	if _, ok := r.ReproFiles[r.Main]; !ok {
		return fmt.Errorf("the reproducer %q is not among its files", r.Main)
	}
	if !filepath.IsLocal(r.Main) || path.Clean(r.Main) != r.Main || strings.ContainsAny(r.Main, "\\\x00") {
		return fmt.Errorf("bad reproducer file name %q", r.Main)
	}
	if !slices.Contains(exts, path.Ext(r.Main)) {
		return fmt.Errorf("cannot run %q: use one of %s", r.Main, strings.Join(exts, ", "))
	}
	return nil
}
