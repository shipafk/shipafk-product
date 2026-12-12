package main_test

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// F-01 AC4 and its edge cases as reworded by D-45 (slice R01). Before a line is scanned, the brand-literal
// check removes the exact identifiers.go_module and the four URLs github.com/<github_org>/<slug>, /<slug>-apps,
// /<slug>-cloud and /<slug>-product (each optionally followed by .git), matched with exact case and boundaries.
// A null or unusable value masks nothing and no file is exempt.
//
// Boundary rule the tests pin (PLAN R01 notes): the left side holds at the start of the line or after a byte
// outside [A-Za-z0-9_.-]; the right side holds at the end of the line, before a byte outside [A-Za-z0-9_.-], or
// before a "." or ".git" that is itself followed by the end of the line or a byte outside [A-Za-z0-9_-].
// Usable go_module: printable ASCII, no space, contains "/", no empty element, first element holds a ".".
// Usable github_org: ^[A-Za-z0-9]([A-Za-z0-9-]{0,37}[A-Za-z0-9])?$.
//
// Every test builds its repo from a product.json written at run time. The identities below are neutral
// placeholders, not the product's own, so no brand literal sits in this file.

// mkIdent is a product identity for a test repo. org and mod are strings, or nil for JSON null.
type mkIdent struct {
	label      string
	name, slug string
	org, mod   any
}

func (i mkIdent) orgS() string { s, _ := i.org.(string); return s }
func (i mkIdent) modS() string { s, _ := i.mod.(string); return s }

// url is github.com/<org>/<slug><repo>; the org holds the slug in every identity below, so the org page and
// the bare <org>/<slug> are brand hits on their own.
func (i mkIdent) url(repo string) string { return "github.com/" + i.orgS() + "/" + i.slug + repo }

var (
	mkSame  = mkIdent{"org equals slug", "Acme Cloud", "zephyr", "zephyr", "github.com/zephyr/zephyr"}
	mkLabs  = mkIdent{"org holds slug", "Acme Cloud", "zephyr", "zephyr-labs", "github.com/zephyr-labs/zephyr"}
	mkOther = mkIdent{"module is no repo URL", "Acme Cloud", "zephyr", "zephyr", "example.invalid/zephyr-core"}
	// mkNullMod has no go_module: the four URL masks do not depend on it.
	mkNullMod = mkIdent{"null go_module", "Acme Cloud", "zephyr", "zephyr", nil}

	mkIdents = []mkIdent{mkSame, mkLabs, mkOther}
)

// mkRepoDoc is a git work tree holding doc as product/product.json and files, all staged.
func mkRepoDoc(t *testing.T, doc []byte, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	write(t, filepath.Join(dir, "product", "product.json"), doc)
	for p, c := range files {
		write(t, filepath.Join(dir, filepath.FromSlash(p)), []byte(c))
	}
	git(t, dir, "init", "-q")
	git(t, dir, "add", "-A")
	return dir
}

func mkDoc(t *testing.T, id mkIdent) []byte {
	t.Helper()
	return fixture(t, "complete.json", func(m map[string]any) {
		m["name"], m["slug"] = id.name, id.slug
		ids(m)["github_org"], ids(m)["go_module"] = id.org, id.mod
	})
}

func mkRepo(t *testing.T, id mkIdent, files map[string]string) string {
	t.Helper()
	return mkRepoDoc(t, mkDoc(t, id), files)
}

// mkLine is one line of a test file. lit is the literal the report must name for it, empty when the line must
// pass.
type mkLine struct{ s, lit string }

func okL(s string) mkLine              { return mkLine{s: s} }
func badL(id mkIdent, s string) mkLine { return mkLine{s, id.slug} }

// mkOnlyHits requires that stderr holds nothing but hit lines and the one summary line: a mask that cannot be
// used is ignored without a message.
func mkOnlyHits(t *testing.T, r result) {
	t.Helper()
	for _, l := range strings.Split(r.stderr, "\n") {
		l = strings.TrimRight(l, "\r")
		if l == "" || strings.Contains(l, `: contains "`) || strings.Contains(l, "brand-literal check failed") {
			continue
		}
		t.Errorf("unexpected stderr line %q", l)
	}
	if r.stdout != "" {
		t.Errorf("unexpected stdout %q", r.stdout)
	}
}

// mkWantLines writes the same lines to every path of a fresh repo of identity id and requires exactly the
// lines that carry a lit to be reported, as file:line, in each file.
func mkWantLines(t *testing.T, id mkIdent, paths []string, lines []mkLine) {
	t.Helper()
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l.s + "\n")
	}
	files := map[string]string{}
	var want []string
	for _, p := range paths {
		files[p] = b.String()
		for i, l := range lines {
			if l.lit != "" {
				want = append(want, hit(p, i+1, l.lit))
			}
		}
	}
	r := scan(t, mkRepo(t, id, files))
	wantHits(t, r, want...)
	mkOnlyHits(t, r)
}

// mix alternates the case of s, starting upper: "zephyr" becomes "ZePhYr".
func mix(s string) string {
	b := []byte(s)
	for i, c := range b {
		if i%2 == 0 && c >= 'a' && c <= 'z' {
			b[i] = c - 'a' + 'A'
		}
	}
	return string(b)
}

var mkRepos = []string{"", "-apps", "-cloud", "-product"}

// mkURLForms are the four repo URLs, with and without .git, in the shapes they take in real files.
func mkURLForms(id mkIdent) []string {
	var out []string
	for _, repo := range mkRepos {
		out = append(out, "https://"+id.url(repo), "https://"+id.url(repo)+".git")
	}
	return out
}

// mkModForms are the go_module in the three shapes core's files hold it.
func mkModForms(id mkIdent) []string {
	m := id.modS()
	return []string{"module " + m, m, `import "` + m + `/internal/brand"`}
}

// ---- tests ----

func TestF01_A4_Mask_GoModuleLineAndImportsPass(t *testing.T) {
	for _, id := range mkIdents {
		t.Run(id.label, func(t *testing.T) {
			m := id.modS()
			dir := mkRepo(t, id, map[string]string{
				"go.mod":       "module " + m + "\n\ngo 1.27.4\n",
				"tools/go.mod": "module " + m + "/tools\n\nrequire " + m + " v0.0.0\n\nreplace " + m + " => ../\n",
				"crlf/go.mod":  "module " + m + "\r\n\r\ngo 1.27.4\r\n",
				"cmd/x/main.go": "package main\n\nimport (\n\t\"fmt\"\n\n\t\"" + m + "/internal/brand\"\n\tcore \"" + m +
					"\"\n\t_ \"" + m + "/internal/x\"\n)\n\nfunc main() { fmt.Println(brand.Name, core.V) }\n",
				"single.go": "package x\n\nimport `" + m + "/internal/brand`\nimport \"" + m + "/v2/pkg\"\n",
			})
			wantHits(t, scan(t, dir))
			wantHits(t, run(t, dir)) // bare check, run inside the work tree
		})
	}
}

func TestF01_A4_Mask_BareSlugNextToMaskedStringStillFails(t *testing.T) {
	for _, id := range mkIdents {
		t.Run(id.label, func(t *testing.T) {
			m, s, n := id.modS(), id.slug, id.name
			mkWantLines(t, id, []string{"go.mod", "sub/go.mod", "main.go", "README.md", ".github/workflows/ci.yml"}, []mkLine{
				okL("module " + m),                     // 1
				okL(""),                                // 2
				badL(id, "// "+s),                      // 3: on its own line
				badL(id, s),                            // 4
				badL(id, strings.ToUpper(s)),           // 5
				badL(id, "require "+m+" v0.0.0 // "+s), // 6: after a masked string, same line
				badL(id, s+" "+m),                      // 7: before it
				badL(id, m+" "+s+" "+m),                // 8: between two
				badL(id, `import "`+m+`/internal/brand" // `+s), // 9
				badL(id, `x := "`+m+`"; y := "`+s+`"`),          // 10
				badL(id, m+"/"+s),                               // 11: the boundary after the module is fine, the rest is not
				badL(id, "https://"+id.url("")+":"+s),           // 12: after a masked URL
				badL(id, "https://"+id.url("-apps")+" "+mix(s)), // 13
				{s: n + " " + m, lit: n},                        // 14: the name next to a masked string
				{s: strings.ToUpper(n) + " " + m, lit: n},       // 15
				okL(`import "` + m + `/internal/brand"`),        // 16
				okL("https://" + id.url("-cloud") + ".git"),     // 17
			})
		})
	}
}

func TestF01_A4_Mask_FourRepoURLsPass(t *testing.T) {
	for _, id := range append(append([]mkIdent(nil), mkIdents...), mkNullMod) {
		t.Run(id.label, func(t *testing.T) {
			var lines []mkLine
			shapes := []string{"%s", "https://%s", "[link](https://%s)", "clone https://%s, then build", "\thttps://%s\t",
				`"https://%s"`, "<https://%s>", "see https://%s.", "url = https://%s?tab=readme", "https://%s#readme"}
			for _, repo := range mkRepos {
				for _, ext := range []string{"", ".git"} {
					for _, f := range shapes {
						lines = append(lines, okL(fmt.Sprintf(f, id.url(repo)+ext)))
					}
				}
				lines = append(lines, okL("https://"+id.url(repo)+"/releases/latest"), okL("uses: "+id.url(repo)+"@v1"))
			}
			// Several masked strings on one line are all masked, whatever order they come in.
			lines = append(lines, okL(strings.Join(mkURLForms(id), " ")), okL(strings.Join(mkURLForms(id), ", ")+" "+id.modS()+" "+id.modS()))
			u, s := id.url(""), id.slug
			for _, bad := range []string{
				u + "-docs", u + "x", u + ".io", u + "/" + s, u + "-apps/" + s, u + "-cloud/" + s,
				u + "-app", u + "-apps2", u + "-apps-x", u + "-clouds", u + "-products", u + "-product.git2",
				u + ".gitx", u + ".gitignore", u + ".git-x", u + "_x", u + "2",
			} {
				lines = append(lines, badL(id, "https://"+bad))
			}
			mkWantLines(t, id, []string{"README.md", ".github/workflows/release.yml"}, lines)
		})
	}
}

func TestF01_A4_Mask_ExactCaseAndBoundaries(t *testing.T) {
	for _, id := range mkIdents {
		t.Run(id.label, func(t *testing.T) {
			m, o, s := id.modS(), id.orgS(), id.slug
			u := id.url("")
			if !strings.Contains(strings.ToLower(o), s) {
				t.Fatal("test identity: the org must hold the slug")
			}
			lines := []mkLine{
				okL("https://" + u), // controls: these are masked, so the lines below are not failing for another reason
				okL(m),
				okL("https://" + id.url("-apps") + ".git"),
				okL(`import "` + m + `/v2/internal/brand"`),
			}
			var bad []string
			// exact case: org, repo, host, module
			bad = append(bad,
				"https://github.com/"+mix(o)+"/"+s, "https://github.com/"+o+"/"+mix(s), "https://github.com/"+o+"/"+strings.ToUpper(s),
				"https://GitHub.com/"+o+"/"+s, "https://GITHUB.COM/"+o+"/"+s, "https://github.COM/"+o+"/"+s,
				"https://"+strings.ToUpper(u), "https://"+mix(u), "https://"+mix(id.url("-apps")), mix(m), strings.ToUpper(m),
			)
			// left boundary: another host, or a byte of [A-Za-z0-9_.-] before the match
			for _, pre := range []string{"x.", "evil", "-", "_", "0", ".", "www."} {
				bad = append(bad, "https://"+pre+u, pre+m)
			}
			// right boundary on the URL and on the module
			for _, suf := range []string{"x", "-docs", ".io", "_x", "2", ".x", ".gitx", ".gitignore", ".git-x", ".git2", "-app", "-apps2", "-apps-x", "-v2"} {
				bad = append(bad, "https://"+u+suf)
			}
			for _, suf := range []string{"x", "_x", "2", ".io", ".x", ".gitx", "-v2"} {
				bad = append(bad, m+suf)
			}
			// forms that are not masked at all: org page, no host, SSH, raw, registry, API
			bad = append(bad,
				"https://github.com/"+o, "https://github.com/"+o+"/", "github.com/"+o+"?tab=repositories", "see github.com/"+o+" for more",
				o+"/"+s, "\""+o+"/"+s+"\"", o+"/"+s+".git", "go install "+o+"/"+s+"/cmd/x@latest",
				"git@github.com:"+o+"/"+s+".git", "git@github.com:"+o+"/"+s, "remote = git@github.com:"+o+"/"+s+"-apps.git",
				"https://raw.githubusercontent.com/"+o+"/"+s+"/main/README.md", "raw.githubusercontent.com/"+o+"/"+s,
				"ghcr.io/"+o+"/"+s, "docker pull ghcr.io/"+o+"/"+s+":latest", "ghcr.io/"+o+"/"+s+"-apps",
				"https://api.github.com/repos/"+o+"/"+s+"/releases/latest", "api.github.com/repos/"+o+"/"+s,
			)
			for _, b := range bad {
				lines = append(lines, badL(id, b))
			}
			lines = append(lines, okL("https://"+u+".git")) // still masked after all that
			mkWantLines(t, id, []string{"notes.md"}, lines)
		})
	}
}

// Nothing unusable ever masks: not the go_module, not the URLs. Each case has a control that must pass (a
// usable value still masks beside the unusable one) and a bare slug that must fail.
func TestF01_A4_Mask_UnusableValuesNeverMask(t *testing.T) {
	const s = "zephyr"
	t.Run("go_module", func(t *testing.T) {
		cases := []struct {
			name string
			v    any
		}{
			{"null", nil},
			{"empty", ""},
			{"equals the slug", s},
			{"no dot in the first element", "example/" + s},
			{"slug only element", s + "/" + s},
			{"no slash", s + ".example.invalid"},
			{"space", "example.invalid/" + s + " core"},
			{"tab", "example.invalid/" + s + "\tcore"},
			{"empty element", "example.invalid//" + s},
			{"trailing slash", "example.invalid/" + s + "/"},
			{"leading slash", "/example.invalid/" + s},
			{"non-ASCII", "example.invalid/" + s + "é"},
		}
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				id := mkIdent{"", "Acme Cloud", s, s, c.v}
				lines := []mkLine{
					okL("https://" + id.url("")), // the URL masks stay in force beside an unusable go_module
					okL("https://" + id.url("-product") + ".git"),
					badL(id, s),
				}
				if v, _ := c.v.(string); v != "" {
					lines = append(lines, badL(id, "module "+v), badL(id, v), badL(id, `import "`+v+`/internal/brand"`))
				}
				mkWantLines(t, id, []string{"go.mod", "x.go"}, lines)
			})
		}
	})

	t.Run("github_org", func(t *testing.T) {
		const mod = "example.invalid/" + s + "-core" // usable, and no repo URL: it must keep masking on its own
		cases := []struct {
			name string
			org  any
			in   string // what the lines write between github.com/ and the slug
		}{
			{"null", nil, s},
			{"empty", "", ""},
			{"leading hyphen", "-" + s, "-" + s},
			{"trailing hyphen", s + "-", s + "-"},
			{"space", s + " labs", s + " labs"},
			{"slash", s + "/labs", s + "/labs"},
			{"dot", s + ".labs", s + ".labs"},
			{"underscore", s + "_labs", s + "_labs"},
			{"non-ASCII", s + "é", s + "é"},
			{"40 characters", strings.Repeat("a", 40), strings.Repeat("a", 40)},
		}
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				id := mkIdent{"", "Acme Cloud", s, c.org, mod}
				lines := []mkLine{okL("module " + mod), okL(`import "` + mod + `/internal/brand"`)}
				for _, repo := range mkRepos {
					lines = append(lines, badL(id, "https://github.com/"+c.in+"/"+s+repo), badL(id, "https://github.com/"+c.in+"/"+s+repo+".git"))
				}
				// A development value substituted for the null (Dev) would mask this one.
				lines = append(lines, badL(id, "https://github.com/example-invalid/"+s), badL(id, s))
				mkWantLines(t, id, []string{"README.md", ".github/workflows/ci.yml"}, lines)
			})
		}
	})

	// go_module "set" and github_org "set" are what core's own F-01 test writes over every null of a clean copy.
	t.Run("value written by core's fill", func(t *testing.T) {
		id := mkIdent{"", "Acme Cloud", s, "set", "set"}
		clean := mkRepo(t, id, map[string]string{"main.go": "package main\n", "README.md": "nothing to see\n"})
		r := scan(t, clean)
		wantHits(t, r)
		mkWantLines(t, id, []string{"a.txt"}, []mkLine{okL("https://" + id.url("")), badL(id, "set/"+s+" "+s), badL(id, s)})
	})
}

// Values at the edge of what is usable do mask, with exact case.
func TestF01_A4_Mask_UsableValueEdges(t *testing.T) {
	const s = "zephyr"
	for _, org := range []string{"a", "A9", "a-b-c", "Ab-Cd", strings.Repeat("a", 39)} {
		t.Run("org "+org, func(t *testing.T) {
			id := mkIdent{"", "Acme Cloud", s, org, "example.invalid/" + s + "-core"}
			lines := []mkLine{okL("module " + id.modS())}
			for _, repo := range mkRepos {
				lines = append(lines, okL("https://"+id.url(repo)), okL("https://"+id.url(repo)+".git"))
			}
			if other := strings.ToLower(org); other != org {
				lines = append(lines, badL(id, "https://github.com/"+other+"/"+s))
			}
			lines = append(lines, badL(id, "https://github.com/"+org+"x/"+s), badL(id, "https://github.com/"+org+"/"+s+"x"))
			mkWantLines(t, id, []string{"README.md"}, lines)
		})
	}
	for _, mod := range []string{"example.com/" + s, "a.b/" + s + "/v2", "git.example.invalid/team/" + s + "-core", "example.invalid/" + s + "~1"} {
		t.Run("module "+mod, func(t *testing.T) {
			id := mkIdent{"", "Acme Cloud", s, "orgone", mod}
			mkWantLines(t, id, []string{"go.mod", "x.go"}, []mkLine{
				okL("module " + mod), okL(`import "` + mod + `/internal/brand"`),
				badL(id, "module "+mod+"x"), badL(id, "x"+mod), badL(id, mix(mod)),
			})
		})
	}
}

// The strings come from product.json at run time: change slug, github_org or go_module and the old strings fail
// and the new ones pass. The copy of product.json with the new value is the only thing that differs.
func TestF01_A4_Mask_FollowsProductJSON(t *testing.T) {
	mk := func(slug, org, mod string) mkIdent { return mkIdent{"", "Acme Cloud", slug, org, mod} }
	all := func(id mkIdent) []string { return append(mkModForms(id), mkURLForms(id)...) }
	cases := []struct {
		name     string
		old, new mkIdent
	}{
		{"slug", mk("zephyr", "orgone", "github.com/orgone/zephyr"), mk("zeph", "orgone", "github.com/orgone/zeph")},
		{"github_org", mk("zephyr", "orgone", "github.com/orgone/zephyr"), mk("zephyr", "orgtwo-labs", "github.com/orgtwo-labs/zephyr")},
		{"go_module", mk("zephyr", "orgone", "example.invalid/zephyr-core"), mk("zephyr", "orgone", "example.invalid/zephyr-core2")},
		{"case of github_org", mk("zephyr", "orgone-labs", "github.com/orgone-labs/zephyr"), mk("zephyr", "Orgone-Labs", "github.com/Orgone-Labs/zephyr")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			oldLines, newLines := all(c.old), all(c.new)
			// Control: under its own product.json each set passes in full.
			wantHits(t, scan(t, mkRepo(t, c.old, map[string]string{"a.txt": strings.Join(oldLines, "\n") + "\n"})))
			wantHits(t, scan(t, mkRepo(t, c.new, map[string]string{"a.txt": strings.Join(newLines, "\n") + "\n"})))

			// Under the new product.json the new set passes and the old set fails, except the lines the new
			// document masks as well (a go_module change leaves the four URLs as they were).
			var lines []mkLine
			inNew := map[string]bool{}
			for _, l := range newLines {
				inNew[l] = true
				lines = append(lines, okL(l))
			}
			for _, l := range oldLines {
				if !inNew[l] {
					lines = append(lines, badL(c.new, l))
				}
			}
			if len(lines) == len(newLines) {
				t.Fatal("test data: no old line is left to fail")
			}
			mkWantLines(t, c.new, []string{"a.txt"}, lines)
		})
	}
}
