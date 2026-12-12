// Package product parses and checks product.json.
package product

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
)

type Product struct {
	Schema        int           `json:"schema"`
	Name          string        `json:"name"`
	Slug          string        `json:"slug"`
	Tagline       string        `json:"tagline"`
	Domain        *string       `json:"domain"`
	LegalEntity   *string       `json:"legal_entity"`
	LegalAddress  *string       `json:"legal_address"`
	SupportEmail  *string       `json:"support_email"`
	SecurityEmail *string       `json:"security_email"`
	Identifiers   Identifiers   `json:"identifiers"`
	Hosts         Hosts         `json:"hosts"`
	Currency      string        `json:"currency"`
	Plans         []Plan        `json:"plans"`
	Regions       []Region      `json:"regions"`
	SelfHostRelay SelfHostRelay `json:"self_host_relay"`
	IdleStopMin   int           `json:"idle_stop_minutes"`
	// ReleasePublicKey is the standard Base64 (padded) of the raw 32-byte Ed25519 public key that
	// verifies release signatures (D-48). It is top level, not an identifier, so publishing does
	// not lock it and the key can rotate.
	ReleasePublicKey *string `json:"release_public_key"`
}

type Identifiers struct {
	AppleBundleID        *string `json:"apple_bundle_id"`
	AppleTeamID          *string `json:"apple_team_id"`
	AndroidApplicationID *string `json:"android_application_id"`
	URLScheme            *string `json:"url_scheme"`
	GoModule             *string `json:"go_module"`
	GitHubOrg            *string `json:"github_org"`
	FirebaseProjectID    *string `json:"firebase_project_id"`
	Published            bool    `json:"published"`
}

type Hosts struct {
	API       string `json:"api"`
	Relay     string `json:"relay"`
	Push      string `json:"push"`
	Docs      string `json:"docs"`
	Links     string `json:"links"`
	Downloads string `json:"downloads"`
}

type Plan struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	CPUKind      string   `json:"cpu_kind"`
	CPUs         int      `json:"cpus"`
	MemoryMB     int      `json:"memory_mb"`
	VolumeGB     int      `json:"volume_gb"`
	RelayGBMonth int      `json:"relay_gb_month"`
	PriceMonthly *float64 `json:"price_monthly"`
	PriceYearly  *float64 `json:"price_yearly"`
}

type Region struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type SelfHostRelay struct {
	FreeGBMonth  int `json:"free_gb_month"`
	ThrottleKbps int `json:"throttle_kbps"`
}

// Snapshot returns the identifiers that are locked once published, keyed as in
// product.json. Published itself is not one of them.
func (i Identifiers) Snapshot() map[string]*string {
	return map[string]*string{
		"apple_bundle_id":        i.AppleBundleID,
		"apple_team_id":          i.AppleTeamID,
		"android_application_id": i.AndroidApplicationID,
		"url_scheme":             i.URLScheme,
		"go_module":              i.GoModule,
		"github_org":             i.GitHubOrg,
		"firebase_project_id":    i.FirebaseProjectID,
	}
}

var slugRE = regexp.MustCompile(`^[a-z][a-z0-9-]{1,30}$`)

// Parse decodes product.json strictly: unknown fields and trailing data are errors.
func Parse(data []byte) (*Product, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var p Product
	if err := dec.Decode(&p); err != nil {
		return nil, err
	}
	if err := endOfInput(dec); err != nil {
		return nil, err
	}
	if !slugRE.MatchString(p.Slug) {
		return nil, fmt.Errorf("slug %q must match %s", p.Slug, slugRE)
	}
	if k := p.ReleasePublicKey; k != nil {
		raw, err := base64.StdEncoding.DecodeString(*k)
		if err != nil || len(raw) != ed25519.PublicKeySize || base64.StdEncoding.EncodeToString(raw) != *k {
			return nil, fmt.Errorf("release_public_key must be the padded standard Base64 of a %d-byte Ed25519 public key", ed25519.PublicKeySize)
		}
	}
	seen := map[string]bool{}
	for _, pl := range p.Plans {
		if seen[pl.ID] {
			return nil, fmt.Errorf("plans: duplicate id %q", pl.ID)
		}
		seen[pl.ID] = true
	}
	seen = map[string]bool{}
	for _, r := range p.Regions {
		if seen[r.ID] {
			return nil, fmt.Errorf("regions: duplicate id %q", r.ID)
		}
		seen[r.ID] = true
	}
	return &p, nil
}

// Nulls returns the dotted path of every JSON null in data, in document order.
func Nulls(data []byte) ([]string, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	var out []string
	if err := walk(dec, "", &out); err != nil {
		return nil, err
	}
	if err := endOfInput(dec); err != nil {
		return nil, err
	}
	return out, nil
}

func walk(dec *json.Decoder, path string, out *[]string) error {
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	d, ok := tok.(json.Delim)
	if !ok {
		if tok == nil {
			*out = append(*out, path)
		}
		return nil
	}
	for i := 0; dec.More(); i++ {
		child := fmt.Sprintf("%s[%d]", path, i)
		if d == '{' {
			k, err := dec.Token()
			if err != nil {
				return err
			}
			child = k.(string)
			if path != "" {
				child = path + "." + child
			}
		}
		if err := walk(dec, child, out); err != nil {
			return err
		}
	}
	_, err = dec.Token() // closing delimiter
	return err
}

// endOfInput fails unless only whitespace follows the value just decoded.
func endOfInput(dec *json.Decoder) error {
	if _, err := dec.Token(); err != io.EOF {
		return fmt.Errorf("unexpected data after the JSON value")
	}
	return nil
}
