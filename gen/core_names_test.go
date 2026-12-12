package main_test

// Tests for slice S03 (F-05 names, BRAND-NAMES): extra constants in the core
// internal/brand/brand_gen.go only, every one derived from existing product.json
// fields, so product.json stays the single source and no field is added.
//
// Concept -> value for slug S, domain D (the product value or its dev value), org O
// (github_org or its dev value), hosts.relay R and hosts.push P, after product.Dev():
//
//	SystemdUnit S+".service"              LaunchAgentLabel reverse(D)+"."+S+"d"
//	ScheduledTaskName S+"d"               WindowsServiceName S+"d"
//	CtlPipe, HookPipe `\\.\pipe\`+S+"-ctl", `\\.\pipe\`+S+"-hook"
//	KeychainLabel S+"-master-key"
//	DefaultRelayURL "wss://"+R+"."+D      PushGatewayURL "https://"+P+"."+D
//	ReleaseAPIURL "https://api.github.com/repos/"+O+"/"+S+"/releases/latest"
//	ReleaseDownloadURL "https://github.com/"+O+"/"+S+"/releases/download"
//	SelfHostRelayFreeGBMonth, SelfHostRelayThrottleKbps: self_host_relay as integers
//
// reverse(D) turns the labels of D around: a.b.c becomes c.b.a.

import (
	"go/ast"
	"go/token"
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

// The committed file: null domain and org take their development values, so the
// hosts print example.invalid and the release URLs the development org.
func TestF05_B_CoreNamesFromCommittedProduct(t *testing.T) {
	p := committedProduct(t).Dev()
	checkCoreNames(t, committed(t), coreNames{
		slug: p.Slug, domain: *p.Domain, org: *p.Identifiers.GitHubOrg,
		relayHost: p.Hosts.Relay, pushHost: p.Hosts.Push,
		freeGB: p.SelfHostRelay.FreeGBMonth, throttle: p.SelfHostRelay.ThrottleKbps,
	})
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
	checkCoreNames(t, doc, coreNames{
		slug: "my-app", domain: "my.app.test", org: "my-org",
		relayHost: "r1", pushHost: "gw", freeGB: 7, throttle: 100,
	})
}

// The names are core constants: cloud and apps outputs carry none of them, so
// their pointer bumps stay optional (POINTER-BUMPS).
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
				if strings.Contains(string(data), n) {
					t.Errorf("%s/%s mentions %s", repo, path, n)
				}
			}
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
