package product

// Tests for slice P2 (F-01 Behavior: "Development builds substitute example.invalid
// values", PLAN A-06). Reuses validDoc and mutate from product_test.go.
//
// Interface the builder must provide in internal/product (replace dev.go, the stub):
//
//	func (p *Product) Dev() *Product
//
// Dev is pure: no clock, no environment, no I/O. It returns a deep copy of p in
// which every nullable value that is nil is replaced by its development value, and
// every non-nil value is left exactly as it is. p itself is never modified, and
// the copy shares no slice or pointer with p.
//
// Development values (A-06, plus the judgment calls the plan leaves open):
//
//	domain                          example.invalid
//	support_email                   support@example.invalid        (fixed, not built from domain)
//	security_email                  security@example.invalid
//	identifiers.apple_bundle_id     invalid.example.<slug>
//	identifiers.android_application_id
//	                                invalid.example.<slug with every '-' turned into '_'>
//	                                (judgment: Android application ids forbid '-', so A-06
//	                                read literally would not build at M2; the apple id keeps the slug as is)
//	identifiers.apple_team_id       0000000000
//	legal_entity                    Legal entity not set (development build)   (D-24)
//	legal_address                   Legal address not set (development build)  (judgment)
//	identifiers.url_scheme          the slug                                   (judgment)
//	identifiers.go_module           example.invalid/core                       (judgment: D-20 dev core module path)
//	identifiers.github_org          example-invalid                            (judgment: GitHub allows no dots)
//	identifiers.firebase_project_id example-invalid                            (judgment)
//	plans[].price_monthly/_yearly   stay nil (outputs print "Price not set")

import (
	"reflect"
	"testing"
)

func devParse(t *testing.T, data []byte) *Product {
	t.Helper()
	p, err := Parse(data)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return p
}

func wantStr(t *testing.T, field string, got *string, want string) {
	t.Helper()
	if got == nil {
		t.Errorf("%s = nil, want %q", field, want)
	} else if *got != want {
		t.Errorf("%s = %q, want %q", field, *got, want)
	}
}

// setAll fills every nullable field, including both prices of both plans.
func setAll(m map[string]any) {
	m["domain"] = "zephyr.test"
	m["legal_entity"] = "Zephyr Labs GmbH"
	m["legal_address"] = "1 Main Street, Berlin"
	m["support_email"] = "help@zephyr.test"
	m["security_email"] = "sec@zephyr.test"
	id := m["identifiers"].(map[string]any)
	id["apple_bundle_id"] = "test.zephyr.app"
	id["apple_team_id"] = "ABCDE12345"
	id["android_application_id"] = "test.zephyr.android"
	id["url_scheme"] = "zephyrlink"
	id["go_module"] = "example.test/zephyr"
	id["github_org"] = "zephyr-labs"
	id["firebase_project_id"] = "zephyr-proj"
	for i, pl := range m["plans"].([]any) {
		pl.(map[string]any)["price_monthly"] = float64(10 * (i + 1))
		pl.(map[string]any)["price_yearly"] = float64(100*(i+1)) + 0.5
	}
}

func TestF01_P2_Dev_A06_TableValues(t *testing.T) {
	d := devParse(t, []byte(validDoc)).Dev()
	wantStr(t, "domain", d.Domain, "example.invalid")
	wantStr(t, "support_email", d.SupportEmail, "support@example.invalid")
	wantStr(t, "security_email", d.SecurityEmail, "security@example.invalid")
	wantStr(t, "apple_bundle_id", d.Identifiers.AppleBundleID, "invalid.example.example")
	wantStr(t, "android_application_id", d.Identifiers.AndroidApplicationID, "invalid.example.example")
	wantStr(t, "apple_team_id", d.Identifiers.AppleTeamID, "0000000000")
	wantStr(t, "legal_entity", d.LegalEntity, "Legal entity not set (development build)")
}

func TestF01_P2_Dev_JudgmentValuesForTheOtherNulls(t *testing.T) {
	d := devParse(t, []byte(validDoc)).Dev()
	wantStr(t, "legal_address", d.LegalAddress, "Legal address not set (development build)")
	wantStr(t, "go_module", d.Identifiers.GoModule, "example.invalid/core")
	wantStr(t, "github_org", d.Identifiers.GitHubOrg, "example-invalid")
	wantStr(t, "firebase_project_id", d.Identifiers.FirebaseProjectID, "example-invalid")
}

func TestF01_P2_Dev_NullURLSchemeFallsBackToSlug(t *testing.T) {
	doc := mutate(t, validDoc, func(m map[string]any) {
		m["slug"] = "null-scheme"
		m["identifiers"].(map[string]any)["url_scheme"] = nil
	})
	d := devParse(t, doc).Dev()
	wantStr(t, "url_scheme", d.Identifiers.URLScheme, "null-scheme")
}

func TestF01_P2_Dev_PricesStayNull(t *testing.T) {
	d := devParse(t, []byte(validDoc)).Dev()
	if len(d.Plans) != 2 {
		t.Fatalf("Dev kept %d plans, want 2", len(d.Plans))
	}
	for i, pl := range d.Plans {
		if pl.PriceMonthly != nil || pl.PriceYearly != nil {
			t.Errorf("plans[%d] prices = %v / %v, want both nil", i, pl.PriceMonthly, pl.PriceYearly)
		}
	}
}

func TestF01_P2_Dev_SlugWithHyphen_AndroidIDHasNone(t *testing.T) {
	doc := mutate(t, validDoc, func(m map[string]any) { m["slug"] = "my-app" })
	d := devParse(t, doc).Dev()
	wantStr(t, "apple_bundle_id", d.Identifiers.AppleBundleID, "invalid.example.my-app")
	wantStr(t, "android_application_id", d.Identifiers.AndroidApplicationID, "invalid.example.my_app")
}

func TestF01_P2_Dev_SetValuesPassThroughUntouched(t *testing.T) {
	p := devParse(t, mutate(t, validDoc, setAll))
	if d := p.Dev(); !reflect.DeepEqual(d, p) {
		t.Errorf("Dev changed a product with no nulls:\n got %+v\nwant %+v", d, p)
	}
	// A price of 0 is a value, not a null.
	p = devParse(t, mutate(t, validDoc, func(m map[string]any) {
		m["plans"].([]any)[0].(map[string]any)["price_monthly"] = 0.0
	}))
	zero := p.Dev().Plans
	if len(zero) == 0 {
		t.Fatal("Dev dropped the plans")
	}
	if pm := zero[0].PriceMonthly; pm == nil || *pm != 0 {
		t.Errorf("plans[0].price_monthly = %v, want 0 kept", pm)
	}
}

func TestF01_P2_Dev_OnlyNullsAreSubstituted(t *testing.T) {
	doc := mutate(t, validDoc, func(m map[string]any) {
		m["domain"] = "zephyr.test"
		m["identifiers"].(map[string]any)["apple_team_id"] = "ABCDE12345"
	})
	d := devParse(t, doc).Dev()
	wantStr(t, "domain", d.Domain, "zephyr.test")
	wantStr(t, "apple_team_id", d.Identifiers.AppleTeamID, "ABCDE12345")
	wantStr(t, "support_email", d.SupportEmail, "support@example.invalid")
	wantStr(t, "legal_entity", d.LegalEntity, "Legal entity not set (development build)")
}

func TestF01_P2_Dev_PureAndLeavesReceiverAlone(t *testing.T) {
	p := devParse(t, []byte(validDoc))
	d1 := p.Dev()
	if !reflect.DeepEqual(p, devParse(t, []byte(validDoc))) {
		t.Fatal("Dev modified its receiver")
	}
	if d1 == p || d1.Domain == nil {
		t.Fatal("Dev must return a filled copy, not the receiver")
	}
	if d2 := p.Dev(); !reflect.DeepEqual(d1, d2) {
		t.Error("two Dev calls on the same product differ")
	}
	// The copy shares nothing with the receiver.
	*d1.Domain = "changed.invalid"
	d1.Plans[0].Name = "changed"
	if p.Domain != nil || p.Plans[0].Name == "changed" {
		t.Error("changing the Dev copy changed the original")
	}
	// Dev of an already-substituted product is a fixed point.
	if d3 := d1.Dev(); !reflect.DeepEqual(d3, d1) {
		t.Error("Dev is not idempotent")
	}
}
