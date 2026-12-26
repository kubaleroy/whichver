package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const maxReproBytes = 10 << 20

// Setting is one "whichver: key = value" comment found in a reproducer.
type Setting struct {
	Key, Value string
	Line       int
}

// Reproducer is the script that shows the bug, with any files it needs.
type Reproducer struct {
	Main     string
	Files    map[string][]byte
	Settings []Setting
}

var settingRE = regexp.MustCompile(`^\s*(?://|#|--|;|/?\*)\s*whichver:\s*([a-z][a-z-]*)\s*=\s*(.*?)\s*(?:\*/)?\s*$`)

// LoadReproducer reads a script, or a directory holding one. For a directory,
// main names the file to run; it may be left empty when there is only one file.
func LoadReproducer(p, main string) (*Reproducer, error) {
	st, err := os.Stat(p)
	if err != nil {
		return nil, err
	}
	r := &Reproducer{Files: map[string][]byte{}}
	if !st.IsDir() {
		if st.Size() > maxReproBytes {
			return nil, fmt.Errorf("%s is larger than 10 MB", p)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		r.Main = filepath.Base(p)
		r.Files[r.Main] = b
	} else {
		total := 0
		err := filepath.WalkDir(p, func(f string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if n := d.Name(); f != p && (n == ".git" || n == "node_modules" || n == "__pycache__") {
					return fs.SkipDir
				}
				return nil
			}
			if !d.Type().IsRegular() {
				return fmt.Errorf("%s is not a regular file", f)
			}
			b, err := os.ReadFile(f)
			if err != nil {
				return err
			}
			if total += len(b); total > maxReproBytes {
				return fmt.Errorf("%s holds more than 10 MB of files", p)
			}
			rel, err := filepath.Rel(p, f)
			if err != nil {
				return err
			}
			r.Files[filepath.ToSlash(rel)] = b
			return nil
		})
		if err != nil {
			return nil, err
		}
		r.Main = path.Clean(filepath.ToSlash(main))
		if main == "" {
			if len(r.Files) != 1 {
				return nil, errors.New("the reproducer is a directory: name the file to run with --main")
			}
			for f := range r.Files {
				r.Main = f
			}
		}
		if _, ok := r.Files[r.Main]; !ok {
			return nil, fmt.Errorf("%s has no file %s", p, r.Main)
		}
	}
	r.Settings = parseSettings(r.Files[r.Main])
	return r, nil
}

// parseSettings reads settings from the comments that open a file. It stops at
// the first line that is neither blank nor a comment, so text further down (in
// a string, say) can not change how the script runs.
func parseSettings(src []byte) []Setting {
	var out []Setting
	block := false
	for i, l := range strings.Split(string(src), "\n") {
		l = strings.TrimRight(l, "\r")
		if m := settingRE.FindStringSubmatch(l); m != nil {
			out = append(out, Setting{Key: m[1], Value: m[2], Line: i + 1})
		}
		t := strings.TrimSpace(l)
		switch {
		case block:
			block = !strings.Contains(t, "*/")
		case strings.HasPrefix(t, "/*"):
			block = !strings.Contains(t, "*/")
		case t == "", strings.HasPrefix(t, "//"), strings.HasPrefix(t, "#"), strings.HasPrefix(t, "--"), strings.HasPrefix(t, ";"),
			t == "<?php", t == "'use strict'", t == "'use strict';", t == `"use strict";`:
		default:
			return out
		}
	}
	return out
}

// SHA256 identifies the reproducer's content, names included.
func (r *Reproducer) SHA256() string {
	names := make([]string, 0, len(r.Files))
	for n := range r.Files {
		names = append(names, n)
	}
	if len(names) == 1 { // matches `sha256sum poc.js`
		s := sha256.Sum256(r.Files[names[0]])
		return hex.EncodeToString(s[:])
	}
	sort.Strings(names)
	h := sha256.New()
	for _, n := range names {
		fmt.Fprintf(h, "%d %s %d\n", len(n), n, len(r.Files[n]))
		h.Write(r.Files[n])
	}
	return hex.EncodeToString(h.Sum(nil))
}
