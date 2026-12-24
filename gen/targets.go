package main

import (
	"fmt"
	"os"
	"regexp"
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
		{"install/install.sh", "install.sh.tmpl"},
		{"install/install.ps1", "install.ps1.tmpl"},
		{"README.md", "readme.md.tmpl"},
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

// coreConst is one Go constant of the core brand_gen.go; sharedConsts are in the cloud's too. Value
// is a string or an int.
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

// view is the one value every template receives. Plans, regions, CloudConsts and IdleStopMinutes are
// filled for the cloud repo only: core and apps outputs never depend on them.
type view struct {
	Year                                            int
	Name, Tagline, LegalEntity, LegalAddress        string
	Support, BundleID, TeamID, AndroidID, URLScheme string
	Consts                                          []constant
	Cloud                                           bool
	CoreConsts                                      []coreConst
	Currency, PriceNotSet                           string
	CloudConsts                                     []coreConst
	IdleStopMinutes                                 int
	Plans                                           []plan
	Regions                                         []region
	Install                                         install
	hosts                                           product.Hosts
}

// secondRelayHost is the host name of the second default relay, below the domain.
func secondRelayHost(h product.Hosts) string { return h.Relay + "2" }

// CheckRelayHosts is called by brand.go.tmpl and renders as nothing. Its error fails the rendering,
// and gen renders every output before it writes the first. It refuses a second relay host that is
// another entry of hosts (DNS ignores case) or that is too long for a DNS label.
func (v view) CheckRelayHosts() (string, error) {
	h := v.hosts
	second := secondRelayHost(h)
	for _, other := range []struct{ key, host string }{
		{"api", h.API}, {"push", h.Push}, {"docs", h.Docs}, {"links", h.Links}, {"downloads", h.Downloads},
	} {
		if strings.EqualFold(second, other.host) {
			return "", fmt.Errorf(`product.json: the second relay host (hosts.relay with "2" added) is the same as hosts.%s`, other.key)
		}
	}
	if len(second) > 63 {
		return "", fmt.Errorf(`product.json: the second relay host (hosts.relay with "2" added) is longer than 63 characters`)
	}
	return "", nil
}

// install is what the core installers and README need. Key is empty in development builds and
// a pin is empty unless gen ran with -verifier-sums: the installers then refuse to run.
type install struct {
	Name, Tagline, CLI, Daemon     string
	APIURL, DownloadURL, LatestURL string
	Key                            string
	Pins                           map[string]string // "<os>/<arch>" -> SHA-256 hex of the verifier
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
		hosts:        p.Hosts,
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
		repoURL := "https://github.com/" + *id.GitHubOrg + "/" + slug
		v.Install = install{
			Name: name, Tagline: p.Tagline, CLI: slug, Daemon: slug + "d",
			APIURL:      "https://api.github.com/repos/" + *id.GitHubOrg + "/" + slug + "/releases/latest",
			DownloadURL: repoURL + "/releases/download",
			LatestURL:   repoURL + "/releases/latest/download",
			Key:         releaseKey(p),
			Pins:        map[string]string{},
		}
	}
	if repo == "cloud" {
		v.Cloud = true
		v.Currency = p.Currency
		v.PriceNotSet = "Price not set"
		first, second, freeGB := sharedConsts(p)
		v.CloudConsts = []coreConst{first, second, freeGB}
		v.IdleStopMinutes = p.IdleStopMin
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

// sharedConsts are the constants that the core and the cloud both get: the two default relays and
// the free traffic of a self-hosted relay. p is after Dev.
func sharedConsts(p *product.Product) (first, second, freeGB coreConst) {
	domain := *p.Domain
	first = coreConst{"DefaultRelayURL", "is the first relay used when none is configured.", "wss://" + p.Hosts.Relay + "." + domain}
	second = coreConst{"SecondRelayURL", "is the second relay used when none is configured.", "wss://" + secondRelayHost(p.Hosts) + "." + domain}
	freeGB = coreConst{"SelfHostRelayFreeGBMonth", "is the monthly traffic a self-hosted relay serves unthrottled, in GB.", p.SelfHostRelay.FreeGBMonth}
	return first, second, freeGB
}

// coreConsts are the names the core registers with the operating system, its default endpoints and
// the self-hosted relay allowance, all derived from product.json fields. p is after Dev.
func coreConsts(p *product.Product) []coreConst {
	slug, domain, org := p.Slug, *p.Domain, *p.Identifiers.GitHubOrg
	first, second, freeGB := sharedConsts(p)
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
		first,
		second,
		{"PushGatewayURL", "is the push gateway.", "https://" + p.Hosts.Push + "." + domain},
		{"ReleaseAPIURL", "is the GitHub API URL of the latest release of the core repo.", "https://api.github.com/repos/" + org + "/" + slug + "/releases/latest"},
		{"ReleaseDownloadURL", "is the base URL of the release downloads: append /<tag>/<file>.", "https://github.com/" + org + "/" + slug + "/releases/download"},
		{"ReleasePublicKey", "is the Base64 Ed25519 key that verifies a release's signed SHA256SUMS; empty when product.json has none, and then nothing installs or updates.", releaseKey(p)},
		freeGB,
		{"SelfHostRelayThrottleKbps", "is the speed limit of a self-hosted relay past that traffic, in kbit/s.", p.SelfHostRelay.ThrottleKbps},
	}
}

// releaseKey is the release public key, or "" when product.json has none (development builds).
func releaseKey(p *product.Product) string {
	if p.ReleasePublicKey == nil {
		return ""
	}
	return *p.ReleasePublicKey
}

// verifierPairs are the OS and architecture pairs a release ships the static verifier for.
var verifierPairs = []string{"darwin/amd64", "darwin/arm64", "linux/amd64", "linux/arm64", "windows/amd64", "windows/arm64"}

// verifierName is the release file name of the verifier for pair: <cli>-verify_<os>_<arch>, plus
// .exe on Windows.
func verifierName(cli, pair string) string {
	goos, arch, _ := strings.Cut(pair, "/")
	n := cli + "-verify_" + goos + "_" + arch
	if goos == "windows" {
		n += ".exe"
	}
	return n
}

var sumLine = regexp.MustCompile(`^([0-9a-f]{64})  (\S+)$`)

// readPins reads a sha256sum-style file, "<64 lowercase hex>  <file name>" per line, that must list
// the verifier of every pair in verifierPairs exactly once and nothing else. It fails closed.
func readPins(path, cli string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	byName := map[string]string{}
	for _, pair := range verifierPairs {
		byName[verifierName(cli, pair)] = pair
	}
	pins := map[string]string{}
	for i, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		m := sumLine.FindStringSubmatch(line)
		if m == nil {
			return nil, fmt.Errorf("%s:%d: want \"<64 lowercase hex>  <file name>\"", path, i+1)
		}
		pair, ok := byName[m[2]]
		if !ok {
			return nil, fmt.Errorf("%s:%d: %q is not a verifier file name", path, i+1, m[2])
		}
		if _, dup := pins[pair]; dup {
			return nil, fmt.Errorf("%s:%d: %q is listed twice", path, i+1, m[2])
		}
		pins[pair] = m[1]
	}
	for _, pair := range verifierPairs {
		if pins[pair] == "" {
			return nil, fmt.Errorf("%s: no SHA-256 for %s", path, verifierName(cli, pair))
		}
	}
	return pins, nil
}
