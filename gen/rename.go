package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode"
)

type edit struct{ name, data string }

// renameModule rewrites the Go module path of the repo in the current directory to
// identifiers.go_module: the module line of go.mod and the import paths in tracked
// .go files outside product/. Everything is read and rewritten in memory before any
// file is written.
func renameModule() error {
	p, _, err := readProduct()
	if err != nil {
		return err
	}
	to := p.Identifiers.GoModule
	if to == nil {
		return fmt.Errorf("identifiers.go_module is null")
	}
	if !plainPath(*to) {
		return fmt.Errorf("identifiers.go_module must be a path of ASCII letters, digits and - . _ ~ with / between non-empty elements that neither start nor end with a dot")
	}
	mod, err := os.ReadFile("go.mod")
	if err != nil {
		return err
	}
	from, newMod, err := swapModule(string(mod), *to)
	if err != nil {
		return err
	}
	if from == *to {
		return nil
	}
	list, err := exec.Command("git", "ls-files", "-z", "--", "*.go").Output()
	if err != nil {
		return fmt.Errorf("git ls-files: %w", err)
	}
	var pairs []string
	for _, q := range []string{`"`, "`"} {
		for _, end := range []string{q, "/"} {
			pairs = append(pairs, q+from+end, q+*to+end)
		}
	}
	r := strings.NewReplacer(pairs...)
	abs, err := filepath.Abs(".")
	if err != nil {
		return err
	}
	root, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return err
	}
	edits := []edit{{"go.mod", newMod}}
	for _, name := range strings.Split(string(list), "\x00") {
		if name == "" || strings.HasPrefix(name, "product/") {
			continue
		}
		if dir, err := filepath.EvalSymlinks(filepath.Join(abs, filepath.Dir(name))); err != nil {
			return err
		} else if dir != filepath.Join(root, filepath.Dir(name)) {
			return fmt.Errorf("%s resolves through a symlinked directory", name)
		}
		info, err := os.Lstat(name)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			continue // a link is never read through or replaced; its target is rewritten on its own
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s is not a regular file", name)
		}
		b, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		if s := r.Replace(string(b)); s != string(b) {
			edits = append(edits, edit{name, s})
		}
	}
	return writeAll(edits)
}

// plainPath reports whether s is a module path made of ASCII letters, digits and
// - . _ ~ with / between elements, where no element is empty or starts or ends with a
// dot. Such a path reads back from go.mod and sits inside a Go string literal as it
// is. It is the one test for both the new value and the old one.
func plainPath(s string) bool {
	for _, e := range strings.Split(s, "/") {
		if e == "" || e[0] == '.' || e[len(e)-1] == '.' {
			return false
		}
	}
	return strings.IndexFunc(s, func(r rune) bool {
		ascii := r < 0x80 && (unicode.IsLetter(r) || unicode.IsDigit(r))
		return !ascii && !strings.ContainsRune("-._~/", r)
	}) < 0
}

// swapModule returns the module path on the module line of mod, and mod with that
// path replaced by to. All other bytes stay.
func swapModule(mod, to string) (from, out string, err error) {
	pos := 0
	for _, line := range strings.SplitAfter(mod, "\n") {
		f := strings.Fields(line)
		if len(f) > 0 && f[0] == "module" {
			if len(f) < 2 || !plainPath(f[1]) {
				return "", "", fmt.Errorf("go.mod: the module line has no plain module path")
			}
			i := strings.Index(line, "module") + len("module")
			i += strings.Index(line[i:], f[1])
			return f[1], mod[:pos+i] + to + mod[pos+i+len(f[1]):], nil
		}
		pos += len(line)
	}
	return "", "", fmt.Errorf("go.mod: no module line")
}

// writeAll stages every edit in a temp file beside its target, keeping the mode, and
// only then renames them into place. Any staging error removes the temp files and
// leaves the tree as it was.
// ponytail: a rename that fails after staging is not rolled back; it needs a
// directory that became unwritable between the two steps.
func writeAll(edits []edit) (err error) {
	var tmps []string
	defer func() {
		if err != nil {
			for _, t := range tmps {
				os.Remove(t)
			}
		}
	}()
	for _, e := range edits {
		info, err := os.Lstat(e.name)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s is not a regular file", e.name)
		}
		f, err := os.CreateTemp(filepath.Dir(e.name), ".rename-*")
		if err != nil {
			return err
		}
		tmps = append(tmps, f.Name())
		_, werr := f.WriteString(e.data)
		cerr := f.Chmod(info.Mode().Perm())
		if err := errors.Join(werr, cerr, f.Close()); err != nil {
			return err
		}
	}
	for i, e := range edits {
		if err := os.Rename(tmps[i], e.name); err != nil {
			return err
		}
	}
	return nil
}
