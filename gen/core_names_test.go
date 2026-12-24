package main_test

// Tests for slice S03 (F-05 names, BRAND-NAMES): extra constants in the core
// internal/brand/brand_gen.go, every one derived from existing product.json
// fields, so product.json stays the single source and no field is added. M35-S10
// adds the second relay and gives the cloud's brand_gen.go three of them.
//
// Concept -> value for slug S, domain D (the product value or its dev value), org O
// (github_org or its dev value), hosts.relay R and hosts.push P, after product.Dev():
//
//	SystemdUnit S+".service"              LaunchAgentLabel reverse(D)+"."+S+"d"
//	ScheduledTaskName S+"d"               WindowsServiceName S+"d"
//	CtlPipe, HookPipe `\\.\pipe\`+S+"-ctl", `\\.\pipe\`+S+"-hook"
//	KeychainLabel S+"-master-key"
//	DefaultRelayURL "wss://"+R+"."+D      SecondRelayURL "wss://"+R+"2."+D
//	PushGatewayURL "https://"+P+"."+D
//	ReleaseAPIURL "https://api.github.com/repos/"+O+"/"+S+"/releases/latest"
//	ReleaseDownloadURL "https://github.com/"+O+"/"+S+"/releases/download"
//	SelfHostRelayFreeGBMonth, SelfHostRelayThrottleKbps: self_host_relay as integers
//
// reverse(D) turns the labels of D around: a.b.c becomes c.b.a.
//
// The cloud's brand_gen.go carries DefaultRelayURL, SecondRelayURL and
// SelfHostRelayFreeGBMonth with the same values, and none of the others.
//
// For core and cloud, gen fails and writes nothing when R+"2" is another entry of
// hosts or is longer than 63 characters.

import (
	"go/ast"
	"go/token"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

type coreNames struct {
	slug, domain, org, relayHost, pushHost string
	freeGB, throttle                       int
}

func reverseLabels(d string) string {
	l := strings.Split(d, ".")
	for i, j := 0, len(l)-1; i < j; i, j = i+1, j-1 {
		l[i], l[j] = l[j], l[i]
	}
	return strings.Join(l, ".")
}

func (n coreNames) wantStrings() map[string]string {
	return map[string]string{
		"SystemdUnit":        n.slug + ".service",
		"LaunchAgentLabel":   reverseLabels(n.domain) + "." + n.slug + "d",
		"ScheduledTaskName":  n.slug + "d",
		"WindowsServiceName": n.slug + "d",
		"CtlPipe":            `\\.\pipe\` + n.slug + "-ctl",
		"HookPipe":           `\\.\pipe\` + n.slug + "-hook",
		"KeychainLabel":      n.slug + "-master-key",
		"DefaultRelayURL":    "wss://" + n.relayHost + "." + n.domain,
		"SecondRelayURL":     "wss://" + n.relayHost + "2." + n.domain,
		"PushGatewayURL":     "https://" + n.pushHost + "." + n.domain,
		"ReleaseAPIURL":      "https://api.github.com/repos/" + n.org + "/" + n.slug + "/releases/latest",
		"ReleaseDownloadURL": "https://github.com/" + n.org + "/" + n.slug + "/releases/download",
	}
}

// goInts returns every top-level constant initialised with an integer literal.
func goInts(t *testing.T, src []byte) map[string]int {
	t.Helper()
	out := map[string]int{}
	for _, d := range goFile(t, src).Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, s := range gd.Specs {
			vs := s.(*ast.ValueSpec)
			for i, n := range vs.Names {
				if i >= len(vs.Values) {
					break
				}
				if lit, ok := vs.Values[i].(*ast.BasicLit); ok && lit.Kind == token.INT {
					v, err := strconv.Atoi(lit.Value)
					if err != nil {
						t.Fatalf("%s: bad integer literal %s", n.Name, lit.Value)
					}
					out[n.Name] = v
				}
			}
		}
	}
	return out
}

func checkCoreNames(t *testing.T, doc []byte, want coreNames) {
	t.Helper()
	src := gen(t, doc, "core")[goBrand]
	strs := goStrings(t, src)
	for name, v := range want.wantStrings() {
		if got, ok := strs[name]; !ok || got != v {
			t.Errorf("%s = %q (present %v), want %q", name, got, ok, v)
		}
	}
	ints := goInts(t, src)
	for name, v := range map[string]int{
		"SelfHostRelayFreeGBMonth": want.freeGB, "SelfHostRelayThrottleKbps": want.throttle,
	} {
		if got, ok := ints[name]; !ok || got != v {
			t.Errorf("%s = %d (present %v), want %d", name, got, ok, v)
		}
	}
	compileGo(t, src)
}

// cloudNames are the core names that the cloud's Go file carries too.
var cloudNames = []string{"DefaultRelayURL", "SecondRelayURL", "SelfHostRelayFreeGBMonth"}

func checkCloudNames(t *testing.T, doc []byte, want coreNames) {
	t.Helper()
	src := gen(t, doc, "cloud")[goBrand]
	strs := goStrings(t, src)
	for _, name := range []string{"DefaultRelayURL", "SecondRelayURL"} {
		if got, ok := strs[name]; !ok || got != want.wantStrings()[name] {
			t.Errorf("cloud: %s = %q (present %v), want %q", name, got, ok, want.wantStrings()[name])
		}
	}
	if got, ok := goInts(t, src)["SelfHostRelayFreeGBMonth"]; !ok || got != want.freeGB {
		t.Errorf("cloud: SelfHostRelayFreeGBMonth = %d (present %v), want %d", got, ok, want.freeGB)
	}
	compileGo(t, src)
}

// The committed file: null domain and org take their development values, so the
// hosts print example.invalid and the release URLs the development org.
func TestF05_B_CoreNamesFromCommittedProduct(t *testing.T) {
	p := committedProduct(t).Dev()
	want := coreNames{
		slug: p.Slug, domain: *p.Domain, org: *p.Identifiers.GitHubOrg,
		relayHost: p.Hosts.Relay, pushHost: p.Hosts.Push,
		freeGB: p.SelfHostRelay.FreeGBMonth, throttle: p.SelfHostRelay.ThrottleKbps,
	}
	checkCoreNames(t, committed(t), want)
	checkCloudNames(t, committed(t), want)
	if *p.Domain != devDomain {
		t.Fatalf("committed product has domain %q; this test expects the development value", *p.Domain)
	}
}

// Every input is changed: slug with a hyphen, a three-label domain, an org, both
// hosts and the allowance.
func TestF05_B_CoreNamesFollowProductJSON(t *testing.T) {
	doc := variant(t, func(m map[string]any) {
		m["slug"] = "my-app"
		m["domain"] = "my.app.test"
		ids(m)["github_org"] = "my-org"
		m["hosts"].(map[string]any)["relay"] = "r1"
		m["hosts"].(map[string]any)["push"] = "gw"
		m["self_host_relay"] = map[string]any{"free_gb_month": 7, "throttle_kbps": 100}
	})
	want := coreNames{
		slug: "my-app", domain: "my.app.test", org: "my-org",
		relayHost: "r1", pushHost: "gw", freeGB: 7, throttle: 100,
	}
	checkCoreNames(t, doc, want)
	checkCloudNames(t, doc, want)
}

// The names are core constants: apps and product outputs carry none of them, and
// the cloud only those of cloudNames, in its Go file (POINTER-BUMPS).
func TestF05_B_CoreNamesOnlyInCore(t *testing.T) {
	doc := committed(t)
	var names []string
	for name := range (coreNames{}).wantStrings() {
		names = append(names, name)
	}
	names = append(names, "SelfHostRelayFreeGBMonth", "SelfHostRelayThrottleKbps")
	for _, repo := range []string{"cloud", "apps", "product"} {
		for path, data := range gen(t, doc, repo) {
			for _, n := range names {
				if repo == "cloud" && path == goBrand && slices.Contains(cloudNames, n) {
					continue
				}
				if strings.Contains(string(data), n) {
					t.Errorf("%s/%s mentions %s", repo, path, n)
				}
			}
		}
	}
}

// rejectRelayHosts runs gen for the repos that carry the second relay and requires
// one "gen: " line that names want, and nothing written to -out.
func rejectRelayHosts(t *testing.T, doc []byte, want ...string) {
	t.Helper()
	for _, repo := range []string{"core", "cloud"} {
		work, out := t.TempDir(), t.TempDir()
		write(t, filepath.Join(work, "product.json"), doc)
		r := run(t, work, nil, "-repo", repo, "-out", out)
		if r.code == 0 {
			t.Errorf("%s: exit 0, want non-zero", repo)
		}
		if !strings.HasPrefix(r.stderr, "gen: ") || strings.Contains(strings.TrimSuffix(r.stderr, "\n"), "\n") {
			t.Errorf("%s: stderr must be one line starting \"gen: \", got %q", repo, r.stderr)
		}
		for _, w := range want {
			if !strings.Contains(r.stderr, w) {
				t.Errorf("%s: stderr %q does not mention %q", repo, strings.TrimSpace(r.stderr), w)
			}
		}
		if n := len(readTree(t, out)); n != 0 {
			t.Errorf("%s: %d file(s) written despite the error", repo, n)
		}
	}
}

func TestM35S10_HostNamedLikeTheSecondRelayWritesNothing(t *testing.T) {
	for _, key := range []string{"api", "push", "docs", "links", "downloads"} {
		for _, host := range []string{"r12", "R12"} {
			t.Run(key+"/"+host, func(t *testing.T) {
				doc := variant(t, func(m map[string]any) {
					hosts := m["hosts"].(map[string]any)
					hosts["relay"], hosts[key] = "r1", host
				})
				rejectRelayHosts(t, doc, "second relay", "hosts."+key)
			})
		}
	}
}

// The second relay adds one character, so a relay host may hold 62 and no more.
func TestM35S10_RelayHostTooLongForTheSecondRelayWritesNothing(t *testing.T) {
	relay := func(n int) []byte {
		return variant(t, func(m map[string]any) {
			m["hosts"].(map[string]any)["relay"] = strings.Repeat("a", n)
		})
	}
	rejectRelayHosts(t, relay(63), "second relay", "63")
	for _, repo := range []string{"core", "cloud"} {
		want := "wss://" + strings.Repeat("a", 62) + "2." + devDomain
		if got := goStrings(t, gen(t, relay(62), repo)[goBrand])["SecondRelayURL"]; got != want {
			t.Errorf("%s: SecondRelayURL = %q, want %q", repo, got, want)
		}
	}
}

// A set domain replaces the development domain in every name built from it (the
// two e-mail addresses are not built from the domain, so they are not looked at).
func TestF05_B_SetDomainReplacesDevDomain(t *testing.T) {
	doc := variant(t, func(m map[string]any) { m["domain"] = "zephyr.test" })
	strs := goStrings(t, gen(t, doc, "core")[goBrand])
	for name := range (coreNames{}).wantStrings() {
		if v, ok := strs[name]; !ok {
			t.Errorf("%s is missing", name)
		} else if strings.Contains(v, devDomain) {
			t.Errorf("%s = %q still holds the development domain", name, v)
		}
	}
}
