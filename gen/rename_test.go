package main_test

// Tests for slice P4 (F-01 Behavior: "`make rename` additionally rewrites the Go module path").
// F-01 has no numbered criterion for rename, so PLAN P4 plus the interface below are the criteria.
// Black box like gen_test.go: every test runs the binary TestMain built, in a temp git repo.
//
// INTERFACE THE BUILDER MUST PROVIDE (gen/rename.go, the -rename mode of gen/main.go)
//
//	gen -rename        run with cwd = the root of a core-like git repo; no other flag, no argument
//
//	- -repo, -out or a stray argument together with -rename: non-zero, one stderr line "gen: ...".
//	- New module path: identifiers.go_module of product.json, found like gen does (./product/product.json
//	  when it exists, else ./product.json), read with product.Parse and NOT product.Dev(). Null, or not a
//	  plain module path: non-zero, one "gen: " line naming identifiers.go_module, tree untouched. A plain
//	  module path is non-empty, made only of ASCII letters, digits and - . _ ~ /, with no empty element
//	  (no //, no leading or trailing /) and no element that starts or ends with a dot. The same rule applies
//	  to the old path on the module line of go.mod (error names go.mod).
//	- Old module path: the path on the module line of ./go.mod. A missing go.mod (line names go.mod), a
//	  go.mod without a module path (names go.mod) or a directory that is not in a git repo (names git):
//	  non-zero, one "gen: " line, tree untouched. A missing or unparsable product.json names product.json.
//	- Rewrites: the module line of go.mod only; in every git-tracked *.go file (git ls-files) outside the
//	  product/ directory, every double-quoted or backtick-quoted occurrence of the old path, that is the
//	  quote, the old path, then the closing quote or "/". Import paths, ordinary string constants and quoted
//	  text in comments all count; an unquoted occurrence in a comment does not. Plain text. Untracked .go
//	  files, product/, go.work and non-.go files are never changed. A tracked symlink is neither followed
//	  nor replaced: it stays a symlink with the same target text, and what it points at is rewritten only
//	  when it is itself a tracked file inside the repo (once), never when it lies outside. A tracked path
//	  that resolves through a symlinked directory is refused: non-zero, one "gen: " line, tree untouched.
//	- All or nothing: any error leaves the tree byte-identical (contents and modes). Old equal to new:
//	  exit 0 and no change. Idempotent. File modes and all other bytes are preserved.

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

const (
	rnOld = "example.invalid/core"
	rnNew = "example.invalid/zephyr"
)

// rnGitEnv keeps git independent of the developer's configuration.
var rnGitEnv = []string{"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1"}

// rnBaseChanged is what a rename must change in the repo rnCore builds: go.mod and the files that import the old path.
var rnBaseChanged = []string{"cmd/daemon/extra.go", "cmd/daemon/main.go", "go.mod", "internal/brand/brand_test.go"}

type rnFile struct {
	path, content string
	mode          os.FileMode // 0 means 0644
	untracked     bool        // written but not added to git
	link          string      // when set the file is a symlink with this target text and content is ignored
}

func rnGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), rnGitEnv...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func rnWrite(t *testing.T, dir string, files []rnFile) {
	t.Helper()
	for _, f := range files {
		mode := f.mode
		if mode == 0 {
			mode = 0o644
		}
		p := filepath.Join(dir, filepath.FromSlash(f.path))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if f.link != "" {
			if err := os.Symlink(f.link, p); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.WriteFile(p, []byte(f.content), mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(p, mode); err != nil {
			t.Fatal(err)
		}
	}
}

// rnRepo writes files into a fresh directory, runs git init and stages every file that is not untracked.
func rnRepo(t *testing.T, files []rnFile) string {
	t.Helper()
	dir := t.TempDir()
	rnWrite(t, dir, files)
	rnGit(t, dir, "init", "-q")
	args := []string{"add", "-f", "--"}
	for _, f := range files {
		if !f.untracked {
			args = append(args, f.path)
		}
	}
	rnGit(t, dir, args...)
	return dir
}

func rnRun(t *testing.T, dir string, args ...string) result {
	t.Helper()
	return run(t, dir, rnGitEnv, args...)
}

func rnGoVersion(t *testing.T) string {
	t.Helper()
	out, err := exec.Command("go", "env", "GOVERSION").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimPrefix(strings.TrimSpace(string(out)), "go")
}

// rnGo runs the go command offline, on the local toolchain, with the workspace file of dir.
func rnGo(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", "GOFLAGS=", "GOPROXY=off", "GOWORK=")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

// rnCore is a core-like module that builds: a root package, a brand package with a test, a daemon that
// imports it three ways, a go.work using ./product, and a product/ module of its own. It holds no product.json.
func rnCore(t *testing.T) []rnFile {
	t.Helper()
	v := rnGoVersion(t)
	return []rnFile{
		{path: "go.mod", content: "module " + rnOld + "\n\ngo " + v + "\n"},
		{path: "core.go", content: "package core\n\nconst Version = \"1\"\n"},
		{path: "internal/brand/brand.go", content: "package brand\n\nconst Name = \"x\"\n"},
		{path: "internal/brand/brand_test.go", content: "package brand_test\n\nimport (\n\t\"testing\"\n\n\t\"" + rnOld +
			"/internal/brand\"\n)\n\nfunc TestName(t *testing.T) {\n\tif brand.Name == \"\" {\n\t\tt.Fatal(\"empty\")\n\t}\n}\n"},
		{path: "cmd/daemon/main.go", content: "package main\n\nimport (\n\t\"fmt\"\n\n\tcore \"" + rnOld + "\"\n\t\"" + rnOld +
			"/internal/brand\"\n)\n\nfunc main() { fmt.Println(core.Version, brand.Name) }\n"},
		{path: "cmd/daemon/extra.go", content: "package main\n\nimport (\n\t_ \"" + rnOld + "/internal/brand\"\n\tb \"" + rnOld +
			"/internal/brand\"\n)\n\nvar _ = b.Name\n"},
		{path: "go.work", content: "go " + v + "\n\nuse (\n\t.\n\t./product\n)\n"},
		{path: "product/go.mod", content: "module example.invalid/product\n\ngo " + v + "\n"},
		{path: "product/product.go", content: "package product\n"},
	}
}

// rnDoc is the committed product.json with go_module set to v (nil for null).
func rnDoc(t *testing.T, v any) []byte {
	t.Helper()
	return variant(t, func(m map[string]any) { ids(m)["go_module"] = v })
}

func rnWithProduct(files []rnFile, doc []byte) []rnFile {
	return append(files, rnFile{path: "product/product.json", content: string(doc)})
}

// rnControl proves rename works on a valid layout, so an error test cannot pass because of a defect in the fixture.
func rnControl(t *testing.T) {
	t.Helper()
	dir := rnRepo(t, rnWithProduct(rnCore(t), rnDoc(t, rnNew)))
	if r := rnRun(t, dir, "-rename"); r.code != 0 {
		t.Fatalf("control: gen -rename exited %d: %s", r.code, strings.TrimSpace(r.stderr))
	}
}

// rnSnap records mode and bytes of every regular file under root except .git, and the target text of every symlink.
func rnSnap(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		if d.Type()&fs.ModeSymlink != 0 {
			target, err := os.Readlink(p)
			out[filepath.ToSlash(rel)] = "symlink|" + target
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		out[filepath.ToSlash(rel)] = fmt.Sprintf("%04o|%s", info.Mode().Perm(), b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// rnChanged lists the paths added, removed or different (mode or bytes) between two snapshots.
func rnChanged(before, after map[string]string) []string {
	var out []string
	for p, v := range before {
		if av, ok := after[p]; !ok || av != v {
			out = append(out, p)
		}
	}
	for p := range after {
		if _, ok := before[p]; !ok {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

func rnSame(t *testing.T, label string, before, after map[string]string) {
	t.Helper()
	if ch := rnChanged(before, after); len(ch) > 0 {
		t.Errorf("%s: tree changed, want byte-identical: %v", label, ch)
	}
}

func rnWantChanged(t *testing.T, before, after map[string]string, want []string) {
	t.Helper()
	want = append([]string(nil), want...)
	sort.Strings(want)
	if got := rnChanged(before, after); !reflect.DeepEqual(got, want) {
		t.Errorf("changed files = %v\nwant %v", got, want)
	}
}

// rnWantErr requires a non-zero exit and one "gen: " line that mentions every word (any case).
func rnWantErr(t *testing.T, r result, mentions ...string) {
	t.Helper()
	if r.code == 0 {
		t.Error("exit 0, want non-zero")
	}
	if !strings.HasPrefix(r.stderr, "gen: ") || strings.ContainsAny(strings.TrimSuffix(r.stderr, "\n"), "\r\n") {
		t.Errorf("stderr must be one line starting \"gen: \", got %q", r.stderr)
	}
	for _, m := range mentions {
		if !strings.Contains(strings.ToLower(r.stderr), strings.ToLower(m)) {
			t.Errorf("stderr %q does not mention %q", strings.TrimSpace(r.stderr), m)
		}
	}
}

func rnTrackedGo(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	for _, p := range strings.Split(rnGit(t, dir, "ls-files", "-z", "--", "*.go"), "\x00") {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func rnReadFile(t *testing.T, dir, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// ---- the PLAN test ----

// A module importing example.invalid/core/internal/brand still builds, vets and tests after the rename to
// example.invalid/zephyr, with go.work and a product/ module present, for each place product.json can sit.
func TestF01_P4_Rename_ModuleStillBuilds(t *testing.T) {
	layouts := []struct {
		name  string
		files func(t *testing.T) []rnFile
	}{
		{"product/product.json", func(t *testing.T) []rnFile { return rnWithProduct(rnCore(t), rnDoc(t, rnNew)) }},
		{"./product.json", func(t *testing.T) []rnFile {
			return append(rnCore(t), rnFile{path: "product.json", content: string(rnDoc(t, rnNew))})
		}},
		{"product/product.json wins over ./product.json", func(t *testing.T) []rnFile {
			f := rnWithProduct(rnCore(t), rnDoc(t, rnNew))
			return append(f, rnFile{path: "product.json", content: string(rnDoc(t, "example.invalid/loser"))})
		}},
	}
	for _, l := range layouts {
		t.Run(l.name, func(t *testing.T) {
			dir := rnRepo(t, l.files(t))
			// Control: the fixture builds before the rename.
			rnGo(t, dir, "build", "./...")
			rnGo(t, dir, "vet", "./...")
			rnGo(t, dir, "test", "./...")
			if got := strings.TrimSpace(rnGo(t, dir, "list", "-f", "{{.ImportPath}}", "./internal/brand")); got != rnOld+"/internal/brand" {
				t.Fatalf("control: import path before = %q", got)
			}

			before := rnSnap(t, dir)
			r := rnRun(t, dir, "-rename")
			if r.code != 0 {
				t.Fatalf("gen -rename exited %d: %s", r.code, strings.TrimSpace(r.stderr))
			}
			after := rnSnap(t, dir)
			rnWantChanged(t, before, after, rnBaseChanged)

			if got, want := rnReadFile(t, dir, "go.mod"), "module "+rnNew+"\n\ngo "+rnGoVersion(t)+"\n"; got != want {
				t.Errorf("go.mod = %q, want %q", got, want)
			}
			for _, p := range rnTrackedGo(t, dir) {
				if strings.HasPrefix(p, "product/") {
					continue
				}
				if strings.Contains(rnReadFile(t, dir, p), rnOld) {
					t.Errorf("%s still contains the old module path", p)
				}
			}

			rnGo(t, dir, "build", "./...")
			rnGo(t, dir, "vet", "./...")
			rnGo(t, dir, "test", "./...")
			if got := strings.TrimSpace(rnGo(t, dir, "list", "-f", "{{.ImportPath}}", "./internal/brand")); got != rnNew+"/internal/brand" {
				t.Errorf("import path after = %q, want %q", got, rnNew+"/internal/brand")
			}
		})
	}
}

// ---- failures that name the field ----

func TestF01_P4_Rename_NullGoModuleFails(t *testing.T) {
	rnControl(t)
	for _, place := range []string{"product/product.json", "product.json"} {
		t.Run(place, func(t *testing.T) {
			// The committed file sets go_module since R01, so the null is made here. The dev value (A-06)
			// equals the old path of rnCore, so a rename that used Dev() would exit 0 instead of failing.
			files := append(rnCore(t), rnFile{path: place, content: string(rnDoc(t, nil))})
			dir := rnRepo(t, files)
			before := rnSnap(t, dir)
			r := rnRun(t, dir, "-rename")
			if r.code != 1 {
				t.Errorf("exit %d, want 1", r.code)
			}
			rnWantErr(t, r, "identifiers.go_module")
			rnSame(t, "null go_module", before, rnSnap(t, dir))
		})
	}
}

// The committed product.json carries identifiers.go_module (R01, Q-18): a rename with it rewrites go.mod and the
// quoted imports of the core-like tree, the module still builds, and a second run changes nothing. The expected
// path is read from the committed file; no module path is written in this test.
func TestF01_P4_Rename_CommittedGoModuleRenames(t *testing.T) {
	rnControl(t)
	want := committedProduct(t).Identifiers.GoModule
	if want == nil {
		t.Fatal("the committed product.json has a null identifiers.go_module")
	}
	for _, place := range []string{"product/product.json", "product.json"} {
		t.Run(place, func(t *testing.T) {
			dir := rnRepo(t, append(rnCore(t), rnFile{path: place, content: string(committed(t))}))
			before := rnSnap(t, dir)
			if r := rnRun(t, dir, "-rename"); r.code != 0 {
				t.Fatalf("gen -rename exited %d: %s", r.code, strings.TrimSpace(r.stderr))
			}
			after := rnSnap(t, dir)
			rnWantChanged(t, before, after, rnBaseChanged)
			if got, w := rnReadFile(t, dir, "go.mod"), "module "+*want+"\n\ngo "+rnGoVersion(t)+"\n"; got != w {
				t.Errorf("go.mod = %q, want %q", got, w)
			}
			for _, p := range rnTrackedGo(t, dir) {
				if strings.HasPrefix(p, "product/") {
					continue
				}
				src := rnReadFile(t, dir, p)
				if strings.Contains(src, rnOld) {
					t.Errorf("%s still contains the old module path", p)
				}
				if strings.Contains(src, "internal/brand") && !strings.Contains(src, `"`+*want+`/internal/brand"`) {
					t.Errorf("%s does not import %s/internal/brand", p, *want)
				}
			}
			rnGo(t, dir, "build", "./...")
			rnGo(t, dir, "vet", "./...")
			rnGo(t, dir, "test", "./...")
			if got := strings.TrimSpace(rnGo(t, dir, "list", "-f", "{{.ImportPath}}", "./internal/brand")); got != *want+"/internal/brand" {
				t.Errorf("import path after = %q, want %q", got, *want+"/internal/brand")
			}
			// A second run has nothing left to do.
			if r := rnRun(t, dir, "-rename"); r.code != 0 {
				t.Fatalf("second run exited %d: %s", r.code, strings.TrimSpace(r.stderr))
			}
			rnSame(t, "second run", after, rnSnap(t, dir))
		})
	}
}

func TestF01_P4_Rename_InvalidGoModuleFails(t *testing.T) {
	rnControl(t)
	cases := []struct{ name, v string }{
		{"empty", ""},
		{"space only", " "},
		{"inner space", "example.invalid/ze phyr"},
		{"trailing space", "example.invalid/zephyr "},
		{"tab", "example.invalid/ze\tphyr"},
		{"newline", "example.invalid/zephyr\n"},
		{"carriage return", "example.invalid/zephyr\r"},
		{"double quote", `example.invalid/ze"phyr`},
		{"backtick", "example.invalid/ze`phyr"},
		{"backslash", `example.invalid\zephyr`},
		{"control character", "example.invalid/ze\x01phyr"},
		{"delete character", "example.invalid/ze\x7fphyr"},
		{"leading double slash", "//zephyr"},
		{"leading double slash with host", "//example.invalid/zephyr"},
		{"double slash only", "//"},
		{"open parenthesis", "example.invalid/ze(phyr"},
		{"close parenthesis", "example.invalid/ze)phyr"},
		{"parenthesised version", "example.invalid/zephyr(v2)"},
		// Allow-list: only ASCII letters, digits and - . _ ~ / ; no empty element; no element starting or ending with a dot.
		{"empty element", "example.invalid/a//b"},
		{"comma", "example.invalid/a,b"},
		{"square brackets", "a[b]"},
		{"curly braces", "a{b}"},
		{"slash star", "a/*b"},
		{"leading slash", "/leading"},
		{"trailing slash", "trailing/"},
		{"dot dot element", "example.invalid/../x"},
		{"dot element", "example.invalid/./x"},
		{"lone dot", "."},
		{"leading dot element", "example.invalid/.hidden"},
		{"trailing dot element", "example.invalid/dot."},
		{"trailing dot inside path", "example.invalid/dot./x"},
		{"non-ASCII letter", "example.invalid/zéphyr"},
		{"plus", "a+b"},
		{"colon", "a:b"},
		{"semicolon", "a;b"},
		{"equals", "a=b"},
		{"hash", "a#b"},
		{"percent", "a%b"},
		{"at sign", "a@b"},
		{"exclamation mark", "a!b"},
		{"dollar", "a$b"},
		{"apostrophe", "a'b"},
		{"pipe", "a|b"},
		{"ampersand", "a&b"},
		{"caret", "a^b"},
		{"star", "a*b"},
		{"question mark", "a?b"},
		{"angle brackets", "a<b>"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := rnRepo(t, rnWithProduct(rnCore(t), rnDoc(t, c.v)))
			before := rnSnap(t, dir)
			r := rnRun(t, dir, "-rename")
			rnWantErr(t, r, "identifiers.go_module")
			rnSame(t, c.name, before, rnSnap(t, dir))
		})
	}
}

// Values at the edge of the allow-list are accepted: go.mod holds the value, the imports follow, the go command
// reads the module back, and a second run (whose old path is now that value) is a no-op.
func TestF01_P4_Rename_PlainPathsAreAccepted(t *testing.T) {
	for _, v := range []string{
		"example.invalid/zephyr",
		"github.com/Org-Name/zephyr_x.v2",
		"example.invalid/zephyr/v2",
		"example.invalid/te~mp",
		"gopkg.in/yaml.v3",
	} {
		t.Run(v, func(t *testing.T) {
			dir := rnRepo(t, rnWithProduct(rnCore(t), rnDoc(t, v)))
			if r := rnRun(t, dir, "-rename"); r.code != 0 {
				t.Fatalf("gen -rename exited %d: %s", r.code, strings.TrimSpace(r.stderr))
			}
			if got, want := rnReadFile(t, dir, "go.mod"), "module "+v+"\n\ngo "+rnGoVersion(t)+"\n"; got != want {
				t.Errorf("go.mod = %q, want %q", got, want)
			}
			if got := rnReadFile(t, dir, "cmd/daemon/main.go"); !strings.Contains(got, "\""+v+"/internal/brand\"") || !strings.Contains(got, "core \""+v+"\"") {
				t.Errorf("cmd/daemon/main.go imports not rewritten to %q:\n%s", v, got)
			}
			for _, p := range rnTrackedGo(t, dir) {
				if !strings.HasPrefix(p, "product/") && strings.Contains(rnReadFile(t, dir, p), rnOld) {
					t.Errorf("%s still contains the old module path", p)
				}
			}
			if got := strings.TrimSpace(rnGo(t, dir, "list", "-f", "{{.ImportPath}}", "./internal/brand")); got != v+"/internal/brand" {
				t.Errorf("go list import path = %q, want %q", got, v+"/internal/brand")
			}
			first := rnSnap(t, dir)
			if r := rnRun(t, dir, "-rename"); r.code != 0 {
				t.Fatalf("second run exited %d: %s", r.code, strings.TrimSpace(r.stderr))
			}
			rnSame(t, "second run", first, rnSnap(t, dir))
		})
	}
}

// ---- failures in the repo or its files ----

func TestF01_P4_Rename_BadRepoFails(t *testing.T) {
	rnControl(t)
	v := rnGoVersion(t)
	good := func(t *testing.T) []rnFile { return rnWithProduct(rnCore(t), rnDoc(t, rnNew)) }
	without := func(files []rnFile, path string) []rnFile {
		var out []rnFile
		for _, f := range files {
			if f.path != path {
				out = append(out, f)
			}
		}
		return out
	}
	replace := func(files []rnFile, path, content string) []rnFile {
		var out []rnFile
		for _, f := range files {
			if f.path == path {
				f.content = content
			}
			out = append(out, f)
		}
		return out
	}
	cases := []struct {
		name    string
		files   func(t *testing.T) []rnFile
		mention string
	}{
		{"missing go.mod", func(t *testing.T) []rnFile { return without(good(t), "go.mod") }, "go.mod"},
		{"go.mod without a module line", func(t *testing.T) []rnFile { return replace(good(t), "go.mod", "go "+v+"\n") }, "go.mod"},
		{"go.mod module line without a path", func(t *testing.T) []rnFile { return replace(good(t), "go.mod", "module\n\ngo "+v+"\n") }, "go.mod"},
		// The old path must be a plain module path too, even though product.json is valid.
		{"go.mod quoted module path", func(t *testing.T) []rnFile {
			return replace(good(t), "go.mod", "module \""+rnOld+"\"\n\ngo "+v+"\n")
		}, "go.mod"},
		{"go.mod raw-quoted module path", func(t *testing.T) []rnFile {
			return replace(good(t), "go.mod", "module `"+rnOld+"`\n\ngo "+v+"\n")
		}, "go.mod"},
		{"go.mod module block", func(t *testing.T) []rnFile {
			return replace(good(t), "go.mod", "module (\n\t"+rnOld+"\n)\n\ngo "+v+"\n")
		}, "go.mod"},
		{"go.mod module path with a comma", func(t *testing.T) []rnFile {
			return replace(good(t), "go.mod", "module example.invalid/a,b\n\ngo "+v+"\n")
		}, "go.mod"},
		{"go.mod module path with brackets", func(t *testing.T) []rnFile {
			return replace(good(t), "go.mod", "module example.invalid/a[b]\n\ngo "+v+"\n")
		}, "go.mod"},
		{"go.mod module path with an empty element", func(t *testing.T) []rnFile {
			return replace(good(t), "go.mod", "module example.invalid//core\n\ngo "+v+"\n")
		}, "go.mod"},
		{"go.mod module path with a trailing slash", func(t *testing.T) []rnFile {
			return replace(good(t), "go.mod", "module "+rnOld+"/\n\ngo "+v+"\n")
		}, "go.mod"},
		{"go.mod module path with a dot dot element", func(t *testing.T) []rnFile {
			return replace(good(t), "go.mod", "module example.invalid/../core\n\ngo "+v+"\n")
		}, "go.mod"},
		{"go.mod module path with a non-ASCII letter", func(t *testing.T) []rnFile {
			return replace(good(t), "go.mod", "module example.invalid/cöre\n\ngo "+v+"\n")
		}, "go.mod"},
		{"missing product.json", func(t *testing.T) []rnFile { return without(good(t), "product/product.json") }, "product.json"},
		{"product.json is not JSON", func(t *testing.T) []rnFile { return replace(good(t), "product/product.json", "{") }, "product.json"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := rnRepo(t, c.files(t))
			before := rnSnap(t, dir)
			r := rnRun(t, dir, "-rename")
			rnWantErr(t, r, c.mention)
			rnSame(t, c.name, before, rnSnap(t, dir))
		})
	}

	t.Run("not a git repository", func(t *testing.T) {
		dir := t.TempDir()
		rnWrite(t, dir, good(t))
		before := rnSnap(t, dir)
		r := run(t, dir, append([]string{"GIT_CEILING_DIRECTORIES=" + filepath.Dir(dir)}, rnGitEnv...), "-rename")
		rnWantErr(t, r, "git")
		rnSame(t, "not a git repository", before, rnSnap(t, dir))
	})
}

// ---- flag misuse ----

func TestF01_P4_Rename_FlagMisuseFails(t *testing.T) {
	rnControl(t)
	cases := []struct {
		name string
		args []string
	}{
		{"with -repo", []string{"-rename", "-repo", "core"}},
		{"with -out", []string{"-rename", "-out", "."}},
		{"with -repo and -out", []string{"-rename", "-repo", "core", "-out", "."}},
		{"with a stray argument", []string{"-rename", "stray"}},
		{"flags before -rename", []string{"-repo", "core", "-rename"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := rnRepo(t, rnWithProduct(rnCore(t), rnDoc(t, rnNew)))
			before := rnSnap(t, dir)
			r := rnRun(t, dir, c.args...)
			rnWantErr(t, r)
			rnSame(t, c.name, before, rnSnap(t, dir))
		})
	}
}

// ---- which text is rewritten ----

// Every import form and the path boundary: the quoted old path and quoted old + "/..." change (imports,
// string constants, raw strings, quoted text in comments), near misses and unquoted comment text do not.
func TestF01_P4_Rename_ImportPathBoundary(t *testing.T) {
	paths := []struct {
		path    string
		changes bool
	}{
		{rnOld, true},
		{rnOld + "/internal/brand", true},
		{rnOld + "/x/y", true},
		{rnOld + "/v2", true},
		{rnOld + "2/x", false},
		{rnOld + "x", false},
		{"example.invalid/cor", false},
		{rnOld + ".v2", false},
		{"example.invalid/coreX/core", false},
		{"example.invalid/Core/x", false},
		{"other.invalid/" + rnOld + "/x", false},
		{"example.invalid/other", false},
		{"fmt", false},
	}
	line := func(i int, path string) string {
		switch i % 4 {
		case 0:
			return `_ "` + path + `"`
		case 1:
			return fmt.Sprintf(`al%d "%s"`, i, path)
		case 2:
			return `. "` + path + `"`
		}
		return `"` + path + `"`
	}
	build := func(rewrite bool) string {
		var b strings.Builder
		b.WriteString("package edge\n\nimport (\n")
		for i, p := range paths {
			path := p.path
			if rewrite && p.changes {
				path = rnNew + strings.TrimPrefix(path, rnOld)
			}
			b.WriteString("\t" + line(i, path) + "\n")
		}
		b.WriteString(")\n\n")
		for _, p := range []string{rnOld + "/single", rnOld + "/aliased", rnOld + "/inline"} {
			if rewrite {
				p = rnNew + strings.TrimPrefix(p, rnOld)
			}
			switch {
			case strings.HasSuffix(p, "single"):
				fmt.Fprintf(&b, "import \"%s\"\n", p)
			case strings.HasSuffix(p, "aliased"):
				fmt.Fprintf(&b, "import ali \"%s\"\n", p)
			default:
				fmt.Fprintf(&b, "import ( \"%s\" )\n", p)
			}
		}
		// Quoted occurrences outside import lines count too; an unquoted one in a comment does not.
		o, n := rnOld, rnOld
		if rewrite {
			n = rnNew
		}
		b.WriteString("\nconst want = \"" + n + "/internal/x\"\nconst raw = `" + n + "/raw`\nconst whole = \"" + n + "\"\n")
		b.WriteString("// see \"" + n + "/x\"\n")
		b.WriteString("// " + o + "/x without quotes\n")
		return b.String()
	}
	files := rnWithProduct(rnCore(t), rnDoc(t, rnNew))
	files = append(files,
		rnFile{path: "edge/edge.go", content: build(false)},
		rnFile{path: "edge/edge_test.go", content: strings.Replace(build(false), "package edge", "package edge_test", 1)},
	)
	dir := rnRepo(t, files)
	r := rnRun(t, dir, "-rename")
	if r.code != 0 {
		t.Fatalf("gen -rename exited %d: %s", r.code, strings.TrimSpace(r.stderr))
	}
	if got, want := rnReadFile(t, dir, "edge/edge.go"), build(true); got != want {
		t.Errorf("edge/edge.go:\n%s\nwant:\n%s", got, want)
	}
	if got, want := rnReadFile(t, dir, "edge/edge_test.go"), strings.Replace(build(true), "package edge", "package edge_test", 1); got != want {
		t.Errorf("edge/edge_test.go (a _test.go file counts):\n%s\nwant:\n%s", got, want)
	}
}

// Tracked .go files are found whatever their name or place, and their other bytes and mode survive.
func TestF01_P4_Rename_RewritesTrackedGoFiles(t *testing.T) {
	imp := "import \"" + rnOld + "/x\"\n"
	cases := []rnFile{
		{path: "odd names/ünï.go", content: "package odd\n\n" + imp},
		{path: "productivity/p.go", content: "package productivity\n\n" + imp}, // starts with "product" but is not product/
		{path: "a/b/c/deep_test.go", content: "package c\n\n" + imp},
		{path: "crlf.go", content: "package crlf\r\n\r\n" + strings.TrimSuffix(imp, "\n") + "\r\n\r\nvar _ = 1"}, // CRLF, no final newline
		{path: "tool.go", content: "package tool\n\n" + imp + "\n// keep\ttabs  and   spaces\n", mode: 0o755},
		{path: "private.go", content: "package private\n\n" + imp, mode: 0o600},
	}
	files := rnWithProduct(rnCore(t), rnDoc(t, rnNew))
	files = append(files, cases...)
	dir := rnRepo(t, files)
	r := rnRun(t, dir, "-rename")
	if r.code != 0 {
		t.Fatalf("gen -rename exited %d: %s", r.code, strings.TrimSpace(r.stderr))
	}
	for _, c := range cases {
		want := strings.Replace(c.content, `"`+rnOld+`/x"`, `"`+rnNew+`/x"`, 1)
		if got := rnReadFile(t, dir, c.path); got != want {
			t.Errorf("%s = %q, want %q", c.path, got, want)
		}
		info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(c.path)))
		if err != nil {
			t.Fatal(err)
		}
		wantMode := c.mode
		if wantMode == 0 {
			wantMode = 0o644
		}
		if info.Mode().Perm() != wantMode {
			t.Errorf("%s mode = %04o, want %04o", c.path, info.Mode().Perm(), wantMode)
		}
	}
}

// Untracked .go files, everything under product/, go.work and non-.go files keep the old path, and no file is added.
func TestF01_P4_Rename_LeavesOtherFilesAlone(t *testing.T) {
	text := "see " + rnOld + "/internal/brand for details\n"
	imp := "package p\n\nimport \"" + rnOld + "/internal/brand\"\n"
	files := rnWithProduct(rnCore(t), rnDoc(t, rnNew))
	files = append(files,
		rnFile{path: "internal/brand/untracked.go", content: imp, untracked: true},
		rnFile{path: "product/tool.go", content: imp},
		rnFile{path: "product/sub/deeper.go", content: imp},
		rnFile{path: "product/notes.md", content: text},
		rnFile{path: "README.md", content: text},
		rnFile{path: "docs/notes.txt", content: text},
		rnFile{path: "Makefile", content: "build:\n\tgo build " + rnOld + "/cmd/daemon\n"},
		rnFile{path: "testdata/fixture.go.txt", content: imp},
		rnFile{path: ".github/workflows/ci.yml", content: "name: " + rnOld + "\n"},
	)
	dir := rnRepo(t, files)
	// go.work already holds `use (. ./product)`; give it the old path in a comment too.
	rnWrite(t, dir, []rnFile{{path: "go.work", content: "// " + rnOld + "\n" + rnReadFile(t, dir, "go.work")}})
	rnGit(t, dir, "add", "go.work")
	before := rnSnap(t, dir)
	r := rnRun(t, dir, "-rename")
	if r.code != 0 {
		t.Fatalf("gen -rename exited %d: %s", r.code, strings.TrimSpace(r.stderr))
	}
	rnWantChanged(t, before, rnSnap(t, dir), rnBaseChanged)
}

// go.mod: only the path on the module line changes; comments, other lines, spacing and line endings stay.
func TestF01_P4_Rename_GoModOnlyModuleLine(t *testing.T) {
	v := rnGoVersion(t)
	rest := "\ngo " + v + "\n\nrequire " + rnOld + "/other v1.0.0\n\nreplace " + rnOld + "/other => ./other\n"
	cases := []struct{ name, in, want string }{
		{
			"comments and other lines",
			"// Deprecated: " + rnOld + " is going away.\nmodule " + rnOld + " // keep this comment\n" + rest,
			"// Deprecated: " + rnOld + " is going away.\nmodule " + rnNew + " // keep this comment\n" + rest,
		},
		{
			"no final newline",
			"module " + rnOld,
			"module " + rnNew,
		},
		{
			"CRLF line endings",
			"module " + rnOld + "\r\n\r\ngo " + v + "\r\n",
			"module " + rnNew + "\r\n\r\ngo " + v + "\r\n",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			files := rnWithProduct(rnCore(t), rnDoc(t, rnNew))
			for i := range files {
				if files[i].path == "go.mod" {
					files[i].content = c.in
				}
			}
			dir := rnRepo(t, files)
			r := rnRun(t, dir, "-rename")
			if r.code != 0 {
				t.Fatalf("gen -rename exited %d: %s", r.code, strings.TrimSpace(r.stderr))
			}
			if got := rnReadFile(t, dir, "go.mod"); got != c.want {
				t.Errorf("go.mod = %q, want %q", got, c.want)
			}
		})
	}
}

// ---- no-op and idempotence ----

func TestF01_P4_Rename_SamePathChangesNothing(t *testing.T) {
	dir := rnRepo(t, rnWithProduct(rnCore(t), rnDoc(t, rnOld)))
	before := rnSnap(t, dir)
	r := rnRun(t, dir, "-rename")
	if r.code != 0 {
		t.Fatalf("old path equal to new path: exit %d, want 0: %s", r.code, strings.TrimSpace(r.stderr))
	}
	rnSame(t, "old == new", before, rnSnap(t, dir))
}

func TestF01_P4_Rename_Idempotent(t *testing.T) {
	for _, newPath := range []string{rnNew, rnOld + "/v2"} { // the second extends the old path
		t.Run(newPath, func(t *testing.T) {
			dir := rnRepo(t, rnWithProduct(rnCore(t), rnDoc(t, newPath)))
			start := rnSnap(t, dir)
			if r := rnRun(t, dir, "-rename"); r.code != 0 {
				t.Fatalf("first run exited %d: %s", r.code, strings.TrimSpace(r.stderr))
			}
			first := rnSnap(t, dir)
			rnWantChanged(t, start, first, rnBaseChanged) // the first run did the rename
			if got := rnReadFile(t, dir, "go.mod"); !strings.HasPrefix(got, "module "+newPath+"\n") {
				t.Fatalf("go.mod after the first run = %q", got)
			}
			if r := rnRun(t, dir, "-rename"); r.code != 0 {
				t.Fatalf("second run exited %d: %s", r.code, strings.TrimSpace(r.stderr))
			}
			rnSame(t, "second run", first, rnSnap(t, dir))
		})
	}
}

// ---- all or nothing ----

// A tracked .go path that cannot be read makes the run fail with the tree untouched, whichever sorts first.
// The path is a directory in the working tree (git ls-files still lists it), so reading fails for every uid.
func TestF01_P4_Rename_UnreadableFileLeavesTreeUntouched(t *testing.T) {
	imp := "package p\n\nimport \"" + rnOld + "/x\"\n"
	cases := []struct{ name, changes, unreadable string }{
		{"changing file sorts first", "aa_changes.go", "zz_unreadable.go"},
		{"unreadable file sorts first", "zz_changes.go", "aa_unreadable.go"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			files := rnWithProduct(rnCore(t), rnDoc(t, rnNew))
			files = append(files, rnFile{path: c.changes, content: imp}, rnFile{path: c.unreadable, content: imp})
			dir := rnRepo(t, files)
			bad := filepath.Join(dir, c.unreadable)
			if err := os.Remove(bad); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(bad, 0o755); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(rnGit(t, dir, "ls-files"), c.unreadable) {
				t.Fatalf("control: git ls-files no longer lists %s", c.unreadable)
			}
			before := rnSnap(t, dir)
			r := rnRun(t, dir, "-rename")
			rnWantErr(t, r)
			rnSame(t, c.name, before, rnSnap(t, dir))
			if info, err := os.Stat(bad); err != nil || !info.IsDir() {
				t.Errorf("%s is no longer the directory the test made: %v", c.unreadable, err)
			}
			if got := rnReadFile(t, dir, c.changes); got != imp {
				t.Errorf("%s changed in a failed run: %q", c.changes, got)
			}
		})
	}
}

// A file that cannot be written is the other half-written risk. Either rename succeeds on every file (a
// builder that replaces files through a rename of a temp file can write a 0444 file) or it fails and the
// whole tree is byte-identical; nothing in between.
func TestF01_P4_Rename_WriteFailureIsAllOrNothing(t *testing.T) {
	imp := "package p\n\nimport \"" + rnOld + "/x\"\n"
	files := rnWithProduct(rnCore(t), rnDoc(t, rnNew))
	files = append(files,
		rnFile{path: "aa_first.go", content: imp},
		rnFile{path: "mm_readonly.go", content: imp, mode: 0o444},
		rnFile{path: "zz_last.go", content: imp},
	)
	dir := rnRepo(t, files)
	before := rnSnap(t, dir)
	r := rnRun(t, dir, "-rename")
	after := rnSnap(t, dir)
	if r.code != 0 {
		rnWantErr(t, r)
		rnSame(t, "failed run", before, after)
		return
	}
	rnWantChanged(t, before, after, append([]string{"aa_first.go", "mm_readonly.go", "zz_last.go"}, rnBaseChanged...))
	if got := after["mm_readonly.go"]; !strings.HasPrefix(got, "0444|") {
		t.Errorf("mm_readonly.go mode lost: %.5s", got)
	}
}

// ---- symlinks ----

// A tracked *.go symlink stays a symlink with the same target text. When it points at another tracked file in
// the repo, that file is rewritten exactly once (the new path extends the old one, so a second rewrite shows).
func TestF01_P4_Rename_SymlinkToTrackedFileStaysALink(t *testing.T) {
	newPath := rnOld + "/v2"
	files := rnWithProduct(rnCore(t), rnDoc(t, newPath))
	files = append(files,
		rnFile{path: "pkg/real.go", content: "package pkg\n\nimport \"" + rnOld + "/x\"\n"},
		rnFile{path: "pkg/link.go", link: "real.go"},
		rnFile{path: "other/up.go", link: "../pkg/real.go"},
	)
	dir := rnRepo(t, files)
	before := rnSnap(t, dir)
	r := rnRun(t, dir, "-rename")
	if r.code != 0 {
		t.Fatalf("gen -rename exited %d: %s", r.code, strings.TrimSpace(r.stderr))
	}
	rnWantChanged(t, before, rnSnap(t, dir), append([]string{"pkg/real.go"}, rnBaseChanged...))
	if got, want := rnReadFile(t, dir, "pkg/real.go"), "package pkg\n\nimport \""+newPath+"/x\"\n"; got != want {
		t.Errorf("pkg/real.go = %q, want %q (rewritten once)", got, want)
	}
	rnWantLink(t, dir, "pkg/link.go", "real.go")
	rnWantLink(t, dir, "other/up.go", "../pkg/real.go")
}

// A tracked symlink to a file outside the repo is left as it is, and the file it points at is not touched.
func TestF01_P4_Rename_SymlinkToOutsideFileIsLeftAlone(t *testing.T) {
	outside := t.TempDir()
	target := filepath.Join(outside, "ext.go")
	rnWrite(t, outside, []rnFile{{path: "ext.go", content: "package ext\n\nimport \"" + rnOld + "/x\"\n"}})
	files := rnWithProduct(rnCore(t), rnDoc(t, rnNew))
	files = append(files, rnFile{path: "ext_link.go", link: target})
	dir := rnRepo(t, files)
	before, outsideBefore := rnSnap(t, dir), rnSnap(t, outside)
	r := rnRun(t, dir, "-rename")
	if r.code != 0 {
		t.Fatalf("gen -rename exited %d: %s", r.code, strings.TrimSpace(r.stderr))
	}
	rnWantChanged(t, before, rnSnap(t, dir), rnBaseChanged)
	rnSame(t, "file outside the repo", outsideBefore, rnSnap(t, outside))
	rnWantLink(t, dir, "ext_link.go", target)
}

func rnWantLink(t *testing.T, dir, rel, target string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	info, err := os.Lstat(p)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("%s is no longer a symlink (mode %v)", rel, info.Mode())
		return
	}
	if got, err := os.Readlink(p); err != nil || got != target {
		t.Errorf("%s points at %q (%v), want %q", rel, got, err, target)
	}
}

// ---- symlinked directories ----

// rnLinkDir replaces the directory rel of a staged repo by a symlink to target. git ls-files still lists the
// files that were staged under it.
func rnLinkDir(t *testing.T, dir, rel, target, tracked string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.RemoveAll(p); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, p); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rnGit(t, dir, "ls-files"), tracked) {
		t.Fatalf("control: git ls-files no longer lists %s", tracked)
	}
}

// A tracked path that resolves through a symlinked directory is refused, whether the link leaves the repo or
// stays inside it, and nothing is written, on either side of the link.
func TestF01_P4_Rename_SymlinkedDirectoryIsRefused(t *testing.T) {
	imp := "package pkg\n\nimport \"" + rnOld + "/x\"\n"
	t.Run("to a directory outside the repo", func(t *testing.T) {
		outside := t.TempDir()
		rnWrite(t, outside, []rnFile{{path: "real.go", content: imp}})
		files := append(rnWithProduct(rnCore(t), rnDoc(t, rnNew)), rnFile{path: "pkg/real.go", content: imp})
		dir := rnRepo(t, files)
		rnLinkDir(t, dir, "pkg", outside, "pkg/real.go")
		before, outsideBefore := rnSnap(t, dir), rnSnap(t, outside)
		r := rnRun(t, dir, "-rename")
		rnWantErr(t, r, "pkg/real.go")
		rnSame(t, "repo", before, rnSnap(t, dir))
		rnSame(t, "directory outside the repo", outsideBefore, rnSnap(t, outside))
		rnWantLink(t, dir, "pkg", outside)
	})
	t.Run("to a directory inside the repo", func(t *testing.T) {
		files := append(rnWithProduct(rnCore(t), rnDoc(t, rnNew)),
			rnFile{path: "pkg/real.go", content: imp},
			rnFile{path: "elsewhere/real.go", content: imp},
		)
		dir := rnRepo(t, files)
		rnLinkDir(t, dir, "pkg", "elsewhere", "pkg/real.go")
		before := rnSnap(t, dir)
		r := rnRun(t, dir, "-rename")
		rnWantErr(t, r)
		rnSame(t, "repo", before, rnSnap(t, dir))
		rnWantLink(t, dir, "pkg", "elsewhere")
	})
}

// ---- staging failure ----

// Two files would change, one in a writable directory and one in a directory with mode 0555. Either the rename
// completes on both (root, or a writer that needs no new file in that directory), or it fails with a "gen: " line
// and the tree is byte-identical. In both outcomes no temp file is left anywhere in the tree.
func TestF01_P4_Rename_StagingFailureLeavesNoTempFiles(t *testing.T) {
	imp := "package p\n\nimport \"" + rnOld + "/x\"\n"
	cases := []struct{ name, open, locked string }{
		{"writable file sorts first", "aa_open/x.go", "zz_locked/x.go"},
		{"writable file sorts last", "zz_open/x.go", "aa_locked/x.go"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			files := rnWithProduct(rnCore(t), rnDoc(t, rnNew))
			files = append(files, rnFile{path: c.open, content: imp}, rnFile{path: c.locked, content: imp})
			dir := rnRepo(t, files)
			locked := filepath.Join(dir, filepath.Dir(c.locked))
			if err := os.Chmod(locked, 0o555); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.Chmod(locked, 0o755) }) // runs before the temp dir is removed
			before := rnSnap(t, dir)
			r := rnRun(t, dir, "-rename")
			after := rnSnap(t, dir)
			for p := range after {
				if _, ok := before[p]; !ok {
					t.Errorf("%s is left in the tree (temp file or new file)", p)
				}
			}
			if r.code != 0 {
				rnWantErr(t, r)
				rnSame(t, "failed run", before, after)
				return
			}
			rnWantChanged(t, before, after, append([]string{c.open, c.locked}, rnBaseChanged...))
		})
	}
}
