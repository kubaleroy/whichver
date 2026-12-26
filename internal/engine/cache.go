package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kubaleroy/whichver/internal/model"
)

// Cache keeps verdicts and installed trees between runs, so that a repeated
// run is instant and an edited reproducer does not reinstall anything.
type Cache struct {
	Root     string
	MaxBytes int64 // for installed trees; 0 means 4 GB
	NoReuse  bool  // write, but do not read

	mu    sync.Mutex
	inUse map[string]int
}

// DefaultCacheDir is whichver's directory under the user's cache directory.
func DefaultCacheDir() (string, error) {
	d, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "whichver"), nil
}

func hashJSON(v any) string {
	b, err := json.Marshal(v) // map keys are sorted, so this is stable
	if err != nil {
		panic(err) // only plain data gets here
	}
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func (c *Cache) attemptPath(key string) string {
	return filepath.Join(c.Root, "results", key[:2], key+".json")
}

func (c *Cache) loadAttempt(key string) (model.Attempt, bool) {
	var a model.Attempt
	if c.NoReuse {
		return a, false
	}
	b, err := os.ReadFile(c.attemptPath(key))
	if err != nil || json.Unmarshal(b, &a) != nil || a.Verdict == "" {
		return a, false
	}
	return a, true
}

func (c *Cache) saveAttempt(key string, a model.Attempt) error {
	b, err := json.Marshal(a)
	if err != nil {
		return err
	}
	p := c.attemptPath(key)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	t, err := os.CreateTemp(filepath.Dir(p), ".tmp-*")
	if err != nil {
		return err
	}
	_, err = t.Write(b)
	if e := t.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(t.Name(), p)
	}
	if err != nil {
		os.Remove(t.Name())
	}
	return err
}

func (c *Cache) treeDir(key string) string { return filepath.Join(c.Root, "trees", key) }

// hold marks a tree as in use so that nobody deletes it, other processes with
// the same cache included. ok is false if there is no such tree.
func (c *Cache) hold(key string) (release func(), ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	unlock, ok := lockDir(c.treeDir(key), false)
	if !ok {
		return nil, false
	}
	if c.inUse == nil {
		c.inUse = map[string]int{}
	}
	c.inUse[key]++
	return func() {
		unlock()
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.inUse[key]--; c.inUse[key] == 0 {
			delete(c.inUse, key)
		}
	}, true
}

// remove deletes a tree unless somebody uses it. It moves the tree away first:
// a half-deleted one under its own name would pass for an installed package.
// With evict, a tree in use is moved too, and left for a later Prune.
func (c *Cache) remove(dir string, evict bool) bool {
	unlock, free := lockDir(dir, true)
	if !free && !evict {
		return false
	}
	tmp, err := os.MkdirTemp(filepath.Dir(dir), "tmp-")
	if err == nil {
		os.Chmod(dir, 0o755) // needed to move it
		err = os.Rename(dir, filepath.Join(tmp, "old"))
	}
	if free {
		unlock()
	}
	if err != nil || free {
		removeTree(tmp)
	}
	return err == nil
}

// Prune removes the least recently used trees until the rest fit MaxBytes, and
// half-built ones a killed run left behind.
func (c *Cache) Prune() {
	max := c.MaxBytes
	if max <= 0 {
		max = 4 << 30
	}
	dir := filepath.Join(c.Root, "trees")
	ents, _ := os.ReadDir(dir)
	type tree struct {
		key  string
		used time.Time
		size int64
	}
	var ts []tree
	var total int64
	for _, e := range ents {
		in, err := e.Info()
		if err != nil {
			continue
		}
		if strings.HasPrefix(e.Name(), "tmp-") {
			if time.Since(in.ModTime()) > 6*time.Hour {
				removeTree(filepath.Join(dir, e.Name()))
			}
			continue
		}
		t := tree{key: e.Name(), used: in.ModTime()}
		t.size = dirSize(filepath.Join(dir, e.Name()))
		total += t.size
		ts = append(ts, t)
	}
	sort.Slice(ts, func(i, j int) bool { return ts[i].used.Before(ts[j].used) })
	for _, t := range ts {
		if total <= max {
			return
		}
		c.mu.Lock()
		if c.inUse[t.key] == 0 && c.remove(c.treeDir(t.key), false) {
			total -= t.size
		}
		c.mu.Unlock()
	}
}

func dirSize(d string) (n int64) {
	filepath.WalkDir(d, func(_ string, e fs.DirEntry, err error) error {
		if err == nil && e.Type().IsRegular() {
			if in, err := e.Info(); err == nil {
				n += in.Size()
			}
		}
		return nil
	})
	return n
}

// removeTree deletes a tree that a package may have filled with read-only
// directories. os.RemoveAll never follows symlinks.
func removeTree(d string) error {
	if err := os.RemoveAll(d); err == nil {
		return nil
	}
	filepath.WalkDir(d, func(p string, e fs.DirEntry, err error) error {
		if e != nil && e.IsDir() {
			os.Chmod(p, 0o700)
		}
		return nil
	})
	return os.RemoveAll(d)
}
