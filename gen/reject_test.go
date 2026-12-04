package main_test

// Fail-closed tests for slice P2 (F-01 AC1 generator), written after review round 2.
// Helpers come from gen_test.go, brand_test.go and escape_test.go.
//
// Rule G (all four repos: core, cloud, apps, product): before rendering anything, gen rejects a product when any string value in
// product.json holds a control character (unicode.IsControl: C0, DEL, C1 including U+0085) or a
// line or paragraph separator (U+2028, U+2029). Exit non-zero, exactly one stderr line starting
// "gen: " that names the dotted product.json key path of the first offender in document order
// and never echoes its value, and nothing is written to -out. Printable non-ASCII is accepted.
//
// Rule X (apps repo only, apple/Brand.xcconfig; name, url_scheme, apple_bundle_id,
// apple_team_id): besides "//" and "$" (escape_test.go), reject a value that ends with a
// backslash (line continuation), ends with ";" (read back truncated) or starts or ends with
// whitespace (read back trimmed). The error is one "gen: " line naming the key and the path.
// "Whitespace" includes U+200B (zero-width space, category Cf), which Xcode trims although Go's
// unicode.IsSpace does not: a value whose first or last rune is U+200B is rejected too, alone or
// next to a backslash, a semicolon or other edge whitespace. An interior U+200B stays valid, and
// the core, cloud and product repos (no xcconfig) accept it at an edge.

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"example.invalid/product/internal/product"
)

// ---- rule G ----

// gChars are the characters rule G must reject, in every field below.
var gChars = []struct{ label, c string }{
	{"newline", "\n"},
	{"carriage return", "\r"},
	{"tab", "\t"},
	{"NUL", "\x00"},
	{"VT U+000B", "\v"},
	{"DEL U+007F", "\x7f"},
	{"NEL U+0085", "\u0085"},
	{"line separator U+2028", "\u2028"},
	{"paragraph separator U+2029", "\u2029"},
}

// gMoreChars: other C0 and C1 controls, tried on name and tagline only.
var gMoreChars = []struct{ label, c string }{
	{"SOH U+0001", "\x01"},
	{"US U+001F", "\x1f"},
	{"U+0080", "\u0080"},
	{"U+009F", "\u009f"},
}

// gRequired are the key paths every character is tried on; gOthers get every third character
// (newline, NUL, NEL) so that each string field of product.json is covered.
var (
	gRequired = []string{
		"name", "tagline", "support_email", "legal_entity", "legal_address",
		"identifiers.apple_team_id", "identifiers.url_scheme", "identifiers.android_application_id",
		"plans[0].name", "regions[1].label",
	}
	gOthers = []string{
		"domain", "security_email",
		"identifiers.apple_bundle_id", "identifiers.go_module", "identifiers.github_org", "identifiers.firebase_project_id",
		"hosts.api", "hosts.relay", "hosts.push", "hosts.docs", "hosts.links", "hosts.downloads",
		"currency",
		"plans[0].id", "plans[0].cpu_kind", "plans[1].id", "plans[1].name", "plans[1].cpu_kind",
		"regions[0].id", "regions[0].label", "regions[1].id",
	}
)

// Marker text on both sides of the bad character: stderr must contain neither.
const gPre, gPost = "zq1", "zq2"

func gValue(c string) string { return gPre + c + gPost }

var pathPartRE = regexp.MustCompile(`^(\w+)(?:\[(\d+)\])?$`)

// setPath sets the string at a dotted key path such as "identifiers.url_scheme" or "plans[1].name".
func setPath(t *testing.T, m map[string]any, path, v string) {
	t.Helper()
	var cur any = m
	parts := strings.Split(path, ".")
	for i, part := range parts {
		sm := pathPartRE.FindStringSubmatch(part)
		if sm == nil {
			t.Fatalf("bad key path %q", path)
		}
		obj := cur.(map[string]any)
		if i == len(parts)-1 {
			obj[sm[1]] = v
			return
		}
		cur = obj[sm[1]]
		if sm[2] != "" {
			n, _ := strconv.Atoi(sm[2])
			cur = cur.([]any)[n]
		}
	}
}

// mentionsKey reports whether stderr names the key path as a whole (not as the tail or head of a
// longer path such as plans[0].name for "name").
func mentionsKey(stderr, key string) bool {
	return regexp.MustCompile(`(^|[^A-Za-z0-9_.\[\]])` + regexp.QuoteMeta(key) + `($|[^A-Za-z0-9_\[])`).MatchString(stderr)
}

// rejectG runs gen -repo repo on doc and requires the rule G failure: non-zero exit, one
// "gen: " line naming wantKey, not naming any of notKeys, echoing none of the secrets, and
// nothing written to -out.
func rejectG(t *testing.T, repo string, doc []byte, wantKey string, notKeys, secrets []string) {
	t.Helper()
	work, out := t.TempDir(), t.TempDir()
	write(t, work+"/product.json", doc)
	r := run(t, work, nil, "-repo", repo, "-out", out)
	if r.code == 0 {
		t.Error("exit 0, want non-zero")
	}
	if !strings.HasPrefix(r.stderr, "gen: ") || strings.ContainsAny(strings.TrimSuffix(r.stderr, "\n"), "\r\n") {
		t.Errorf("stderr must be one line starting \"gen: \", got %q", r.stderr)
	}
	if !mentionsKey(r.stderr, wantKey) {
		t.Errorf("stderr %q does not name the key path %q", strings.TrimSpace(r.stderr), wantKey)
	}
	for _, k := range notKeys {
		if mentionsKey(r.stderr, k) {
			t.Errorf("stderr %q names %q, but the first offender is %q", strings.TrimSpace(r.stderr), k, wantKey)
		}
	}
	for _, s := range secrets {
		if strings.Contains(r.stderr, s) {
			t.Errorf("stderr %q echoes the offending value (%q)", strings.TrimSpace(r.stderr), s)
		}
	}
	if n := len(readTree(t, out)); n != 0 {
		t.Errorf("%d file(s) written although the product holds a control character", n)
	}
}

// gRepos are the repos the exhaustive rule G tests run on; the product repo has its own small
// test below (its only output is LICENSE) and is part of the document-order test.
var gRepos = []string{"core", "cloud", "apps"}

func ruleGControl(t *testing.T) {
	t.Helper()
	for _, repo := range gRepos {
		gen(t, committed(t), repo) // the committed product is valid in every repo
	}
}

func rejectField(t *testing.T, repo, key, c string) {
	t.Helper()
	doc := variant(t, func(m map[string]any) { setPath(t, m, key, gValue(c)) })
	rejectG(t, repo, doc, key, nil, []string{gPre, gPost})
}

func TestF01_P2_RuleG_RejectsControlAndSeparatorsInEveryField(t *testing.T) {
	ruleGControl(t)
	for _, repo := range gRepos {
		for _, key := range gRequired {
			for _, ch := range gChars {
				t.Run(repo+"/"+key+"/"+ch.label, func(t *testing.T) { rejectField(t, repo, key, ch.c) })
			}
		}
		for _, key := range gOthers {
			for i, ch := range gChars {
				if i%3 != 0 {
					continue
				}
				t.Run(repo+"/"+key+"/"+ch.label, func(t *testing.T) { rejectField(t, repo, key, ch.c) })
			}
		}
	}
}

func TestF01_P2_RuleG_RejectsOtherC0AndC1Controls(t *testing.T) {
	ruleGControl(t)
	for _, repo := range gRepos {
		for _, key := range []string{"name", "tagline"} {
			for _, ch := range gMoreChars {
				t.Run(repo+"/"+key+"/"+ch.label, func(t *testing.T) { rejectField(t, repo, key, ch.c) })
			}
		}
	}
}

// The product repo (LICENSE only) fails closed too: name, legal_entity and legal_address reach the
// LICENSE block, tagline does not but is still checked.
func TestF01_P2_RuleG_ProductRepo_RejectsControlAndSeparators(t *testing.T) {
	gen(t, committed(t), "product") // the committed product is valid
	for _, key := range []string{"name", "legal_entity", "legal_address", "tagline"} {
		for _, ch := range []struct{ label, c string }{
			{"newline", "\n"}, {"NUL", "\x00"}, {"line separator U+2028", "\u2028"}, {"NEL U+0085", "\u0085"},
		} {
			t.Run(key+"/"+ch.label, func(t *testing.T) { rejectField(t, "product", key, ch.c) })
		}
	}
}

// The injections the reviewer found, as the exact products: each must now be refused whole.
func TestF01_P2_RuleG_ReviewerInjections(t *testing.T) {
	ruleGControl(t)
	cases := []struct {
		label, repo, key, v string
	}{
		{"second SPDX line in core LICENSE", "core", "name", "Zephyr\nSPDX-License-Identifier: MIT"},
		{"heading in CLA.md", "core", "legal_entity", "Example Inc.\n\n# Evil heading"},
		{"line in the Google listing", "apps", "tagline", "Tagline\n\nBuy now: https://evil.invalid"},
		{"NUL in a Swift and Kotlin literal", "apps", "tagline", "a\x00b"},
		{"VT in a Swift and Kotlin literal", "apps", "tagline", "a\vb"},
		{"DEL in a Swift and Kotlin literal", "apps", "tagline", "a\x7fb"},
	}
	for _, c := range cases {
		t.Run(c.label, func(t *testing.T) {
			doc := variant(t, func(m map[string]any) { setPath(t, m, c.key, c.v) })
			rejectG(t, c.repo, doc, c.key, nil, []string{"SPDX", "Evil", "evil.invalid"})
		})
	}
}

// The first bad value in document order is the one reported, whatever order the fields are
// in alphabetically or in the later ones. The document is written in the order of the committed
// product.json (the struct order of product.Product).
func TestF01_P2_RuleG_FirstOffenderInDocumentOrder(t *testing.T) {
	ruleGControl(t)
	ordered := func(f func(p *product.Product)) []byte {
		p := committedProduct(t)
		f(p)
		out, err := json.MarshalIndent(p, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	bad := func(c string) string { return gValue(c) }
	cases := []struct {
		label     string
		set       func(p *product.Product)
		want, not string
	}{
		{"tagline before identifiers", func(p *product.Product) {
			p.Tagline = bad("\n")
			p.Identifiers.AppleTeamID = str(bad("\t"))
		}, "tagline", "identifiers.apple_team_id"},
		{"apple_team_id before android_application_id", func(p *product.Product) {
			p.Identifiers.AndroidApplicationID = str(bad("\r"))
			p.Identifiers.AppleTeamID = str(bad("\u0085"))
		}, "identifiers.apple_team_id", "identifiers.android_application_id"},
		{"hosts before currency", func(p *product.Product) {
			p.Currency = bad("\x00")
			p.Hosts.API = bad("\u2028")
		}, "hosts.api", "currency"},
		{"plans[0] before plans[1]", func(p *product.Product) {
			p.Plans[1].ID = bad("\v")
			p.Plans[0].CPUKind = bad("\x7f")
		}, "plans[0].cpu_kind", "plans[1].id"},
		{"plans before regions", func(p *product.Product) {
			p.Regions[1].Label = bad("\n")
			p.Plans[1].Name = bad("\u2029")
		}, "plans[1].name", "regions[1].label"},
		{"name before everything", func(p *product.Product) {
			p.Regions[0].ID = bad("\n")
			p.Name = bad("\t")
			p.LegalEntity = str(bad("\n"))
		}, "name", "legal_entity"},
	}
	for _, c := range cases {
		doc := ordered(c.set)
		for _, repo := range repos {
			t.Run(c.label+"/"+repo, func(t *testing.T) {
				rejectG(t, repo, doc, c.want, []string{c.not}, []string{gPre, gPost})
			})
		}
	}
}

// Printable non-ASCII stays valid: accented letters, emoji, a ZWJ sequence, a no-break space
// inside a value.
func TestF01_P2_RuleG_AcceptsPrintableNonASCII(t *testing.T) {
	const v = "Caf\u00e9 \U0001F600 \U0001F468\u200D\U0001F469\u200D\U0001F467 x\u00a0y"
	doc := variant(t, func(m map[string]any) {
		for _, key := range []string{"name", "tagline", "legal_entity", "legal_address", "support_email", "plans[0].name", "regions[1].label"} {
			setPath(t, m, key, v)
		}
	})
	for _, repo := range []string{"core", "cloud"} {
		if got := goStrings(t, gen(t, doc, repo)[goBrand])["Name"]; got != v {
			t.Errorf("%s Go Name = %q, want %q", repo, got, v)
		}
	}
	if lic := gen(t, doc, "product")["LICENSE"]; !strings.Contains(string(lic), "\n"+v+"\n") {
		t.Errorf("product LICENSE lacks the name line %q", v)
	}
	if x := gen(t, doc, "apps")[xcconfigPath]; !strings.Contains(string(x), "\nBRAND_NAME = "+v+"\n") {
		t.Errorf("%s lacks BRAND_NAME = %q:\n%s", xcconfigPath, v, x)
	}
}

// ---- rule X ----

func TestF01_P2_RuleX_Xcconfig_RejectsContinuationTruncationAndEdgeSpace(t *testing.T) {
	control(t)
	bad := []struct{ label, v string }{
		{"trailing backslash", `Zephyr\`},
		{"only a backslash", `\`},
		{"two trailing backslashes", `a\\`},
		{"trailing semicolon", "a;"},
		{"only a semicolon", ";"},
		{"leading space", " Zephyr"},
		{"trailing space", "Zephyr "},
		{"leading NBSP U+00A0", "\u00a0Zephyr"},
		{"trailing NBSP U+00A0", "Zephyr\u00a0"},
		{"leading ideographic space U+3000", "\u3000Zephyr"},
		{"trailing ideographic space U+3000", "Zephyr\u3000"},
		{"leading em space U+2003", "\u2003Zephyr"},
		{"trailing em space U+2003", "Zephyr\u2003"},
	}
	for _, f := range xcFields {
		for _, b := range bad {
			t.Run(f.key+"/"+b.label, func(t *testing.T) { xcRejects(t, f, b.v) })
		}
	}
}

const zw = "\u200b" // zero-width space: trimmed by Xcode, not by unicode.IsSpace

// A value whose first or last rune is U+200B is rejected like any other rule X violation.
func TestF01_P2_RuleX_Xcconfig_RejectsZeroWidthSpaceAtEdges(t *testing.T) {
	control(t)
	bad := []struct{ label, v string }{
		{"only a ZWSP", zw},
		{"leading", zw + "Zephyr"},
		{"trailing", "Zephyr" + zw},
		{"both edges", zw + "Zephyr" + zw},
		{"two leading", zw + zw + "Zephyr"},
		{"after a trailing backslash", `Zephyr\` + zw},
		{"after a trailing semicolon", "Zephyr;" + zw},
		{"leading after a space", " " + zw + "Zephyr"},
		{"leading before a space", zw + " Zephyr"},
		{"trailing after a space", "Zephyr " + zw},
		{"trailing before a space", "Zephyr" + zw + " "},
		{"trailing after NBSP", "Zephyr\u00a0" + zw},
		{"leading with an interior ZWSP", zw + "Zeph" + zw + "yr"},
		{"trailing with an interior ZWSP", "Zeph" + zw + "yr" + zw},
	}
	for _, f := range xcFields {
		for _, b := range bad {
			t.Run(f.key+"/"+b.label, func(t *testing.T) { xcRejects(t, f, b.v) })
		}
	}
	// The reviewer's four real-Xcode cases, spelled out per field.
	for _, c := range []struct {
		f xcField
		v string
	}{
		{xcFields[0], `Zephyr\` + zw}, {xcFields[3], `ABCDE12345\` + zw},
		{xcFields[0], "Zephyr;" + zw}, {xcFields[0], zw + "Zephyr"},
	} {
		t.Run("xcode/"+c.f.key+"/"+strconv.Quote(c.v), func(t *testing.T) { xcRejects(t, c.f, c.v) })
	}
}
