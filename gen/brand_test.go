package main_test

// Content tests for slice P2: brand constants, F-01 AC1 (rename leaves no brand) and
// AC2 (price 19 reaches the Go and JS outputs), dev values, legal lines.
// Helpers and the command line contract are in gen_test.go.
//
// INTERFACE THE BUILDER MUST PROVIDE (shapes of the generated files)
//
// Brand constants. Concept -> value for slug S, name N, url scheme U (identifiers.url_scheme,
// or S when it is null), after product.Dev() has filled the nulls:
//
//	name N                       slug S                       tagline <tagline>
//	domain, supportEmail, securityEmail   the product value or its dev value
//	daemonBinary S+"d"           cliBinary S                  relayBinary S+"-relay"      controlBinary S+"-control"
//	configDir S                  dataDir S                    urlScheme U
//	envPrefix upper(S with every "-" turned into "_")+"_"     (my-app -> MY_APP_)
//	projectFile S+".json"        branchPrefix S+"/"           databaseFile S+".db"        logFile S+"d.log"
//	prologuePrefix S+"/1"        approvalStatus "Waiting for approval in "+N
//
// Where they live, and the name each language uses (see the concepts table below):
//
//	Go (core and cloud internal/brand/brand_gen.go): package brand, top-level
//	  `const Name = "..."` style string constants, PascalCase (DaemonBinary, CLIBinary, URLScheme,
//	  ProloguePrefix, ...). A const block is fine. Values must be valid Go string literals (use %q).
//	Swift: `public enum Brand` with `public static let daemonBinary = "..."`, lowerCamel, one string literal each.
//	Kotlin: `package core`, `object Brand` with `const val DAEMON_BINARY = "..."`, UPPER_SNAKE.
//	JS (cloud web/brand.js, apps design/brand.js): one statement `const brand = {...};` (`export const`
//	  also accepted) whose object is plain JSON (double-quoted keys, no trailing comma, no comments), keys
//	  lowerCamel (daemonBinary, urlScheme, ...). Swift, Kotlin and JS strings escape `"` as \" and `\` as \\.
//	  HTML output (footer) escapes the name and the legal entity.
//
// Cloud only (Go and JS), in addition to the constants above:
//
//	Go:  const Currency = "USD";  const PriceNotSet = "Price not set";
//	     var Plans = []Plan{{ID: "solo", ..., PriceMonthly: <p>, PriceYearly: <p>}, ...}   (keyed fields)
//	     var Regions = []Region{{ID: "iad", Label: "US East"}, ...}
//	     <p> is `nil` for a null price, otherwise a numeric literal or a one-argument call
//	     around one (for example `price(19)` with `func price(v float64) *float64`), so that a price of 0
//	     is not a null. Plan and Region types are declared in the same file.
//	JS:  brand.currency "USD"; brand.priceNotSet "Price not set"; brand.plans[] objects with
//	     id, name, cpuKind, cpus, memoryMb, volumeGb, relayGbMonth, priceMonthly, priceYearly
//	     (a JSON number, or an explicit null); brand.regions[] with id, label.
//	     brand.idleStopMinutes is idle_stop_minutes as a JSON number; the apps' brand.js and the
//	     Go files do not have it.
//	The relay addresses and the relay allowance of the cloud's Go file are in core_names_test.go.
//
// apple/Brand.xcconfig: `KEY = value` lines: BRAND_NAME, BRAND_BUNDLE_ID, BRAND_TEAM_ID, BRAND_URL_SCHEME.
// android/brand.properties: `key=value` lines: brand.name, brand.applicationId, brand.urlScheme.
//	Bundle and application ids, team id and name are the product values or their dev values.
// store/{apple,google}/listing.md: contain the name, the tagline and the support email. No prices.
// CLA.md: contains the product name and the legal entity. footer.gen.html: contains the name and the legal entity.
// Core outputs and apps outputs do not depend on prices (see gen_test.go).

import (
	"bytes"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

const goBrand = "internal/brand/brand_gen.go"

type concept struct{ key, goName, swiftName, ktName string }

var concepts = []concept{
	{"name", "Name", "name", "NAME"},
	{"slug", "Slug", "slug", "SLUG"},
	{"tagline", "Tagline", "tagline", "TAGLINE"},
	{"domain", "Domain", "domain", "DOMAIN"},
	{"supportEmail", "SupportEmail", "supportEmail", "SUPPORT_EMAIL"},
	{"securityEmail", "SecurityEmail", "securityEmail", "SECURITY_EMAIL"},
	{"daemonBinary", "DaemonBinary", "daemonBinary", "DAEMON_BINARY"},
	{"cliBinary", "CLIBinary", "cliBinary", "CLI_BINARY"},
	{"relayBinary", "RelayBinary", "relayBinary", "RELAY_BINARY"},
	{"controlBinary", "ControlBinary", "controlBinary", "CONTROL_BINARY"},
	{"configDir", "ConfigDir", "configDir", "CONFIG_DIR"},
	{"dataDir", "DataDir", "dataDir", "DATA_DIR"},
	{"urlScheme", "URLScheme", "urlScheme", "URL_SCHEME"},
	{"envPrefix", "EnvPrefix", "envPrefix", "ENV_PREFIX"},
	{"projectFile", "ProjectFile", "projectFile", "PROJECT_FILE"},
	{"branchPrefix", "BranchPrefix", "branchPrefix", "BRANCH_PREFIX"},
	{"databaseFile", "DatabaseFile", "databaseFile", "DATABASE_FILE"},
	{"logFile", "LogFile", "logFile", "LOG_FILE"},
	{"prologuePrefix", "ProloguePrefix", "prologuePrefix", "PROLOGUE_PREFIX"},
	{"approvalStatus", "ApprovalStatus", "approvalStatus", "APPROVAL_STATUS"},
}

const (
	devDomain   = "example.invalid"
	devSupport  = "support@example.invalid"
	devSecurity = "security@example.invalid"
	devEntity   = "Legal entity not set (development build)"
)

// brandValues is the expected value of every concept, keyed by concept.key.
func brandValues(name, slug, scheme, tagline, domain, support, security string) map[string]string {
	return map[string]string{
		"name": name, "slug": slug, "tagline": tagline,
		"domain": domain, "supportEmail": support, "securityEmail": security,
		"daemonBinary": slug + "d", "cliBinary": slug, "relayBinary": slug + "-relay", "controlBinary": slug + "-control",
		"configDir": slug, "dataDir": slug, "urlScheme": scheme,
		"envPrefix":   strings.ToUpper(strings.ReplaceAll(slug, "-", "_")) + "_",
		"projectFile": slug + ".json", "branchPrefix": slug + "/", "databaseFile": slug + ".db", "logFile": slug + "d.log",
		"prologuePrefix": slug + "/1", "approvalStatus": "Waiting for approval in " + name,
	}
}

// ---- parsing the generated files ----

func goFile(t *testing.T, src []byte) *ast.File {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), "brand_gen.go", src, 0)
	if err != nil {
		t.Fatalf("parse generated Go: %v", err)
	}
	return f
}

// goStrings returns every top-level string constant or variable initialised with a literal.
func goStrings(t *testing.T, src []byte) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, d := range goFile(t, src).Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || (gd.Tok != token.CONST && gd.Tok != token.VAR) {
			continue
		}
		for _, s := range gd.Specs {
			vs := s.(*ast.ValueSpec)
			for i, n := range vs.Names {
				if i >= len(vs.Values) {
					break
				}
				if lit, ok := vs.Values[i].(*ast.BasicLit); ok && lit.Kind == token.STRING {
					v, err := strconv.Unquote(lit.Value)
					if err != nil {
						t.Fatalf("%s: bad string literal %s", n.Name, lit.Value)
					}
					out[n.Name] = v
				}
			}
		}
	}
	return out
}

type goPlan struct {
	id              string
	monthly, yearly *float64
}

// numberOf reads `nil`, 19, or f(19) (any one-argument call).
func numberOf(t *testing.T, e ast.Expr) *float64 {
	t.Helper()
	switch v := e.(type) {
	case *ast.Ident:
		if v.Name == "nil" {
			return nil
		}
	case *ast.BasicLit:
		if f, err := strconv.ParseFloat(v.Value, 64); err == nil {
			return &f
		}
	case *ast.CallExpr:
		if len(v.Args) == 1 {
			return numberOf(t, v.Args[0])
		}
	}
	t.Fatalf("price expression is neither nil, a number nor a one-argument call around a number: %T", e)
	return nil
}

// goSlice returns the keyed composite literals of `var <name> = []T{{...}, ...}` as field -> expression.
func goSlice(t *testing.T, src []byte, name string) []map[string]ast.Expr {
	t.Helper()
	var out []map[string]ast.Expr
	found := false
	for _, d := range goFile(t, src).Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.VAR {
			continue
		}
		for _, s := range gd.Specs {
			vs := s.(*ast.ValueSpec)
			if len(vs.Names) != 1 || vs.Names[0].Name != name || len(vs.Values) != 1 {
				continue
			}
			found = true
			cl, ok := vs.Values[0].(*ast.CompositeLit)
			if !ok {
				t.Fatalf("var %s is not a composite literal", name)
			}
			for _, el := range cl.Elts {
				item, ok := el.(*ast.CompositeLit)
				if !ok {
					t.Fatalf("var %s: element is not a composite literal", name)
				}
				fields := map[string]ast.Expr{}
				for _, kv := range item.Elts {
					kve, ok := kv.(*ast.KeyValueExpr)
					if !ok {
						t.Fatalf("var %s: fields must be keyed", name)
					}
					fields[kve.Key.(*ast.Ident).Name] = kve.Value
				}
				out = append(out, fields)
			}
		}
	}
	if !found {
		t.Fatalf("generated Go has no `var %s = []...{...}`", name)
	}
	return out
}

func goPlans(t *testing.T, src []byte) []goPlan {
	t.Helper()
	var out []goPlan
	for _, f := range goSlice(t, src, "Plans") {
		id := strLit(t, f["ID"])
		for _, k := range []string{"PriceMonthly", "PriceYearly"} {
			if f[k] == nil {
				t.Fatalf("Plans[%s] has no %s field", id, k)
			}
		}
		out = append(out, goPlan{id, numberOf(t, f["PriceMonthly"]), numberOf(t, f["PriceYearly"])})
	}
	return out
}

func goRegionIDs(t *testing.T, src []byte) []string {
	t.Helper()
	var out []string
	for _, f := range goSlice(t, src, "Regions") {
		out = append(out, strLit(t, f["ID"]))
	}
	return out
}

func strLit(t *testing.T, e ast.Expr) string {
	t.Helper()
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		t.Fatalf("ID field is not a string literal: %T", e)
	}
	s, err := strconv.Unquote(lit.Value)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

var (
	swiftRE = regexp.MustCompile(`(?m)^\s*(?:public\s+)?static\s+let\s+(\w+)\s*(?::\s*String\s*)?=\s*"((?:[^"\\]|\\.)*)"`)
	ktRE    = regexp.MustCompile(`(?m)^\s*(?:public\s+)?const\s+val\s+(\w+)\s*(?::\s*String\s*)?=\s*"((?:[^"\\]|\\.)*)"`)
	jsRE    = regexp.MustCompile(`(?m)^(?:export\s+)?const\s+brand\s*=\s*`)
	xcRE    = regexp.MustCompile(`(?m)^([A-Z][A-Z0-9_]*)[ \t]*=[ \t]*(.*?)[ \t]*$`)
	propRE  = regexp.MustCompile(`(?m)^([A-Za-z][A-Za-z0-9_.]*)[ \t]*=[ \t]*(.*?)[ \t]*$`)
	ktPkgRE = regexp.MustCompile(`(?m)^package core$`)
)

func literals(t *testing.T, re *regexp.Regexp, src []byte) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, m := range re.FindAllSubmatch(src, -1) {
		v, err := strconv.Unquote(`"` + strings.ReplaceAll(string(m[2]), `\$`, `$`) + `"`)
		if err != nil {
			t.Fatalf("%s: bad string literal %q", m[1], m[2])
		}
		out[string(m[1])] = v
	}
	return out
}

func lines(re *regexp.Regexp, src []byte) map[string]string {
	out := map[string]string{}
	for _, m := range re.FindAllSubmatch(src, -1) {
		out[string(m[1])] = string(m[2])
	}
	return out
}

func jsBrand(t *testing.T, src []byte) map[string]any {
	t.Helper()
	loc := jsRE.FindIndex(src)
	if loc == nil {
		t.Fatal("no `const brand = {...};` statement")
	}
	var m map[string]any
	if err := json.NewDecoder(bytes.NewReader(src[loc[1]:])).Decode(&m); err != nil {
		t.Fatalf("the brand object is not plain JSON: %v", err)
	}
	return m
}

// checkConstants compares every concept in every file of repo that carries them.
func checkConstants(t *testing.T, repo string, files map[string][]byte, want map[string]string) {
	t.Helper()
	get := func(path string) []byte {
		b, ok := files[path]
		if !ok {
			t.Errorf("%s: %s not written", repo, path)
		}
		return b
	}
	jsCheck := func(path string) {
		src := get(path)
		if src == nil {
			return
		}
		js := jsBrand(t, src)
		for _, c := range concepts {
			if got, _ := js[c.key].(string); got != want[c.key] {
				t.Errorf("%s: %s: %s = %q, want %q", repo, path, c.key, got, want[c.key])
			}
		}
	}
	if repo == "core" || repo == "cloud" {
		if src := get(goBrand); src != nil {
			strs := goStrings(t, src)
			for _, c := range concepts {
				if got, ok := strs[c.goName]; !ok || got != want[c.key] {
					t.Errorf("%s: %s: %s = %q (present %v), want %q", repo, goBrand, c.goName, got, ok, want[c.key])
				}
			}
		}
	}
	switch repo {
	case "cloud":
		jsCheck("web/brand.js")
	case "apps":
		jsCheck("design/brand.js")
		if src := get("apple/Core/Sources/Core/Brand.generated.swift"); src != nil {
			strs := literals(t, swiftRE, src)
			for _, c := range concepts {
				if got, ok := strs[c.swiftName]; !ok || got != want[c.key] {
					t.Errorf("apps: Swift: %s = %q (present %v), want %q", c.swiftName, got, ok, want[c.key])
				}
			}
		}
		if src := get("android/core/src/main/kotlin/core/Brand.generated.kt"); src != nil {
			if !ktPkgRE.Match(src) {
				t.Error("apps: Kotlin file lacks the line `package core`")
			}
			strs := literals(t, ktRE, src)
			for _, c := range concepts {
				if got, ok := strs[c.ktName]; !ok || got != want[c.key] {
					t.Errorf("apps: Kotlin: %s = %q (present %v), want %q", c.ktName, got, ok, want[c.key])
				}
			}
		}
	}
}

type idWant struct{ name, bundle, team, appID, scheme string }

func checkIDs(t *testing.T, files map[string][]byte, w idWant) {
	t.Helper()
	xc := lines(xcRE, files["apple/Brand.xcconfig"])
	for k, want := range map[string]string{
		"BRAND_NAME": w.name, "BRAND_BUNDLE_ID": w.bundle, "BRAND_TEAM_ID": w.team, "BRAND_URL_SCHEME": w.scheme,
	} {
		if xc[k] != want {
			t.Errorf("Brand.xcconfig: %s = %q, want %q", k, xc[k], want)
		}
	}
	pr := lines(propRE, files["android/brand.properties"])
	for k, want := range map[string]string{
		"brand.name": w.name, "brand.applicationId": w.appID, "brand.urlScheme": w.scheme,
	} {
		if pr[k] != want {
			t.Errorf("brand.properties: %s = %q, want %q", k, pr[k], want)
		}
	}
}

func genAll(t *testing.T, doc []byte) map[string]map[string][]byte {
	t.Helper()
	out := map[string]map[string][]byte{}
	for _, repo := range repos {
		out[repo] = gen(t, doc, repo)
	}
	return out
}

func str(s string) *string { return &s }

// setAllNullable fills every null of the committed file, prices included.
func setAllNullable(m map[string]any) {
	m["domain"] = "zephyr.test"
	m["legal_entity"] = "Zephyr Labs GmbH"
	m["legal_address"] = "1 Main Street, Berlin"
	m["support_email"] = "help@zephyr.test"
	m["security_email"] = "sec@zephyr.test"
	id := ids(m)
	id["apple_bundle_id"] = "test.zephyr.app"
	id["apple_team_id"] = "ABCDE12345"
	id["android_application_id"] = "test.zephyr.android"
	id["go_module"] = "example.test/zephyr"
	id["github_org"] = "zephyr-labs"
	id["firebase_project_id"] = "zephyr-proj"
	for _, p := range plans(m) {
		p["price_monthly"] = 19
		p["price_yearly"] = 190
	}
}

// ---- F-01 AC1 ----

// Given name "Zephyr" (and the slug and URL scheme that go with it), no output of any repo
// contains the old slug, the old name or "outpost" in any case; binary names, URL scheme and
// env prefix are the new ones.
func TestF01_A1_RenameLeavesNoBrand(t *testing.T) {
	orig := committedProduct(t)
	forbidden := []string{strings.ToLower(orig.Slug), strings.ToLower(orig.Name), "outpost"}
	doc := variant(t, func(m map[string]any) {
		m["name"], m["slug"] = "Zephyr", "zephyr"
		ids(m)["url_scheme"] = "zephyr"
		// The GitHub org is part of the identity too: the core release URLs carry it.
		ids(m)["github_org"] = "zephyr-labs"
	})
	want := brandValues("Zephyr", "zephyr", "zephyr", orig.Tagline, devDomain, devSupport, devSecurity)
	for repo, files := range genAll(t, doc) {
		for path, data := range files {
			low := strings.ToLower(string(data))
			for _, f := range forbidden {
				if strings.Contains(low, f) {
					t.Errorf("%s/%s contains %q", repo, path, f)
				}
			}
			if !strings.Contains(low, "zephyr") {
				t.Errorf("%s/%s mentions neither the new name nor the new slug", repo, path)
			}
		}
		checkConstants(t, repo, files, want)
	}
}

// Every derived constant, for slugs with hyphens, digits and a null url scheme.
func TestF01_P2_ConstantDerivationTable(t *testing.T) {
	tagline := committedProduct(t).Tagline
	cases := []struct {
		name, slug string
		scheme     *string
	}{
		{"My App", "my-app", str("myapp")},
		{"Null Scheme", "null-scheme", nil},
		{"A1 B2 C3", "a1-b2-c3", str("a1b2c3")},
	}
	for _, c := range cases {
		t.Run(c.slug, func(t *testing.T) {
			doc := variant(t, func(m map[string]any) {
				m["name"], m["slug"] = c.name, c.slug
				if c.scheme == nil {
					ids(m)["url_scheme"] = nil
				} else {
					ids(m)["url_scheme"] = *c.scheme
				}
			})
			scheme := c.slug
			if c.scheme != nil {
				scheme = *c.scheme
			}
			want := brandValues(c.name, c.slug, scheme, tagline, devDomain, devSupport, devSecurity)
			for repo, files := range genAll(t, doc) {
				checkConstants(t, repo, files, want)
			}
		})
	}
	if got := brandValues("My App", "my-app", "myapp", "", "", "", "")["envPrefix"]; got != "MY_APP_" {
		t.Fatalf("test table broken: env prefix %q", got)
	}
}

// ---- F-01 AC2 ----

func priceDoc(t *testing.T, monthly, yearly any) []byte {
	return variant(t, func(m map[string]any) {
		plans(m)[0]["price_monthly"] = monthly
		plans(m)[0]["price_yearly"] = yearly
	})
}

func wantPrice(t *testing.T, label string, got, want *float64) {
	t.Helper()
	switch {
	case got == nil && want == nil:
	case got == nil || want == nil:
		t.Errorf("%s = %v, want %v", label, deref(got), deref(want))
	case *got != *want:
		t.Errorf("%s = %v, want %v", label, *got, *want)
	}
}

func deref(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}

func jsPlanPrice(t *testing.T, js map[string]any, i int, key string) *float64 {
	t.Helper()
	list, _ := js["plans"].([]any)
	if i >= len(list) {
		t.Fatalf("JS brand.plans has %d entries, want index %d", len(list), i)
	}
	obj, _ := list[i].(map[string]any)
	v, present := obj[key]
	if !present {
		t.Errorf("JS plans[%d].%s is missing; a null price must be an explicit null", i, key)
		return nil
	}
	if v == nil {
		return nil
	}
	f, ok := v.(float64)
	if !ok {
		t.Fatalf("JS plans[%d].%s = %v (%T), want a number or null", i, key, v, v)
	}
	return &f
}

func fp(f float64) *float64 { return &f }

// Given plans[0].price_monthly is 19, the cloud Go and JS outputs carry 19 (and a
// fractional yearly price exactly); the other plan stays null.
func TestF01_A2_Price19_CarriedByCloudGoAndJS(t *testing.T) {
	files := gen(t, priceDoc(t, 19, 190.5), "cloud")

	gp := goPlans(t, files[goBrand])
	if len(gp) != 2 || gp[0].id != "solo" || gp[1].id != "pro" {
		t.Fatalf("Go Plans = %+v, want solo and pro", gp)
	}
	wantPrice(t, "Go Plans[solo].PriceMonthly", gp[0].monthly, fp(19))
	wantPrice(t, "Go Plans[solo].PriceYearly", gp[0].yearly, fp(190.5))
	wantPrice(t, "Go Plans[pro].PriceMonthly", gp[1].monthly, nil)
	wantPrice(t, "Go Plans[pro].PriceYearly", gp[1].yearly, nil)
	compileGo(t, files[goBrand])

	js := jsBrand(t, files["web/brand.js"])
	wantPrice(t, "JS plans[0].priceMonthly", jsPlanPrice(t, js, 0, "priceMonthly"), fp(19))
	wantPrice(t, "JS plans[0].priceYearly", jsPlanPrice(t, js, 0, "priceYearly"), fp(190.5))
	wantPrice(t, "JS plans[1].priceMonthly", jsPlanPrice(t, js, 1, "priceMonthly"), nil)
	wantPrice(t, "JS plans[1].priceYearly", jsPlanPrice(t, js, 1, "priceYearly"), nil)
}

// Given every price is null, prices stay null (never 0) and the outputs carry "Price not set".
func TestF01_A2_NullPrices_StayNullAndSayPriceNotSet(t *testing.T) {
	files := gen(t, committed(t), "cloud")
	for i, p := range goPlans(t, files[goBrand]) {
		wantPrice(t, "Go plan "+strconv.Itoa(i)+" PriceMonthly", p.monthly, nil)
		wantPrice(t, "Go plan "+strconv.Itoa(i)+" PriceYearly", p.yearly, nil)
	}
	js := jsBrand(t, files["web/brand.js"])
	for i := 0; i < 2; i++ {
		wantPrice(t, "JS plan "+strconv.Itoa(i)+" priceMonthly", jsPlanPrice(t, js, i, "priceMonthly"), nil)
		wantPrice(t, "JS plan "+strconv.Itoa(i)+" priceYearly", jsPlanPrice(t, js, i, "priceYearly"), nil)
	}
	if got := goStrings(t, files[goBrand])["PriceNotSet"]; got != "Price not set" {
		t.Errorf("Go PriceNotSet = %q, want %q", got, "Price not set")
	}
	if got, _ := js["priceNotSet"].(string); got != "Price not set" {
		t.Errorf("JS priceNotSet = %q, want %q", got, "Price not set")
	}
}

// A price of 0 is a price (a free plan), not a null.
func TestF01_A2_PriceZero_IsNotNull(t *testing.T) {
	files := gen(t, priceDoc(t, 0, nil), "cloud")
	wantPrice(t, "Go PriceMonthly", goPlans(t, files[goBrand])[0].monthly, fp(0))
	wantPrice(t, "Go PriceYearly", goPlans(t, files[goBrand])[0].yearly, nil)
	js := jsBrand(t, files["web/brand.js"])
	wantPrice(t, "JS priceMonthly", jsPlanPrice(t, js, 0, "priceMonthly"), fp(0))
	wantPrice(t, "JS priceYearly", jsPlanPrice(t, js, 0, "priceYearly"), nil)
	compileGo(t, files[goBrand])
}

// Apps never show prices (CLAUDE.md Never #8) and the public core and product repos do not need
// them: their outputs are byte-identical whatever the prices are.
func TestF01_A2_CoreAndAppsIgnorePrices(t *testing.T) {
	docs := map[string][]byte{
		"null": committed(t), "19": priceDoc(t, 19, 190.5), "zero": priceDoc(t, 0, 0),
	}
	for _, repo := range []string{"core", "apps", "product"} {
		base := gen(t, docs["null"], repo)
		for name, doc := range docs {
			sameTree(t, repo+" prices "+name, base, gen(t, doc, repo))
		}
	}
}

// Plans, regions and currency reach the cloud outputs as written in product.json.
func TestF01_P2_CloudCarriesPlansRegionsCurrency(t *testing.T) {
	files := gen(t, committed(t), "cloud")
	goSrc := files[goBrand]
	strs := goStrings(t, goSrc)
	js := jsBrand(t, files["web/brand.js"])
	if strs["Currency"] != "USD" || js["currency"] != "USD" {
		t.Errorf("currency: Go %q, JS %v, want USD", strs["Currency"], js["currency"])
	}
	if got := goRegionIDs(t, goSrc); strings.Join(got, ",") != "iad,fra,sin" {
		t.Errorf("Go Regions ids = %v, want iad,fra,sin", got)
	}
	regions, _ := js["regions"].([]any)
	var labels []string
	for _, r := range regions {
		labels = append(labels, r.(map[string]any)["id"].(string)+"="+r.(map[string]any)["label"].(string))
	}
	if strings.Join(labels, ",") != "iad=US East,fra=Europe (Frankfurt),sin=Asia (Singapore)" {
		t.Errorf("JS regions = %v", labels)
	}
	jp, _ := js["plans"].([]any)
	if len(jp) != 2 {
		t.Fatalf("JS plans has %d entries, want 2", len(jp))
	}
	pro := jp[1].(map[string]any)
	want := map[string]any{
		"id": "pro", "name": "Pro", "cpuKind": "shared", "cpus": 4.0, "memoryMb": 8192.0,
		"volumeGb": 50.0, "relayGbMonth": 150.0,
	}
	for k, v := range want {
		if pro[k] != v {
			t.Errorf("JS plans[1].%s = %v, want %v", k, pro[k], v)
		}
	}
}

// The idle time of a hosted server reaches the website only.
func TestM35S10_IdleStopMinutesInCloudJSOnly(t *testing.T) {
	for _, c := range []struct {
		label string
		doc   []byte
		want  float64
	}{
		{"committed", committed(t), float64(committedProduct(t).IdleStopMin)},
		{"changed", variant(t, func(m map[string]any) { m["idle_stop_minutes"] = 42 }), 42},
		{"zero", variant(t, func(m map[string]any) { m["idle_stop_minutes"] = 0 }), 0},
	} {
		t.Run(c.label, func(t *testing.T) {
			files := genAll(t, c.doc)
			js := jsBrand(t, files["cloud"]["web/brand.js"])
			if got, ok := js["idleStopMinutes"].(float64); !ok || got != c.want {
				t.Errorf("cloud idleStopMinutes = %v, want the number %v", js["idleStopMinutes"], c.want)
			}
			if v, ok := jsBrand(t, files["apps"]["design/brand.js"])["idleStopMinutes"]; ok {
				t.Errorf("apps brand.js has idleStopMinutes = %v", v)
			}
			for _, repo := range []string{"core", "cloud"} {
				if strings.Contains(strings.ToLower(string(files[repo][goBrand])), "idlestop") {
					t.Errorf("%s Go file carries the idle time", repo)
				}
			}
		})
	}
}

// ---- dev values, pass-through, legal lines ----

// With the committed file (nulls everywhere) the outputs carry the A-06 dev values.
func TestF01_P2_DevValuesInOutputs(t *testing.T) {
	p := committedProduct(t)
	t.Run("committed file", func(t *testing.T) {
		files := genAll(t, committed(t))
		dev := "invalid.example." + p.Slug
		checkIDs(t, files["apps"], idWant{p.Name, dev, "0000000000", dev, *p.Identifiers.URLScheme})
		want := brandValues(p.Name, p.Slug, *p.Identifiers.URLScheme, p.Tagline, devDomain, devSupport, devSecurity)
		for repo, f := range files {
			checkConstants(t, repo, f, want)
		}
	})
	t.Run("hyphenated slug", func(t *testing.T) {
		doc := variant(t, func(m map[string]any) { m["slug"] = "my-app"; ids(m)["url_scheme"] = "myapp" })
		files := gen(t, doc, "apps")
		checkIDs(t, files, idWant{p.Name, "invalid.example.my-app", "0000000000", "invalid.example.my_app", "myapp"})
	})
}

// Values that are set pass through untouched, and no dev value appears next to them.
func TestF01_P2_SetValuesPassThrough(t *testing.T) {
	p := committedProduct(t)
	doc := variant(t, func(m map[string]any) {
		setAllNullable(m)
		m["name"], m["slug"] = "Zephyr", "zephyr"
		ids(m)["url_scheme"] = "zephyrlink"
	})
	files := genAll(t, doc)
	checkIDs(t, files["apps"], idWant{"Zephyr", "test.zephyr.app", "ABCDE12345", "test.zephyr.android", "zephyrlink"})
	want := brandValues("Zephyr", "zephyr", "zephyrlink", p.Tagline, "zephyr.test", "help@zephyr.test", "sec@zephyr.test")
	for repo, f := range files {
		checkConstants(t, repo, f, want)
		for path, data := range f {
			low := strings.ToLower(string(data))
			for _, bad := range []string{"example.invalid", "invalid.example", "development build", "0000000000"} {
				if strings.Contains(low, bad) {
					t.Errorf("%s/%s contains the dev value %q although every value is set", repo, path, bad)
				}
			}
		}
	}
	if !bytes.Contains(files["core"]["CLA.md"], []byte("Zephyr Labs GmbH")) {
		t.Error("core CLA.md does not carry the legal entity")
	}
	if !strings.Contains(html.UnescapeString(string(files["cloud"]["web/partials/footer.gen.html"])), "Zephyr Labs GmbH") {
		t.Error("cloud footer does not carry the legal entity")
	}
}

// agplBody is the reference text: the product repo's own LICENSE from the line holding the title.
func agplBody(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "LICENSE"))
	if err != nil {
		t.Fatal(err)
	}
	i := bytes.Index(b, []byte("GNU AFFERO GENERAL PUBLIC LICENSE"))
	if i < 0 {
		t.Fatal("reference LICENSE has no AGPL title")
	}
	start := bytes.LastIndexByte(b[:i], '\n') + 1
	if len(b)-start < 30000 {
		t.Fatalf("reference AGPL text is only %d bytes", len(b)-start)
	}
	return b[start:]
}

// D-24: one generated copyright block, then the AGPL text byte for byte.
func TestF01_P2_License_BlockAndVerbatimBody(t *testing.T) {
	ref := agplBody(t)
	name := committedProduct(t).Name
	for _, c := range []struct {
		label, repo, entity string
		set                 bool
	}{
		{"null entity", "core", devEntity, false},
		{"set entity", "core", "Zephyr Labs GmbH", true},
		{"null entity", "product", devEntity, false},
		{"set entity", "product", "Zephyr Labs GmbH", true},
	} {
		t.Run(c.repo+"/"+c.label, func(t *testing.T) {
			doc := variant(t, func(m map[string]any) { m["legal_entity"] = nil })
			if c.set {
				doc = variant(t, func(m map[string]any) { m["legal_entity"] = c.entity })
			}
			lic := gen(t, doc, c.repo)["LICENSE"]
			i := bytes.Index(lic, ref)
			if i < 0 {
				t.Fatal("LICENSE does not contain the AGPL text byte for byte")
			}
			if !bytes.HasSuffix(lic, ref) {
				t.Error("LICENSE has content after the AGPL text")
			}
			head := strings.Split(strings.TrimRight(string(lic[:i]), "\n"), "\n")
			if head[0] != marker {
				t.Errorf("first line %q, want the marker", head[0])
			}
			var year []string
			for _, l := range head {
				if strings.HasPrefix(l, "Copyright (C)") {
					year = append(year, l)
				}
			}
			if len(year) != 1 || year[0] != "Copyright (C) 2026 "+c.entity {
				t.Errorf("copyright lines in the block = %q, want exactly %q", year, "Copyright (C) 2026 "+c.entity)
			}
			block := "\n" + strings.Join(head, "\n") + "\n"
			for _, want := range []string{"\n" + name + "\n", "\nSPDX-License-Identifier: AGPL-3.0-only\n"} {
				if !strings.Contains(block, want) {
					t.Errorf("block lacks the line %q", strings.TrimSpace(want))
				}
			}
			if n := bytes.Count(lic, []byte("Copyright (C) 2026")); n != 1 {
				t.Errorf("%d occurrences of the generated copyright line, want 1", n)
			}
		})
	}
}

// The product repo's LICENSE is the same file as the core LICENSE, byte for byte, whatever the product says.
func TestF01_P2_ProductLicenseIsByteIdenticalToCoreLicense(t *testing.T) {
	docs := map[string][]byte{
		"committed": committed(t),
		"set values": variant(t, func(m map[string]any) {
			setAllNullable(m)
			m["name"], m["slug"] = "Zephyr", "zephyr"
			ids(m)["url_scheme"] = "zephyr"
		}),
	}
	for label, doc := range docs {
		t.Run(label, func(t *testing.T) {
			core, prod := gen(t, doc, "core")["LICENSE"], gen(t, doc, "product")["LICENSE"]
			if len(prod) == 0 || !bytes.Equal(core, prod) {
				t.Errorf("product LICENSE (%d bytes) differs from core LICENSE (%d bytes): %s", len(prod), len(core), firstDiff(prod, core))
			}
		})
	}
}

// The CLA entity line and the website footer carry the entity (dev text when null) and the name.
func TestF01_P2_LegalEntityLines_CLAAndFooter(t *testing.T) {
	name := committedProduct(t).Name
	for _, c := range []struct {
		label  string
		doc    func() []byte
		entity string
	}{
		{"null entity", func() []byte {
			return variant(t, func(m map[string]any) { m["legal_entity"] = nil })
		}, devEntity},
		{"set entity", func() []byte {
			return variant(t, func(m map[string]any) { m["legal_entity"] = "Acme Labs GmbH" })
		}, "Acme Labs GmbH"},
	} {
		t.Run(c.label, func(t *testing.T) {
			doc := c.doc()
			cla := string(gen(t, doc, "core")["CLA.md"])
			footer := html.UnescapeString(string(gen(t, doc, "cloud")["web/partials/footer.gen.html"]))
			for label, text := range map[string]string{"CLA.md": cla, "footer": footer} {
				for _, want := range []string{c.entity, name} {
					if !strings.Contains(text, want) {
						t.Errorf("%s does not contain %q", label, want)
					}
				}
			}
		})
	}
}

// The store listings (apps) carry name, tagline and support email, whether set or dev.
func TestF01_P2_StoreListings_NameTaglineSupportEmail(t *testing.T) {
	p := committedProduct(t)
	for _, c := range []struct {
		label   string
		doc     []byte
		support string
	}{
		{"dev values", committed(t), devSupport},
		{"set values", variant(t, setAllNullable), "help@zephyr.test"},
	} {
		files := gen(t, c.doc, "apps")
		for _, path := range []string{"store/apple/listing.md", "store/google/listing.md"} {
			text := string(files[path])
			for _, want := range []string{p.Name, p.Tagline, c.support} {
				if !strings.Contains(text, want) {
					t.Errorf("%s (%s) does not contain %q", path, c.label, want)
				}
			}
		}
	}
}

// Names with quotes, backslashes and markup come out as valid literals in every language
// and as escaped text in HTML.
func TestF01_P2_SpecialCharactersInName(t *testing.T) {
	const name = `Zephyr "Q" \ <b> & Co`
	escaped := `Zephyr \"Q\" \\ <b> & Co`
	doc := variant(t, func(m map[string]any) { m["name"] = name })
	files := genAll(t, doc)

	for _, repo := range []string{"core", "cloud"} {
		src := files[repo][goBrand]
		if got := goStrings(t, src)["Name"]; got != name {
			t.Errorf("%s Go Name = %q, want %q", repo, got, name)
		}
		compileGo(t, src)
	}
	for path, repo := range map[string]string{"web/brand.js": "cloud", "design/brand.js": "apps"} {
		if got, _ := jsBrand(t, files[repo][path])["name"].(string); got != name {
			t.Errorf("%s name = %q, want %q", path, got, name)
		}
	}
	for _, path := range []string{
		"apple/Core/Sources/Core/Brand.generated.swift",
		"android/core/src/main/kotlin/core/Brand.generated.kt",
	} {
		if !bytes.Contains(files["apps"][path], []byte(`"`+escaped+`"`)) {
			t.Errorf("%s lacks the name as the literal %q", path, `"`+escaped+`"`)
		}
	}
	footer := string(files["cloud"]["web/partials/footer.gen.html"])
	if strings.Contains(footer, "<b>") || strings.Contains(footer, "& Co") {
		t.Error("footer contains the name unescaped")
	}
	if !strings.Contains(html.UnescapeString(footer), name) {
		t.Error("footer does not decode back to the name")
	}
}
