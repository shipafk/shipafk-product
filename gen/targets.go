package main

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"example.invalid/product/internal/product"
)

// target is one output file: its slash-separated path under -out and its template.
type target struct{ path, tmpl string }

var targets = map[string][]target{
	"core": {
		{"internal/brand/brand_gen.go", "brand.go.tmpl"},
		{"LICENSE", "license.tmpl"},
		{"CLA.md", "cla.md.tmpl"},
	},
	"cloud": {
		{"internal/brand/brand_gen.go", "brand.go.tmpl"},
		{"web/brand.js", "brand.js.tmpl"},
		{"web/partials/footer.gen.html", "footer.html.tmpl"},
	},
	"apps": {
		{"design/brand.js", "brand.js.tmpl"},
		{"apple/Core/Sources/Core/Brand.generated.swift", "brand.swift.tmpl"},
		{"apple/Brand.xcconfig", "brand.xcconfig.tmpl"},
		{"android/core/src/main/kotlin/core/Brand.generated.kt", "brand.kt.tmpl"},
		{"android/brand.properties", "brand.properties.tmpl"},
		{"store/apple/listing.md", "listing_apple.md.tmpl"},
		{"store/google/listing.md", "listing_google.md.tmpl"},
	},
	"product": {
		{"LICENSE", "license.tmpl"},
	},
}

// constant is one brand string. Swift uses Key as its name.
type constant struct{ Key, GoName, KtName, Value string }

// coreConst is one Go constant emitted into the core brand_gen.go only. Value is a string or an int.
type coreConst struct {
	Name, Doc string
	Value     any
}

type plan struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	CPUKind      string   `json:"cpuKind"`
	CPUs         int      `json:"cpus"`
	MemoryMB     int      `json:"memoryMb"`
	VolumeGB     int      `json:"volumeGb"`
	RelayGBMonth int      `json:"relayGbMonth"`
	PriceMonthly *float64 `json:"priceMonthly"`
	PriceYearly  *float64 `json:"priceYearly"`
}

type region struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// view is the one value every template receives. Plans and regions are filled for
// the cloud repo only: core and apps outputs never depend on them.
type view struct {
	Year                                            int
	Name, Tagline, LegalEntity, LegalAddress        string
	Support, BundleID, TeamID, AndroidID, URLScheme string
	Consts                                          []constant
	Cloud                                           bool
	CoreConsts                                      []coreConst
	Currency, PriceNotSet                           string
	Plans                                           []plan
	Regions                                         []region
}

// newView expects p after Dev, so no pointer is nil.
func newView(p *product.Product, repo string) view {
	slug, name := p.Slug, p.Name
	id := p.Identifiers
	v := view{
		Year:         2026,
		Name:         name,
		Tagline:      p.Tagline,
		LegalEntity:  *p.LegalEntity,
		LegalAddress: *p.LegalAddress,
		Support:      *p.SupportEmail,
		BundleID:     *id.AppleBundleID,
		TeamID:       *id.AppleTeamID,
		AndroidID:    *id.AndroidApplicationID,
		URLScheme:    *id.URLScheme,
		Consts: []constant{
			{"name", "Name", "NAME", name},
			{"slug", "Slug", "SLUG", slug},
			{"tagline", "Tagline", "TAGLINE", p.Tagline},
			{"domain", "Domain", "DOMAIN", *p.Domain},
			{"supportEmail", "SupportEmail", "SUPPORT_EMAIL", *p.SupportEmail},
			{"securityEmail", "SecurityEmail", "SECURITY_EMAIL", *p.SecurityEmail},
			{"daemonBinary", "DaemonBinary", "DAEMON_BINARY", slug + "d"},
			{"cliBinary", "CLIBinary", "CLI_BINARY", slug},
			{"relayBinary", "RelayBinary", "RELAY_BINARY", slug + "-relay"},
			{"controlBinary", "ControlBinary", "CONTROL_BINARY", slug + "-control"},
			{"configDir", "ConfigDir", "CONFIG_DIR", slug},
			{"dataDir", "DataDir", "DATA_DIR", slug},
			{"urlScheme", "URLScheme", "URL_SCHEME", *id.URLScheme},
			{"envPrefix", "EnvPrefix", "ENV_PREFIX", strings.ToUpper(strings.ReplaceAll(slug, "-", "_")) + "_"},
			{"projectFile", "ProjectFile", "PROJECT_FILE", slug + ".json"},
			{"branchPrefix", "BranchPrefix", "BRANCH_PREFIX", slug + "/"},
			{"databaseFile", "DatabaseFile", "DATABASE_FILE", slug + ".db"},
			{"logFile", "LogFile", "LOG_FILE", slug + "d.log"},
			{"prologuePrefix", "ProloguePrefix", "PROLOGUE_PREFIX", slug + "/1"},
			{"approvalStatus", "ApprovalStatus", "APPROVAL_STATUS", "Waiting for approval in " + name},
		},
	}
	if repo == "core" {
		v.CoreConsts = coreConsts(p)
	}
	if repo == "cloud" {
		v.Cloud = true
		v.Currency = p.Currency
		v.PriceNotSet = "Price not set"
		v.Plans = []plan{}
		for _, pl := range p.Plans {
			v.Plans = append(v.Plans, plan(pl))
		}
		v.Regions = []region{}
		for _, r := range p.Regions {
			v.Regions = append(v.Regions, region(r))
		}
	}
	return v
}

// checkXcconfig fails closed: an xcconfig has no escape syntax, so a value it would not read back
// verbatim is an error: "//" starts a comment, "$" expands, a trailing backslash continues the line,
// a trailing ";" is dropped and whitespace at either edge is trimmed. Xcode counts U+200B as
// whitespace, which Go does not, so it is trimmed here as well. Control characters never get here
// (checkText).
func checkXcconfig(v view) error {
	for _, f := range []struct{ key, val string }{
		{"name", v.Name},
		{"identifiers.url_scheme", v.URLScheme},
		{"identifiers.apple_bundle_id", v.BundleID},
		{"identifiers.apple_team_id", v.TeamID},
	} {
		why := ""
		switch s := f.val; {
		case strings.Contains(s, "//"):
			why = `contains "//"`
		case strings.Contains(s, "$"):
			why = `contains "$"`
		case strings.HasSuffix(s, `\`):
			why = "ends with a backslash"
		case strings.HasSuffix(s, ";"):
			why = `ends with ";"`
		case strings.TrimFunc(s, func(r rune) bool { return unicode.IsSpace(r) || r == '​' }) != s:
			why = "starts or ends with whitespace"
		}
		if why != "" {
			return fmt.Errorf("apple/Brand.xcconfig cannot hold %s: the value %s", f.key, why)
		}
	}
	return nil
}

// coreConsts are the names the core registers with the operating system, its default endpoints and
// the self-hosted relay allowance, all derived from product.json fields. p is after Dev.
func coreConsts(p *product.Product) []coreConst {
	slug, domain, org := p.Slug, *p.Domain, *p.Identifiers.GitHubOrg
	labels := strings.Split(domain, ".")
	slices.Reverse(labels)
	pipe := `\\.\pipe\` + slug
	return []coreConst{
		{"SystemdUnit", "is the systemd user unit name.", slug + ".service"},
		{"LaunchAgentLabel", "is the macOS LaunchAgent label: the reversed domain, then the daemon binary.", strings.Join(labels, ".") + "." + slug + "d"},
		{"ScheduledTaskName", "is the Windows logon Scheduled Task name.", slug + "d"},
		{"WindowsServiceName", "is the Windows Service name, for the optional service mode.", slug + "d"},
		{"CtlPipe", "is the Windows named pipe of the control channel; the platform code adds the user.", pipe + "-ctl"},
		{"HookPipe", "is the Windows named pipe of the hook endpoint; the platform code adds the user.", pipe + "-hook"},
		{"KeychainLabel", "is the macOS Keychain item label of the master key.", slug + "-master-key"},
		{"DefaultRelayURL", "is the relay used when none is configured.", "wss://" + p.Hosts.Relay + "." + domain},
		{"PushGatewayURL", "is the push gateway.", "https://" + p.Hosts.Push + "." + domain},
		{"ReleaseAPIURL", "is the GitHub API URL of the latest release of the core repo.", "https://api.github.com/repos/" + org + "/" + slug + "/releases/latest"},
		{"ReleaseDownloadURL", "is the base URL of the release downloads: append /<tag>/<file>.", "https://github.com/" + org + "/" + slug + "/releases/download"},
		{"SelfHostRelayFreeGBMonth", "is the monthly traffic a self-hosted relay serves unthrottled, in GB.", p.SelfHostRelay.FreeGBMonth},
		{"SelfHostRelayThrottleKbps", "is the speed limit of a self-hosted relay past that traffic, in kbit/s.", p.SelfHostRelay.ThrottleKbps},
	}
}
