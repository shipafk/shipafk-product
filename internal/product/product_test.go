package product

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// validDoc has the shape of the committed file: some values null, published false.
const validDoc = `{
  "schema": 1,
  "name": "Example",
  "slug": "example",
  "tagline": "A tagline",
  "domain": null,
  "legal_entity": null,
  "legal_address": null,
  "support_email": null,
  "security_email": null,
  "identifiers": {
    "apple_bundle_id": null, "apple_team_id": null, "android_application_id": null,
    "url_scheme": "example", "go_module": null, "github_org": null, "firebase_project_id": null,
    "published": false
  },
  "hosts": {"api": "api", "relay": "relay", "push": "push", "docs": "docs", "links": "go", "downloads": "downloads"},
  "currency": "USD",
  "plans": [
    {"id": "solo", "name": "Solo", "cpu_kind": "shared", "cpus": 2, "memory_mb": 4096, "volume_gb": 20,
     "relay_gb_month": 50, "price_monthly": null, "price_yearly": null},
    {"id": "pro", "name": "Pro", "cpu_kind": "shared", "cpus": 4, "memory_mb": 8192, "volume_gb": 50,
     "relay_gb_month": 150, "price_monthly": null, "price_yearly": null}
  ],
  "regions": [
    {"id": "iad", "label": "US East"}, {"id": "fra", "label": "Europe (Frankfurt)"}, {"id": "sin", "label": "Asia (Singapore)"}
  ],
  "self_host_relay": {"free_gb_month": 5, "throttle_kbps": 256},
  "idle_stop_minutes": 15
}`

// mutate decodes doc, applies f, and re-encodes it.
func mutate(t *testing.T, doc string, f func(m map[string]any)) []byte {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(doc), &m); err != nil {
		t.Fatalf("fixture is not valid JSON: %v", err)
	}
	f(m)
	out, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("re-encode: %v", err)
	}
	return out
}

func TestF01_E2_Slug_Table(t *testing.T) {
	cases := []struct {
		name string
		slug string
		ok   bool
	}{
		{"one char", "a", false},
		{"leading digit", "1ab", false},
		{"uppercase", "Ab", false},
		{"32 chars", "a" + strings.Repeat("b", 31), false},
		{"empty", "", false},
		{"underscore", "a_b", false},
		{"space", "a b", false},
		{"typical", "ok-slug", true},
		{"two chars lower boundary", "ab", true},
		{"31 chars upper boundary", "a" + strings.Repeat("b", 30), true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			doc := mutate(t, validDoc, func(m map[string]any) { m["slug"] = c.slug })
			_, err := Parse(doc)
			if c.ok {
				if err != nil {
					t.Fatalf("slug %q must be accepted, got error: %v", c.slug, err)
				}
				return
			}
			if err == nil {
				t.Fatalf("slug %q must be rejected", c.slug)
			}
			if !strings.Contains(err.Error(), "slug") {
				t.Errorf("error must name the slug field, got: %v", err)
			}
			if c.slug != "" && !strings.Contains(err.Error(), c.slug) {
				t.Errorf("error must name the offending value %q, got: %v", c.slug, err)
			}
		})
	}
}

func TestF01_E2_Parse_ValidFileAccepted(t *testing.T) {
	for name, doc := range map[string]string{
		"as is":                validDoc,
		"trailing newline":     validDoc + "\n",
		"trailing whitespace":  validDoc + " \r\n\t\n",
		"published true":       string(mutate(t, validDoc, func(m map[string]any) { m["identifiers"].(map[string]any)["published"] = true })),
		"every null filled in": string(mutate(t, validDoc, func(m map[string]any) { m["domain"] = "example.invalid" })),
	} {
		t.Run(name, func(t *testing.T) {
			p, err := Parse([]byte(doc))
			if err != nil {
				t.Fatalf("valid file rejected: %v", err)
			}
			if p == nil {
				t.Fatal("Parse returned a nil Product without an error")
			}
		})
	}
}

func TestF01_E2_Parse_UnknownFieldRejected(t *testing.T) {
	cases := map[string]func(m map[string]any){
		"top level":   func(m map[string]any) { m["bogus_field"] = 1 },
		"identifiers": func(m map[string]any) { m["identifiers"].(map[string]any)["bogus_field"] = "x" },
		"plan":        func(m map[string]any) { m["plans"].([]any)[0].(map[string]any)["bogus_field"] = true },
		"region":      func(m map[string]any) { m["regions"].([]any)[1].(map[string]any)["bogus_field"] = true },
	}
	for name, f := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Parse(mutate(t, validDoc, f))
			if err == nil {
				t.Fatal("unknown field must be rejected")
			}
			if !strings.Contains(err.Error(), "bogus_field") {
				t.Errorf("error must name the unknown field, got: %v", err)
			}
		})
	}
}

func TestF01_E2_Parse_DuplicateIDsRejected(t *testing.T) {
	t.Run("plan", func(t *testing.T) {
		doc := mutate(t, validDoc, func(m map[string]any) {
			m["plans"].([]any)[1].(map[string]any)["id"] = "solo"
		})
		_, err := Parse(doc)
		if err == nil {
			t.Fatal("duplicate plan id must be rejected")
		}
		if !strings.Contains(err.Error(), "solo") {
			t.Errorf("error must name the duplicate id, got: %v", err)
		}
	})
	t.Run("region", func(t *testing.T) {
		doc := mutate(t, validDoc, func(m map[string]any) {
			m["regions"].([]any)[2].(map[string]any)["id"] = "iad"
		})
		_, err := Parse(doc)
		if err == nil {
			t.Fatal("duplicate region id must be rejected")
		}
		if !strings.Contains(err.Error(), "iad") {
			t.Errorf("error must name the duplicate id, got: %v", err)
		}
	})
}

func TestF01_E2_Parse_TrailingDataRejected(t *testing.T) {
	for name, tail := range map[string]string{
		"second object": "\n{}",
		"garbage":       " garbage",
		"second copy":   validDoc,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse([]byte(validDoc + tail)); err == nil {
				t.Fatal("data after the JSON value must be rejected")
			}
		})
	}
}

func TestF01_E2_Parse_InvalidJSONRejected(t *testing.T) {
	for name, doc := range map[string]string{
		"empty":     "",
		"truncated": validDoc[:len(validDoc)/2],
		"not json":  "slug: example",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse([]byte(doc)); err == nil {
				t.Fatal("invalid JSON must be rejected")
			}
		})
	}
}

func TestF01_A3_Nulls_SpecShape(t *testing.T) {
	got, err := Nulls([]byte(validDoc))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"domain", "legal_entity", "legal_address", "support_email", "security_email",
		"identifiers.apple_bundle_id", "identifiers.apple_team_id", "identifiers.android_application_id",
		"identifiers.go_module", "identifiers.github_org", "identifiers.firebase_project_id",
		"plans[0].price_monthly", "plans[0].price_yearly", "plans[1].price_monthly", "plans[1].price_yearly",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("null paths\n got: %q\nwant: %q", got, want)
	}
}

func TestF01_A3_Nulls_DocumentOrderAndArrays(t *testing.T) {
	// Keys are deliberately not alphabetical: the result must follow the document, not a sort.
	doc := `{"zeta": null, "alpha": {"y": null, "x": [null, {"k": null, "j": 1}, 3, {"n": {"deep": null}}]}, "tags": ["a", null], "m": null, "set": "x"}`
	got, err := Nulls([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"zeta", "alpha.y", "alpha.x[0]", "alpha.x[1].k", "alpha.x[3].n.deep", "tags[1]", "m"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("null paths\n got: %q\nwant: %q", got, want)
	}
}

func TestF01_A3_Nulls_NoneIsEmpty(t *testing.T) {
	got, err := Nulls([]byte(`{"a": 1, "b": {"c": "x", "d": [1, 2, {"e": false}]}, "f": ""}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("want no null paths, got %q", got)
	}
}

func TestF01_A3_Nulls_InvalidJSONIsError(t *testing.T) {
	for _, doc := range []string{"", "{", `{"a": nul}`, "not json"} {
		if _, err := Nulls([]byte(doc)); err == nil {
			t.Errorf("Nulls(%q) must return an error", doc)
		}
	}
}

// The committed file lives at the repo root, two levels above this package.
func TestF01_A3_CommittedFile_ParsesWithExpectedIdentity(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "product.json"))
	if err != nil {
		t.Fatalf("committed product.json: %v", err)
	}
	if _, err := Parse(data); err != nil {
		t.Fatalf("committed product.json rejected by Parse: %v", err)
	}
	// Read the expected values independently of the Product type.
	var raw struct {
		Name        string `json:"name"`
		Slug        string `json:"slug"`
		Identifiers struct {
			URLScheme string `json:"url_scheme"`
			Published *bool  `json:"published"`
		} `json:"identifiers"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	if raw.Name != "ShipAFK" {
		t.Errorf("name = %q, want ShipAFK", raw.Name)
	}
	if raw.Slug != "shipafk" {
		t.Errorf("slug = %q, want shipafk", raw.Slug)
	}
	if raw.Identifiers.URLScheme != "shipafk" {
		t.Errorf("identifiers.url_scheme = %q, want shipafk", raw.Identifiers.URLScheme)
	}
	if raw.Identifiers.Published == nil || *raw.Identifiers.Published {
		t.Errorf("identifiers.published must be present and false, got %v", raw.Identifiers.Published)
	}
}
