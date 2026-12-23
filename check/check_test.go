package main_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

var checkBin string

// TestMain builds the check command once; every test then runs the binary.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "checkbin")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	checkBin = filepath.Join(dir, "check")
	if out, err := exec.Command("go", "build", "-o", checkBin, ".").CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "build check: %v\n%s", err, out)
		os.RemoveAll(dir)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

type result struct {
	code           int
	stdout, stderr string
}

func run(t *testing.T, dir string, args ...string) result {
	t.Helper()
	cmd := exec.Command(checkBin, args...)
	cmd.Dir = dir
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	err := cmd.Run()
	code := 0
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("running check: %v", err)
	}
	return result{code, so.String(), se.String()}
}

// withPrefix returns the lines of s that start with prefix, prefix removed.
func withPrefix(s, prefix string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimRight(l, "\r"), prefix); ok {
			out = append(out, rest)
		}
	}
	return out
}

func sorted(s []string) []string {
	c := append([]string(nil), s...)
	sort.Strings(c)
	return c
}

func write(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func fixture(t *testing.T, name string, f func(m map[string]any)) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	if f == nil {
		return data
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	f(m)
	return marshal(t, m)
}

func marshal(t *testing.T, v any) []byte {
	t.Helper()
	out, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func ids(m map[string]any) map[string]any { return m["identifiers"].(map[string]any) }

func published(m map[string]any) { ids(m)["published"] = true }

// snapshotOf is the expected snapshot for a product: its identifiers without "published".
func snapshotOf(t *testing.T, product []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(product, &m); err != nil {
		t.Fatal(err)
	}
	s := map[string]any{}
	for k, v := range ids(m) {
		if k != "published" {
			s[k] = v
		}
	}
	return s
}

func readJSON(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return m
}

const snapshotName = "published-identifiers.json"

var layouts = []string{"root", "product"}

// setup writes doc where check will look for it. It returns the run dir and the
// snapshot path (next to the product.json that is read).
func setup(t *testing.T, layout string, doc []byte) (dir, snap string) {
	t.Helper()
	dir = t.TempDir()
	d := dir
	if layout == "product" {
		d = filepath.Join(dir, "product")
	}
	write(t, filepath.Join(d, "product.json"), doc)
	return dir, filepath.Join(d, snapshotName)
}

// fixtureNulls are the nulls of testdata/with_nulls.json, the whole null set of product.json before
// identifiers.go_module and identifiers.github_org were committed (slice R01).
var fixtureNulls = []string{
	"domain", "legal_entity", "legal_address", "support_email", "security_email",
	"identifiers.apple_bundle_id", "identifiers.apple_team_id", "identifiers.android_application_id",
	"identifiers.go_module", "identifiers.github_org", "identifiers.firebase_project_id",
	"plans[0].price_monthly", "plans[0].price_yearly", "plans[1].price_monthly", "plans[1].price_yearly",
}

// wantNulls are the nulls the committed product.json still has: the fixture set without the two identifiers
// that R01 sets (Q-18), plus the top-level release_public_key that S03b adds (D-48). legal_entity is now
// set (M10-S3), so it is not listed.
var wantNulls = []string{
	"domain", "legal_address", "support_email", "security_email",
	"identifiers.apple_bundle_id", "identifiers.apple_team_id", "identifiers.android_application_id",
	"identifiers.firebase_project_id",
	"plans[0].price_monthly", "plans[0].price_yearly", "plans[1].price_monthly", "plans[1].price_yearly",
	"release_public_key",
}

func TestF01_A3_CommittedFile_ReleaseListsEveryNull(t *testing.T) {
	r := run(t, "..", "--release")
	if r.code == 0 {
		t.Fatalf("--release on the committed file must exit non-zero; stderr:\n%s", r.stderr)
	}
	got := withPrefix(r.stderr, "null: ")
	if len(got) != 13 {
		t.Errorf("want exactly 13 null lines, got %d: %q", len(got), got)
	}
	for _, n := range got {
		if n == "identifiers.go_module" || n == "identifiers.github_org" {
			t.Errorf("%s is set in the committed file and must not be listed", n)
		}
	}
	if !reflect.DeepEqual(got, wantNulls) {
		t.Fatalf("null lines\n got: %q\nwant: %q\nstderr:\n%s", got, wantNulls, r.stderr)
	}
	if exists(filepath.Join("..", snapshotName)) {
		t.Error("an unpublished product must not get a snapshot")
	}
}

// Q-18 (D-46): the committed file sets identifiers.github_org and identifiers.go_module, typed nowhere else.
// Every expected string is built from the committed file at run time.
func TestF01_Q18_CommittedIdentifiers(t *testing.T) {
	doc, err := os.ReadFile(filepath.Join("..", "product.json"))
	if err != nil {
		t.Fatal(err)
	}
	var p struct {
		Slug        string `json:"slug"`
		Identifiers struct {
			Published bool    `json:"published"`
			GoModule  *string `json:"go_module"`
			GitHubOrg *string `json:"github_org"`
		} `json:"identifiers"`
	}
	if err := json.Unmarshal(doc, &p); err != nil {
		t.Fatal(err)
	}
	if p.Identifiers.Published {
		t.Error("identifiers.published must stay false")
	}
	if p.Identifiers.GoModule == nil || p.Identifiers.GitHubOrg == nil {
		t.Fatalf("identifiers.go_module and identifiers.github_org must both be set, got go_module=%v github_org=%v",
			p.Identifiers.GoModule, p.Identifiers.GitHubOrg)
	}
	mod, org := *p.Identifiers.GoModule, *p.Identifiers.GitHubOrg
	if want := "github.com/" + org + "/" + p.Slug; mod != want {
		t.Errorf("identifiers.go_module = %q, want %q (github.com/<github_org>/<slug>, no /v2, no .git)", mod, want)
	}

	// The four repo URL masks derive from these two values: the committed file itself masks them.
	var urls []string
	for _, repo := range []string{"", "-apps", "-cloud", "-product"} {
		u := "github.com/" + org + "/" + p.Slug + repo
		urls = append(urls, "https://"+u, "https://"+u+".git")
	}
	dir := mkRepoDoc(t, doc, map[string]string{
		"go.mod":                   "module " + mod + "\n\ngo 1.27.4\n",
		"cmd/x/main.go":            "package main\n\nimport _ \"" + mod + "/internal/brand\"\n",
		"README.md":                strings.Join(urls, "\n") + "\n",
		".github/workflows/ci.yml": "steps:\n  - run: echo " + urls[0] + "\n",
	})
	wantHits(t, scan(t, dir))
	// The mask is not a blanket: a bare slug next to them still fails.
	dir = mkRepoDoc(t, doc, map[string]string{"go.mod": "module " + mod + "\n// " + p.Slug + "\n"})
	wantHits(t, scan(t, dir), hit("go.mod", 2, p.Slug))
}

func TestF01_A3_CommittedFile_NoReleaseExitsZero(t *testing.T) {
	r := run(t, "..")
	if r.code != 0 {
		t.Fatalf("without --release the committed file must pass, exit %d; stderr:\n%s", r.code, r.stderr)
	}
	if n := withPrefix(r.stdout+"\n"+r.stderr, "null: "); len(n) != 0 {
		t.Errorf("without --release no null lines are expected, got %q", n)
	}
}

func TestF01_A3_NullsListedFromFixture(t *testing.T) {
	dir, _ := setup(t, "root", fixture(t, "with_nulls.json", nil))
	r := run(t, dir, "--release")
	if r.code == 0 {
		t.Fatal("--release with nulls must exit non-zero")
	}
	if got := withPrefix(r.stderr, "null: "); !reflect.DeepEqual(got, fixtureNulls) {
		t.Fatalf("null lines\n got: %q\nwant: %q", got, fixtureNulls)
	}
	// A single null is reported on its own.
	dir, _ = setup(t, "root", fixture(t, "complete.json", func(m map[string]any) {
		m["plans"].([]any)[1].(map[string]any)["price_yearly"] = nil
	}))
	r = run(t, dir, "--release")
	if r.code == 0 {
		t.Fatal("one remaining null must still fail --release")
	}
	if got, want := withPrefix(r.stderr, "null: "), []string{"plans[1].price_yearly"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("null lines got %q, want %q", got, want)
	}
}

func TestF01_A3_NoNulls_ReleaseExitsZero(t *testing.T) {
	dir, snap := setup(t, "root", fixture(t, "complete.json", nil))
	r := run(t, dir, "--release")
	if r.code != 0 {
		t.Fatalf("complete file must pass --release, exit %d; stderr:\n%s", r.code, r.stderr)
	}
	if n := withPrefix(r.stderr, "null: "); len(n) != 0 {
		t.Errorf("unexpected null lines %q", n)
	}
	if exists(snap) {
		t.Error("published is false: the snapshot must not be written")
	}
	if r := run(t, dir); r.code != 0 {
		t.Errorf("complete file must pass without --release, exit %d", r.code)
	}
}

func TestF01_A3_RootResolution_ProductSubdir(t *testing.T) {
	dir, _ := setup(t, "product", fixture(t, "with_nulls.json", nil))
	r := run(t, dir, "--release")
	if r.code == 0 {
		t.Fatal("--release must read ./product/product.json and fail on its nulls")
	}
	if got := withPrefix(r.stderr, "null: "); !reflect.DeepEqual(got, fixtureNulls) {
		t.Fatalf("null lines\n got: %q\nwant: %q", got, fixtureNulls)
	}
	if r := run(t, dir); r.code != 0 {
		t.Fatalf("without --release the nulls are fine, exit %d; stderr:\n%s", r.code, r.stderr)
	}
}

func TestF01_A3_RootResolution_ProductSubdirWins(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "product", "product.json"), fixture(t, "complete.json", nil))
	write(t, filepath.Join(dir, "product.json"), fixture(t, "with_nulls.json", nil))
	r := run(t, dir, "--release")
	if r.code != 0 {
		t.Fatalf("./product/product.json (complete) must be preferred over ./product.json, exit %d; stderr:\n%s", r.code, r.stderr)
	}
}

func TestF01_A3_RootResolution_NoFile(t *testing.T) {
	for _, args := range [][]string{{}, {"--release"}} {
		r := run(t, t.TempDir(), args...)
		if r.code == 0 {
			t.Errorf("args %v: no product.json anywhere must exit non-zero", args)
		}
		if strings.TrimSpace(r.stderr) == "" {
			t.Errorf("args %v: expected a message on stderr", args)
		}
	}
}

func TestF01_E2_InvalidFileFailsWithoutRelease(t *testing.T) {
	cases := []struct {
		name string
		doc  []byte
	}{
		{"slug uppercase", fixture(t, "complete.json", func(m map[string]any) { m["slug"] = "Ab" })},
		{"slug one char", fixture(t, "complete.json", func(m map[string]any) { m["slug"] = "a" })},
		{"slug leading digit", fixture(t, "complete.json", func(m map[string]any) { m["slug"] = "1ab" })},
		{"slug 32 chars", fixture(t, "complete.json", func(m map[string]any) { m["slug"] = "a" + strings.Repeat("b", 31) })},
		{"unknown field", fixture(t, "complete.json", func(m map[string]any) { m["bogus_field"] = 1 })},
		{"duplicate plan id", fixture(t, "complete.json", func(m map[string]any) {
			m["plans"].([]any)[1].(map[string]any)["id"] = "solo"
		})},
		{"duplicate region id", fixture(t, "complete.json", func(m map[string]any) {
			m["regions"].([]any)[1].(map[string]any)["id"] = "iad"
		})},
		{"malformed json", []byte(`{"slug": `)},
		{"trailing data", append(fixture(t, "complete.json", nil), []byte("\n{}")...)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for _, args := range [][]string{{}, {"--release"}} {
				dir, _ := setup(t, "root", c.doc)
				r := run(t, dir, args...)
				if r.code == 0 {
					t.Errorf("args %v: invalid file must exit non-zero", args)
				}
				if strings.TrimSpace(r.stderr) == "" {
					t.Errorf("args %v: expected a message on stderr", args)
				}
			}
		})
	}
}

func TestF01_E1_Published_NoSnapshot_WritesSnapshotThenEnforcesIt(t *testing.T) {
	for _, layout := range layouts {
		t.Run(layout, func(t *testing.T) {
			doc := fixture(t, "complete.json", published)
			dir, snap := setup(t, layout, doc)
			r := run(t, dir, "--release")
			if r.code != 0 {
				t.Fatalf("exit %d; stderr:\n%s", r.code, r.stderr)
			}
			if !exists(snap) {
				t.Fatalf("snapshot %s was not written", snap)
			}
			if got, want := readJSON(t, snap), snapshotOf(t, doc); !reflect.DeepEqual(got, want) {
				t.Fatalf("snapshot content\n got: %v\nwant: %v", got, want)
			}
			if layout == "product" && exists(filepath.Join(dir, snapshotName)) {
				t.Error("snapshot must sit next to product.json, not in the run dir")
			}
			// Second run: the snapshot now exists and matches.
			if r := run(t, dir, "--release"); r.code != 0 {
				t.Fatalf("second run exit %d; stderr:\n%s", r.code, r.stderr)
			}
			// The snapshot is now enforced.
			write(t, filepath.Join(filepath.Dir(snap), "product.json"), fixture(t, "complete.json", func(m map[string]any) {
				published(m)
				ids(m)["apple_bundle_id"] = "invalid.example.renamed"
			}))
			r = run(t, dir, "--release")
			if r.code == 0 {
				t.Fatal("a changed identifier after the snapshot was written must be refused")
			}
			if got, want := withPrefix(r.stderr, "changed: "), []string{"identifiers.apple_bundle_id"}; !reflect.DeepEqual(got, want) {
				t.Fatalf("changed lines got %q, want %q", got, want)
			}
		})
	}
}

func TestF01_E1_Published_MatchingSnapshot_Passes(t *testing.T) {
	for _, layout := range layouts {
		t.Run(layout, func(t *testing.T) {
			doc := fixture(t, "complete.json", published)
			dir, snap := setup(t, layout, doc)
			// Different key order and layout than the tool would write: only values matter.
			raw := []byte(`{"url_scheme":"fixture","firebase_project_id":"fixture-project","github_org":"fixture-org",` +
				`"go_module":"example.invalid/fixture","android_application_id":"invalid.example.fixture",` +
				`"apple_team_id":"TEAM000000","apple_bundle_id":"invalid.example.fixture"}`)
			write(t, snap, raw)
			r := run(t, dir, "--release")
			if r.code != 0 {
				t.Fatalf("matching snapshot must pass, exit %d; stderr:\n%s", r.code, r.stderr)
			}
			if c := withPrefix(r.stderr, "changed: "); len(c) != 0 {
				t.Errorf("unexpected changed lines %q", c)
			}
			if got, _ := os.ReadFile(snap); !bytes.Equal(got, raw) {
				t.Error("a matching snapshot must not be rewritten")
			}
		})
	}
}

func TestF01_E1_Published_ChangedIdentifier_Refused(t *testing.T) {
	type tc struct {
		name        string
		snapshot    func(s map[string]any) // how the snapshot differs from the product
		product     func(m map[string]any) // optional change to the product file
		wantChanged []string
		wantNulls   []string
	}
	var cases []tc
	for _, f := range []string{
		"apple_bundle_id", "apple_team_id", "android_application_id", "url_scheme",
		"go_module", "github_org", "firebase_project_id",
	} {
		cases = append(cases, tc{
			name:        "differs " + f,
			snapshot:    func(s map[string]any) { s[f] = "invalid.example.other" },
			wantChanged: []string{"identifiers." + f},
		})
	}
	cases = append(cases,
		tc{
			name:        "missing from snapshot",
			snapshot:    func(s map[string]any) { delete(s, "apple_team_id") },
			wantChanged: []string{"identifiers.apple_team_id"},
		},
		tc{
			name:        "only in snapshot",
			snapshot:    func(s map[string]any) { s["extra_id"] = "x" },
			wantChanged: []string{"identifiers.extra_id"},
		},
		tc{
			name:        "value to null in snapshot",
			snapshot:    func(s map[string]any) { s["go_module"] = nil },
			wantChanged: []string{"identifiers.go_module"},
		},
		tc{
			name:        "null in product, value in snapshot",
			product:     func(m map[string]any) { ids(m)["go_module"] = nil },
			wantChanged: []string{"identifiers.go_module"},
			wantNulls:   []string{"identifiers.go_module"},
		},
		tc{
			name: "two differences",
			snapshot: func(s map[string]any) {
				s["apple_bundle_id"] = "invalid.example.other"
				s["url_scheme"] = "other"
			},
			wantChanged: []string{"identifiers.apple_bundle_id", "identifiers.url_scheme"},
		},
	)
	for _, layout := range layouts {
		for _, c := range cases {
			t.Run(layout+"/"+c.name, func(t *testing.T) {
				snapSrc := fixture(t, "complete.json", published) // the identifiers as they were published
				doc := fixture(t, "complete.json", func(m map[string]any) {
					published(m)
					if c.product != nil {
						c.product(m)
					}
				})
				dir, snap := setup(t, layout, doc)
				s := snapshotOf(t, snapSrc)
				if c.snapshot != nil {
					c.snapshot(s)
				}
				raw := marshal(t, s)
				write(t, snap, raw)
				r := run(t, dir, "--release")
				if r.code == 0 {
					t.Fatalf("published identifier change must exit non-zero; stderr:\n%s", r.stderr)
				}
				if got := sorted(withPrefix(r.stderr, "changed: ")); !reflect.DeepEqual(got, sorted(c.wantChanged)) {
					t.Errorf("changed lines\n got: %q\nwant: %q\nstderr:\n%s", got, c.wantChanged, r.stderr)
				}
				if got := withPrefix(r.stderr, "null: "); !reflect.DeepEqual(got, c.wantNulls) {
					t.Errorf("null lines got %q, want %q", got, c.wantNulls)
				}
				if got, _ := os.ReadFile(snap); !bytes.Equal(got, raw) {
					t.Error("the snapshot must not be modified by a refused run")
				}
			})
		}
	}
}

func TestF01_E1_Published_NullIdentifier_NoSnapshot_NotWritten(t *testing.T) {
	for _, layout := range layouts {
		t.Run(layout, func(t *testing.T) {
			dir, snap := setup(t, layout, fixture(t, "complete.json", func(m map[string]any) {
				published(m)
				ids(m)["apple_bundle_id"] = nil
			}))
			r := run(t, dir, "--release")
			if r.code == 0 {
				t.Fatal("a null identifier must fail --release")
			}
			if got, want := withPrefix(r.stderr, "null: "), []string{"identifiers.apple_bundle_id"}; !reflect.DeepEqual(got, want) {
				t.Errorf("null lines got %q, want %q", got, want)
			}
			if exists(snap) {
				t.Error("no snapshot may be written while an identifier is null")
			}
		})
	}
}

func TestF01_E1_Unpublished_ConflictingSnapshot_Ignored(t *testing.T) {
	conflicting := []byte(`{"apple_bundle_id":"invalid.example.other","url_scheme":"other"}`)
	cases := []struct {
		name      string
		doc       []byte
		wantExit0 bool
		wantNulls []string
	}{
		{"no nulls", fixture(t, "complete.json", nil), true, nil},
		{"with nulls", fixture(t, "with_nulls.json", nil), false, fixtureNulls},
	}
	for _, layout := range layouts {
		for _, c := range cases {
			t.Run(layout+"/"+c.name, func(t *testing.T) {
				dir, snap := setup(t, layout, c.doc)
				write(t, snap, conflicting)
				r := run(t, dir, "--release")
				if (r.code == 0) != c.wantExit0 {
					t.Fatalf("exit %d, want zero=%v; stderr:\n%s", r.code, c.wantExit0, r.stderr)
				}
				if ch := withPrefix(r.stderr, "changed: "); len(ch) != 0 {
					t.Errorf("published is false, the snapshot must be ignored; got %q", ch)
				}
				if got := withPrefix(r.stderr, "null: "); !reflect.DeepEqual(got, c.wantNulls) {
					t.Errorf("null lines got %q, want %q", got, c.wantNulls)
				}
				if got, _ := os.ReadFile(snap); !bytes.Equal(got, conflicting) {
					t.Error("the snapshot must not be modified when published is false")
				}
			})
		}
	}
}

func TestF01_E1_Published_WithoutRelease_NeverTouchesSnapshot(t *testing.T) {
	for _, layout := range layouts {
		t.Run(layout+"/no snapshot", func(t *testing.T) {
			dir, snap := setup(t, layout, fixture(t, "complete.json", published))
			r := run(t, dir)
			if r.code != 0 {
				t.Fatalf("exit %d; stderr:\n%s", r.code, r.stderr)
			}
			if exists(snap) {
				t.Error("a run without --release must not write the snapshot")
			}
		})
		t.Run(layout+"/conflicting snapshot", func(t *testing.T) {
			dir, snap := setup(t, layout, fixture(t, "complete.json", published))
			conflicting := []byte(`{"apple_bundle_id":"invalid.example.other"}`)
			write(t, snap, conflicting)
			r := run(t, dir)
			if r.code != 0 {
				t.Fatalf("the published check is --release only, exit %d; stderr:\n%s", r.code, r.stderr)
			}
			if ch := withPrefix(r.stderr, "changed: "); len(ch) != 0 {
				t.Errorf("unexpected changed lines %q", ch)
			}
			if got, _ := os.ReadFile(snap); !bytes.Equal(got, conflicting) {
				t.Error("a run without --release must not modify the snapshot")
			}
		})
	}
}
