package product

import (
	"slices"
	"strings"
)

// Dev returns a deep copy of p in which every nil nullable value is replaced by its
// development value (PLAN A-06 and D-24). Set values are kept as they are and prices
// stay nil. p is not modified.
func (p *Product) Dev() *Product {
	c := *p
	c.Domain = orDev(p.Domain, "example.invalid")
	c.LegalEntity = orDev(p.LegalEntity, "Legal entity not set (development build)")
	c.LegalAddress = orDev(p.LegalAddress, "Legal address not set (development build)")
	c.SupportEmail = orDev(p.SupportEmail, "support@example.invalid")
	c.SecurityEmail = orDev(p.SecurityEmail, "security@example.invalid")
	id, src := &c.Identifiers, p.Identifiers
	id.AppleBundleID = orDev(src.AppleBundleID, "invalid.example."+p.Slug)
	id.AppleTeamID = orDev(src.AppleTeamID, "0000000000")
	// Android application ids cannot contain a hyphen.
	id.AndroidApplicationID = orDev(src.AndroidApplicationID, "invalid.example."+strings.ReplaceAll(p.Slug, "-", "_"))
	id.URLScheme = orDev(src.URLScheme, p.Slug)
	id.GoModule = orDev(src.GoModule, "example.invalid/core")
	id.GitHubOrg = orDev(src.GitHubOrg, "example-invalid")
	id.FirebaseProjectID = orDev(src.FirebaseProjectID, "example-invalid")
	// A release key has no development value: it stays nil, and the outputs built without one refuse
	// to install or update.
	c.ReleasePublicKey = clone(p.ReleasePublicKey)
	c.Plans = slices.Clone(p.Plans)
	for i := range c.Plans {
		c.Plans[i].PriceMonthly = clone(c.Plans[i].PriceMonthly)
		c.Plans[i].PriceYearly = clone(c.Plans[i].PriceYearly)
	}
	c.Regions = slices.Clone(p.Regions)
	return &c
}

func clone[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func orDev(p *string, dev string) *string {
	if p == nil {
		return &dev
	}
	return clone(p)
}
