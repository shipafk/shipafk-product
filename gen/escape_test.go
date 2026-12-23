package main_test

// Escaping tests for slice P2 (F-01 AC1 generator), written after review bugs A and B.
// Helpers come from gen_test.go and brand_test.go.
//
// Rules under test (chosen by the lead): where an output format has an escape the generator
// escapes, where it has none it fails closed.
//
//   - Rule G (reject_test.go): in every repo, a control character (unicode.IsControl) or a
//     line or paragraph separator (U+2028, U+2029) in any string of product.json is an error,
//     so none of them can reach a template. Everything below therefore uses only printable
//     hostile characters.
//   - android/brand.properties is a Java .properties file read as ISO-8859-1: pure ASCII,
//     \uXXXX (surrogate pairs for astral characters), backslash escapes for \ = : # ! and a
//     leading space, never a line continuation, never an extra line.
//   - apple/Brand.xcconfig has no escape. `gen -repo apps` exits non-zero and writes nothing
//     (one stderr line "gen: ...", naming the product.json field and the file) when a value
//     written to it holds "//" or "$" (here) or breaks rule X (reject_test.go): a trailing
//     backslash or semicolon, or whitespace at either edge.
//   - Kotlin literals write "$" as \$; Swift literals double every backslash.
//   - The footer adds a period after the legal entity and address only when one is missing.
//
// Reachability note: gen renders every output of a repo before writing any, so a value the
// xcconfig rejects cannot reach the other apps outputs. Name and url_scheme are written to the
// xcconfig, so the tests that need "$", "//", a trailing backslash or an edge space in a value
// use fields the xcconfig does not carry: android_application_id (properties), tagline
// (Kotlin, Swift, JS).

import (
	"html"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"unicode/utf16"
)

const (
	xcconfigPath = "apple/Brand.xcconfig"
	propsPath    = "android/brand.properties"
	ktPath       = "android/core/src/main/kotlin/core/Brand.generated.kt"
	swiftPath    = "apple/Core/Sources/Core/Brand.generated.swift"
	footerPath   = "web/partials/footer.gen.html"
)

// ---- a small .properties reader (Java Properties.load semantics, ISO-8859-1) ----

func propsUnescape(t *testing.T, s string) string {
	t.Helper()
	var u []uint16
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != '\\' {
			u = append(u, uint16(c)) // a byte is one ISO-8859-1 character
			continue
		}
		i++
		if i >= len(s) {
			t.Errorf("properties: dangling backslash in %q", s)
			break
		}
		switch s[i] {
		case 'u':
			if i+5 > len(s) {
				t.Errorf("properties: short \\u escape in %q", s)
				return ""
			}
			n, err := strconv.ParseUint(s[i+1:i+5], 16, 16)
			if err != nil {
				t.Errorf("properties: bad \\u escape in %q", s)
				return ""
			}
			u = append(u, uint16(n))
			i += 4
		case 't':
			u = append(u, '\t')
		case 'n':
			u = append(u, '\n')
		case 'r':
			u = append(u, '\r')
		case 'f':
			u = append(u, '\f')
		default:
			u = append(u, uint16(s[i]))
		}
	}
	return string(utf16.Decode(u))
}

// propsCheck asserts the file is pure ASCII with no continuation and no CR, and returns the
// decoded entries. The entries must be exactly the three brand keys, each once.
func propsCheck(t *testing.T, src []byte) map[string]string {
	t.Helper()
	if len(src) == 0 {
		t.Fatalf("%s not written", propsPath)
	}
	for i, b := range src {
		if b >= 0x80 {
			t.Errorf("%s: non-ASCII byte 0x%02x at offset %d (Gradle reads ISO-8859-1; use \\uXXXX)", propsPath, b, i)
			break
		}
	}
	if strings.Contains(string(src), "\r") {
		t.Errorf("%s contains a raw carriage return", propsPath)
	}
	got := map[string]string{}
	for _, line := range strings.Split(string(src), "\n") {
		l := strings.TrimLeft(line, " \t\f")
		if l == "" || l[0] == '#' || l[0] == '!' {
			continue
		}
		if n := len(line) - len(strings.TrimRight(line, `\`)); n%2 == 1 {
			t.Errorf("%s: line %q ends in a continuation backslash", propsPath, line)
			continue
		}
		i := 0
		for i < len(l) && !strings.ContainsRune("=: \t\f", rune(l[i])) {
			if l[i] == '\\' {
				i++
			}
			i++
		}
		if i > len(l) {
			i = len(l)
		}
		rest := strings.TrimLeft(l[i:], " \t\f")
		if rest != "" && (rest[0] == '=' || rest[0] == ':') {
			rest = strings.TrimLeft(rest[1:], " \t\f")
		}
		key := propsUnescape(t, l[:i])
		if _, dup := got[key]; dup {
			t.Errorf("%s: key %q appears twice", propsPath, key)
		}
		got[key] = propsUnescape(t, rest)
	}
	var have []string
	for k := range got {
		have = append(have, k)
	}
	sort.Strings(have)
	if strings.Join(have, ",") != "brand.applicationId,brand.name,brand.urlScheme" {
		t.Errorf("%s: entries are %v, want exactly brand.applicationId, brand.name, brand.urlScheme", propsPath, have)
	}
	return got
}

func propsRoundTrip(t *testing.T, name, appID, scheme string, slugAndNullAppID bool) {
	t.Helper()
	doc := variant(t, func(m map[string]any) {
		m["name"] = name
		ids(m)["url_scheme"] = scheme
		if slugAndNullAppID {
			m["slug"] = "my-app"
			ids(m)["android_application_id"] = nil
		} else {
			ids(m)["android_application_id"] = appID
		}
	})
	got := propsCheck(t, gen(t, doc, "apps")[propsPath])
	for k, want := range map[string]string{"brand.name": name, "brand.applicationId": appID, "brand.urlScheme": scheme} {
		if got[k] != want {
			t.Errorf("%s decodes to %q, want %q", k, got[k], want)
		}
	}
}

// ---- A.1 properties ----

// Names the xcconfig accepts but .properties must escape: a non-ASCII letter, an astral
// character, = : # !, interior backslashes, and a literal backslash-u sequence (which Java
// would decode if left raw). A trailing backslash and an edge space are covered through
// android_application_id below, because the xcconfig rejects them in a name.
func TestF01_P2_Escape_Properties_NameRoundTrip(t *testing.T) {
	names := []struct{ label, v string }{
		{"mixed specials", "Zephyr Caf\u00e9 \U0001F600 #x=y:z!\\ end"},
		{"leading separators", "=:Zephyr"},
		{"leading comment chars", "#!Zephyr"},
		{"quotes and backslash", `a\b "q" 'x'`},
		{"literal backslash-u and backslash-n", `xAy\nz`},
	}
	for _, c := range names {
		t.Run(c.label, func(t *testing.T) { propsRoundTrip(t, c.v, "com.example.app", "scheme", false) })
	}
}

// android_application_id is not written to the xcconfig, so it can carry "//", "$", a leading
// space and a trailing backslash, and must still produce exactly three entries. Newlines and
// the other control characters never get here (rule G, reject_test.go).
func TestF01_P2_Escape_Properties_ApplicationIdCannotInjectLines(t *testing.T) {
	cases := []struct{ label, v string }{
		{"comment marker and dollar", `app // $(HOME) tab\`},
		{"non-ASCII and astral", "\u00e9\U0001F600 #!=: x"},
		{"leading space", " com.x.app"},
		{"trailing backslash", `com.x.app\`},
		{"two trailing backslashes", `com.x.app\\`},
		{"only a backslash", `\`},
		{"leading space and trailing backslash", ` com.x.app\`},
		{"separators", "com=x:y#z!w"},
		{"leading comment or separator", "#com"},
		{"leading bang", "!com"},
		{"leading equals", "=com"},
		{"backslash-u sequence", `com.A.app`},
		{"fake second entry", `com.x.app OTHER = evil\`},
	}
	for _, c := range cases {
		t.Run(c.label, func(t *testing.T) { propsRoundTrip(t, "Zephyr", c.v, "scheme", false) })
	}
}

// url_scheme values the xcconfig accepts (no trailing backslash, no edge space).
func TestF01_P2_Escape_Properties_UrlSchemeRoundTrip(t *testing.T) {
	for _, v := range []string{"my\u00e9scheme", "a=b:c#d!e", `a\b`, "x y", "\U0001F600", "=lead", "#!x", `xAy`} {
		t.Run(strconv.Quote(v), func(t *testing.T) { propsRoundTrip(t, "Zephyr", "com.example.app", v, false) })
	}
}

// A hyphenated slug with a null android_application_id: the derived dev id (hyphen turned into
// an underscore, A-06) and the url scheme survive the round trip.
func TestF01_P2_Escape_Properties_HyphenatedSlugDerivedValues(t *testing.T) {
	propsRoundTrip(t, "My App", "invalid.example.my_app", "my-app", true)
	propsRoundTrip(t, "My App", "invalid.example.my_app", "my-app \u00e9=:#!\\ z", true)
}

// ---- A.2 xcconfig fails closed ----

type xcField struct {
	key, xc string // product.json field, xcconfig setting
	set     func(m map[string]any, v string)
}

var xcFields = []xcField{
	{"name", "BRAND_NAME", func(m map[string]any, v string) { m["name"] = v }},
	{"url_scheme", "BRAND_URL_SCHEME", func(m map[string]any, v string) { ids(m)["url_scheme"] = v }},
	{"apple_bundle_id", "BRAND_BUNDLE_ID", func(m map[string]any, v string) { ids(m)["apple_bundle_id"] = v }},
	{"apple_team_id", "BRAND_TEAM_ID", func(m map[string]any, v string) { ids(m)["apple_team_id"] = v }},
}

// xcRejects runs `gen -repo apps` with v in field f and requires one "gen: " line naming the
// field and the xcconfig path, a non-zero exit and nothing written.
func xcRejects(t *testing.T, f xcField, v string) {
	t.Helper()
	work, out := t.TempDir(), t.TempDir()
	write(t, work+"/product.json", variant(t, func(m map[string]any) { f.set(m, v) }))
	r := run(t, work, nil, "-repo", "apps", "-out", out)
	if r.code == 0 {
		t.Error("exit 0, want non-zero")
	}
	if !strings.HasPrefix(r.stderr, "gen: ") || strings.ContainsAny(strings.TrimSuffix(r.stderr, "\n"), "\r\n") {
		t.Errorf("stderr must be one line starting \"gen: \", got %q", r.stderr)
	}
	for _, want := range []string{f.key, xcconfigPath} {
		if !strings.Contains(r.stderr, want) {
			t.Errorf("stderr %q does not mention %q", strings.TrimSpace(r.stderr), want)
		}
	}
	if n := len(readTree(t, out)); n != 0 {
		t.Errorf("%d file(s) written although the xcconfig value is unusable", n)
	}
}

// "//" starts a comment and "$" expands. Control characters are rule G's (reject_test.go).
func TestF01_P2_Escape_Xcconfig_RejectsValuesItCannotEscape(t *testing.T) {
	control(t)
	bad := []struct{ label, v string }{
		{"comment marker", "a//b"},
		{"only a comment marker", "//"},
		{"dollar", "a$b"},
		{"variable expansion", "$(HOME)"},
		{"brace expansion", "${X}"},
		{"injection name", `Zephyr // Beta $(HOME) Caf` + "\u00e9 \U0001F600" + ` #x=y:z!\ OTHER = evil`},
	}
	for _, f := range xcFields {
		for _, b := range bad {
			t.Run(f.key+"/"+b.label, func(t *testing.T) { xcRejects(t, f, b.v) })
		}
	}
}

// Values the xcconfig can hold verbatim, including an interior backslash or semicolon (only a
// trailing one is rejected, see rule X in reject_test.go).
func TestF01_P2_Escape_Xcconfig_AcceptsPlainValuesVerbatim(t *testing.T) {
	for _, f := range xcFields {
		for _, v := range []string{"Caf\u00e9", "Caf\u00e9 \U0001F600", "#", "=", `"`, "'", `a\b`, `a\b;c`, "a;b", "a b", "a\u00a0b", "a/b", "/", "Zeph\u200byr", "a\u200b b"} {
			t.Run(f.key+"/"+strconv.Quote(v), func(t *testing.T) {
				files := gen(t, variant(t, func(m map[string]any) { f.set(m, v) }), "apps")
				if want := "\n" + f.xc + " = " + v + "\n"; !strings.Contains(string(files[xcconfigPath]), want) {
					t.Errorf("%s lacks the line %q:\n%s", xcconfigPath, strings.TrimSpace(want), files[xcconfigPath])
				}
			})
		}
	}
}

// Only the apps repo writes an xcconfig: core, cloud and product still take "//", "$", a trailing
// backslash or semicolon, edge spaces and an edge U+200B in a name (rule G still applies to them).
func TestF01_P2_Escape_Xcconfig_RuleIsAppsOnly(t *testing.T) {
	for _, name := range []string{
		"a // $b", `Zephyr\`, "a;", " Zephyr", "Zephyr ", "　Zephyr ", `\`,
		zw + "Zephyr", "Zephyr" + zw, `Zephyr\` + zw, "Zephyr;" + zw, zw, zw + " Zephyr" + zw,
	} {
		t.Run(strconv.Quote(name), func(t *testing.T) {
			doc := variant(t, func(m map[string]any) { m["name"] = name })
			for _, repo := range []string{"core", "cloud"} {
				if got := goStrings(t, gen(t, doc, repo)[goBrand])["Name"]; got != name {
					t.Errorf("%s Go Name = %q, want %q", repo, got, name)
				}
			}
			if lic := gen(t, doc, "product")["LICENSE"]; !strings.Contains(string(lic), "\n"+name+"\n") {
				t.Errorf("product LICENSE lacks the name line %q", name)
			}
		})
	}
}

// ---- A.3 / A.4 Kotlin and Swift literals ----

var literalRE = regexp.MustCompile(`"(?:[^"\\]|\\.)*"`)

// checkLiteralFile requires every line to be structure or one complete constant line (so no raw
// newline can split a literal), then calls bad on the body of every string literal.
func checkLiteralFile(t *testing.T, label string, src []byte, constPrefix string, bad func(body string) string) {
	t.Helper()
	if len(src) == 0 {
		t.Fatalf("%s not written", label)
	}
	strict := regexp.MustCompile(`^\s*` + regexp.QuoteMeta(constPrefix) + `\w+\s*=\s*"(?:[^"\\]|\\.)*"$`)
	for _, line := range strings.Split(strings.TrimRight(string(src), "\n"), "\n") {
		s := strings.TrimSpace(line)
		switch {
		case s == "", strings.HasPrefix(s, "//"), s == "}", s == "package core", s == "object Brand {", s == "public enum Brand {":
		case strings.HasPrefix(s, constPrefix):
			if !strict.MatchString(line) {
				t.Errorf("%s: not one complete string constant: %q", label, line)
				continue
			}
			for _, lit := range literalRE.FindAllString(line, -1) {
				if msg := bad(lit[1 : len(lit)-1]); msg != "" {
					t.Errorf("%s: %s in %s", label, msg, line)
				}
			}
		default:
			t.Errorf("%s: unexpected line %q (a raw newline inside a literal?)", label, line)
		}
	}
}

// ktDollar reports a "$" that is not written \$.
func ktDollar(body string) string {
	if strings.Contains(regexp.MustCompile(`\\.`).ReplaceAllString(body, ""), "$") {
		return "raw $ inside a Kotlin string (string template)"
	}
	return ""
}

// swiftInterp reports a backslash that is not doubled and is followed by "(".
func swiftInterp(body string) string {
	for i := 0; i < len(body); i++ {
		if body[i] != '\\' {
			continue
		}
		if i+1 < len(body) && body[i+1] == '(' {
			return `unescaped \( inside a Swift string (interpolation)`
		}
		i++
	}
	return ""
}

func TestF01_P2_Escape_Kotlin_DollarAndBackslash(t *testing.T) {
	const tagline = `Pay$Day ${x} \ -in-json "q" end\` // tagline is not in the xcconfig
	doc := variant(t, func(m map[string]any) { m["tagline"] = tagline })
	src := gen(t, doc, "apps")[ktPath]
	if want := `const val TAGLINE = "Pay\$Day \${x} \\ -in-json \"q\" end\\"`; !strings.Contains(string(src), want) {
		t.Errorf("Kotlin file lacks %s", want)
	}
	if got := literals(t, ktRE, src)["TAGLINE"]; got != tagline {
		t.Errorf("TAGLINE decodes to %q, want %q", got, tagline)
	}
	checkLiteralFile(t, ktPath, src, "const val ", ktDollar)
}

func TestF01_P2_Escape_Swift_BackslashAndInterpolation(t *testing.T) {
	const name = `Sw\(ift) "q"` // allowed in the xcconfig
	const tagline = `Hi \(who) \\(x) bye\`
	doc := variant(t, func(m map[string]any) { m["name"], m["tagline"] = name, tagline })
	src := gen(t, doc, "apps")[swiftPath]
	if !strings.Contains(string(src), `\\(`) {
		t.Error(`Swift file has no \\( (the backslash of "\(" was not doubled)`)
	}
	if want := `public static let name = "Sw\\(ift) \"q\""`; !strings.Contains(string(src), want) {
		t.Errorf("Swift file lacks %s", want)
	}
	if want := `public static let tagline = "Hi \\(who) \\\\(x) bye\\"`; !strings.Contains(string(src), want) {
		t.Errorf("Swift file lacks %s", want)
	}
	got := literals(t, swiftRE, src)
	if got["name"] != name || got["tagline"] != tagline {
		t.Errorf("name = %q, tagline = %q; want %q and %q", got["name"], got["tagline"], name, tagline)
	}
	checkLiteralFile(t, swiftPath, src, "public static let ", swiftInterp)
}

// ---- A.5 JS ----

func TestF01_P2_Escape_JS_ScriptEndAndBackslash(t *testing.T) {
	const tricky = `Zephyr </script> ${x} \ "q" end\`
	t.Run("cloud", func(t *testing.T) {
		doc := variant(t, func(m map[string]any) { m["name"], m["tagline"] = tricky, tricky })
		js := jsBrand(t, gen(t, doc, "cloud")["web/brand.js"])
		for k, want := range map[string]string{"name": tricky, "tagline": tricky, "approvalStatus": "Waiting for approval in " + tricky} {
			if got, _ := js[k].(string); got != want {
				t.Errorf("web/brand.js %s = %q, want %q", k, got, want)
			}
		}
	})
	t.Run("apps", func(t *testing.T) {
		const name = `Zephyr </script> "q" a\b` // the xcconfig rejects "$" and a trailing backslash in a name
		doc := variant(t, func(m map[string]any) { m["name"], m["tagline"] = name, tricky })
		js := jsBrand(t, gen(t, doc, "apps")["design/brand.js"])
		for k, want := range map[string]string{"name": name, "tagline": tricky} {
			if got, _ := js[k].(string); got != want {
				t.Errorf("design/brand.js %s = %q, want %q", k, got, want)
			}
		}
	})
}

// ---- B footer ----

func TestF01_P2_Footer_NoDoublePeriod(t *testing.T) {
	cases := []struct {
		label           string
		entity, address *string
		want            string // the end of the paragraph, after HTML decoding
	}{
		{"entity and address end in a period", str("Example, Inc."), str("1 Main St."), "Example, Inc. 1 Main St.</p>"},
		{"entity ends in a period only", str("Example, Inc."), str("1 Main St"), "Example, Inc. 1 Main St.</p>"},
		{"address ends in a period only", str("Example Ltd"), str("1 Main St."), "Example Ltd. 1 Main St.</p>"},
		{"neither ends in a period", str("Example Ltd"), str("1 Main St"), "Example Ltd. 1 Main St.</p>"},
		{"development values", nil, nil, "Legal entity not set (development build). Legal address not set (development build).</p>"},
	}
	for _, c := range cases {
		t.Run(c.label, func(t *testing.T) {
			doc := variant(t, func(m map[string]any) {
				if c.entity != nil {
					m["legal_entity"] = *c.entity
				} else {
					m["legal_entity"] = nil
				}
				if c.address != nil {
					m["legal_address"] = *c.address
				}
			})
			text := html.UnescapeString(string(gen(t, doc, "cloud")[footerPath]))
			if strings.Contains(text, "..") {
				t.Errorf("footer has a double period: %s", text)
			}
			if !strings.Contains(text, c.want) {
				t.Errorf("footer does not contain %q: %s", c.want, text)
			}
		})
	}
}
