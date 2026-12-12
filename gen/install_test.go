package main_test

// Tests for slice S03b (F-05, D-48): the release key field reaches the core constant and both
// installers; the installers and the README are core outputs; -verifier-sums pins the verifier;
// values are quoted for sh and PowerShell. Keys are generated at run time, never committed.

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	installSh  = "install/install.sh"
	installPs1 = "install/install.ps1"
	readme     = "README.md"
)

var pairs = []string{"darwin/amd64", "darwin/arm64", "linux/amd64", "linux/arm64", "windows/amd64", "windows/arm64"}

// throwawayKey is a fresh Ed25519 public key in the product.json form.
func throwawayKey(t *testing.T) string {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(pub)
}

func verifierFile(cli, pair string) string {
	goos, arch, _ := strings.Cut(pair, "/")
	n := cli + "-verify_" + goos + "_" + arch
	if goos == "windows" {
		n += ".exe"
	}
	return n
}

// sumsFor is a valid -verifier-sums file: hash(pair) for each of the six verifiers.
func sumsFor(cli string, hash func(pair string) string) []byte {
	var b strings.Builder
	for _, p := range pairs {
		b.WriteString(hash(p) + "  " + verifierFile(cli, p) + "\n")
	}
	return []byte(b.String())
}

// genCoreSums runs gen -repo core with -verifier-sums and returns the exit result and the files written.
func genCoreSums(t *testing.T, doc, sums []byte, repo string) (result, map[string][]byte) {
	t.Helper()
	work, out := t.TempDir(), t.TempDir()
	write(t, filepath.Join(work, "product.json"), doc)
	write(t, filepath.Join(work, "sums"), sums)
	r := run(t, work, nil, "-repo", repo, "-out", out, "-verifier-sums", filepath.Join(work, "sums"))
	return r, readTree(t, out)
}

func withKey(t *testing.T, key string) []byte {
	t.Helper()
	return variant(t, func(m map[string]any) { m["release_public_key"] = key })
}

func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func psQuote(s string) string {
	for _, q := range []string{"'", "‘", "’", "‚", "‛"} {
		s = strings.ReplaceAll(s, q, q+q)
	}
	return "'" + s + "'"
}

func TestF05_S03b_ReleaseKeyEmptyInDevelopmentBuild(t *testing.T) {
	files := gen(t, committed(t), "core")
	if got, ok := goStrings(t, files[goBrand])["ReleasePublicKey"]; !ok || got != "" {
		t.Errorf("ReleasePublicKey = %q (present %v), want the empty development value", got, ok)
	}
	if !strings.Contains(string(files[installSh]), "\nrelease_key=''\n") {
		t.Error("install.sh: want an empty release_key")
	}
	if !strings.Contains(string(files[installPs1]), "\n    $releaseKey = ''\n") {
		t.Error("install.ps1: want an empty $releaseKey")
	}
}

func TestF05_S03b_ReleaseKeyReachesConstantAndInstallers(t *testing.T) {
	key := throwawayKey(t)
	files := gen(t, withKey(t, key), "core")
	src := files[goBrand]
	if got := goStrings(t, src)["ReleasePublicKey"]; got != key {
		t.Errorf("ReleasePublicKey = %q, want the product.json key", got)
	}
	compileGo(t, src)
	if !strings.Contains(string(files[installSh]), "\nrelease_key="+shQuote(key)+"\n") {
		t.Error("install.sh does not embed the key")
	}
	if !strings.Contains(string(files[installPs1]), "\n    $releaseKey = "+psQuote(key)+"\n") {
		t.Error("install.ps1 does not embed the key")
	}
	for _, repo := range []string{"cloud", "apps", "product"} {
		for path, data := range gen(t, withKey(t, key), repo) {
			if strings.Contains(string(data), key) || strings.Contains(string(data), "ReleasePublicKey") {
				t.Errorf("%s/%s carries the release key; it is core only", repo, path)
			}
		}
	}
}

// The README one-liners fetch the installers of the latest release over HTTPS, built from the
// product's org and slug.
func TestF05_S03b_ReadmeOneLiners(t *testing.T) {
	doc := variant(t, func(m map[string]any) {
		m["slug"] = "my-app"
		ids(m)["github_org"] = "my-org"
	})
	files := gen(t, doc, "core")
	latest := "https://github.com/my-org/my-app/releases/latest/download/"
	md := string(files[readme])
	for _, want := range []string{
		"curl --proto '=https' --tlsv1.2 -fsSL " + latest + "install.sh | sh\n",
		"irm " + latest + "install.ps1 | iex\n",
		"`my-app status`",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("README.md lacks %q", want)
		}
	}
	sh, ps := string(files[installSh]), string(files[installPs1])
	for _, want := range []string{
		"\napi_url='https://api.github.com/repos/my-org/my-app/releases/latest'\n",
		"\ndownload_url='https://github.com/my-org/my-app/releases/download'\n",
		"\ncli='my-app'\n", "\ndaemon='my-appd'\n",
	} {
		if !strings.Contains(sh, want) {
			t.Errorf("install.sh lacks %q", want)
		}
	}
	for _, want := range []string{
		"$apiUrl = 'https://api.github.com/repos/my-org/my-app/releases/latest'\n",
		"$downloadUrl = 'https://github.com/my-org/my-app/releases/download'\n",
		"$cli = 'my-app'\n",
	} {
		if !strings.Contains(ps, want) {
			t.Errorf("install.ps1 lacks %q", want)
		}
	}
}

func TestF05_S03b_VerifierSumsPinBothInstallers(t *testing.T) {
	cli := committedProduct(t).Slug
	hash := func(p string) string { return fmt.Sprintf("%064x", slices.Index(pairs, p)+1) }
	r, files := genCoreSums(t, committed(t), sumsFor(cli, hash), "core")
	if r.code != 0 {
		t.Fatalf("gen exited %d: %s", r.code, r.stderr)
	}
	sh, ps := string(files[installSh]), string(files[installPs1])
	for _, p := range pairs[:4] {
		if want := "\t" + p + ") printf '%s' '" + hash(p) + "' ;;\n"; !strings.Contains(sh, want) {
			t.Errorf("install.sh lacks the pin line %q", want)
		}
	}
	for _, p := range pairs[4:] {
		_, arch, _ := strings.Cut(p, "/")
		if want := "'" + arch + "' = '" + hash(p) + "'\n"; !strings.Contains(ps, want) {
			t.Errorf("install.ps1 lacks the pin line %q", want)
		}
	}
	// Without the flag every pin is empty.
	for _, p := range pairs[:4] {
		if want := "\t" + p + ") printf '%s' '' ;;\n"; !strings.Contains(string(gen(t, committed(t), "core")[installSh]), want) {
			t.Errorf("development install.sh: want an empty pin for %s", p)
		}
	}
}

func TestF05_S03b_VerifierSumsRejectedFailsClosed(t *testing.T) {
	cli := committedProduct(t).Slug
	good := func(string) string { return strings.Repeat("a", 64) }
	valid := string(sumsFor(cli, good))
	lines := strings.Split(strings.TrimSuffix(valid, "\n"), "\n")
	cases := []struct {
		name, sums, repo, mention string
	}{
		{"upper-case hex", strings.Replace(valid, strings.Repeat("a", 64), strings.Repeat("A", 64), 1), "core", "sums:1"},
		{"short hash", strings.Replace(valid, strings.Repeat("a", 64), strings.Repeat("a", 63), 1), "core", "sums:1"},
		{"one space", strings.Replace(valid, "  ", " ", 1), "core", "sums:1"},
		{"unknown name", valid + strings.Repeat("b", 64) + "  other\n", "core", "other"},
		{"duplicate", valid + lines[0] + "\n", "core", "twice"},
		{"missing pair", strings.Join(lines[1:], "\n") + "\n", "core", verifierFile(cli, pairs[0])},
		{"empty file", "", "core", "sums"},
		{"not core", valid, "cloud", "-verifier-sums"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r, files := genCoreSums(t, committed(t), []byte(c.sums), c.repo)
			if r.code == 0 {
				t.Fatal("exit 0, want non-zero")
			}
			if !strings.HasPrefix(r.stderr, "gen: ") || !strings.Contains(r.stderr, c.mention) {
				t.Errorf("stderr %q: want a gen: line mentioning %q", strings.TrimSpace(r.stderr), c.mention)
			}
			if len(files) != 0 {
				t.Errorf("%d file(s) written despite the error", len(files))
			}
		})
	}
}

// Hostile but printable values stay data in both scripts.
func TestF05_S03b_InstallerQuoting(t *testing.T) {
	name := "A'b\"c$(touch pwned)`touch pwned2`’; rm x \\"
	files := gen(t, variant(t, func(m map[string]any) { m["name"] = name }), "core")
	if !strings.Contains(string(files[installSh]), "\nname="+shQuote(name)+"\n") {
		t.Errorf("install.sh: name not single-quoted as %s", shQuote(name))
	}
	if !strings.Contains(string(files[installPs1]), "\n    $name = "+psQuote(name)+"\n") {
		t.Errorf("install.ps1: name not single-quoted as %s", psQuote(name))
	}
	shSyntax(t, files[installSh])
}

// shSyntax runs sh -n on the script, and shellcheck when it is installed.
func shSyntax(t *testing.T, script []byte) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "install.sh")
	write(t, path, script)
	if out, err := exec.Command("sh", "-n", path).CombinedOutput(); err != nil {
		t.Errorf("sh -n: %v\n%s", err, out)
	}
	if sc, err := exec.LookPath("shellcheck"); err == nil {
		if out, err := exec.Command(sc, "-s", "sh", path).CombinedOutput(); err != nil {
			t.Errorf("shellcheck: %v\n%s", err, out)
		}
	}
}

func TestF05_S03b_ShellInstallerSyntax(t *testing.T) {
	shSyntax(t, gen(t, committed(t), "core")[installSh])
	key := throwawayKey(t)
	r, files := genCoreSums(t, withKey(t, key), sumsFor(committedProduct(t).Slug, func(string) string { return strings.Repeat("c", 64) }), "core")
	if r.code != 0 {
		t.Fatalf("gen: %s", r.stderr)
	}
	shSyntax(t, files[installSh])
}

// PowerShell cannot run here: static checks of the order and the failure text (F-05 AC3).
func TestF05_A3_PowerShellInstallerStatic(t *testing.T) {
	ps := string(gen(t, withKey(t, throwawayKey(t)), "core")[installPs1])
	body := ps[strings.Index(ps, "\n& {\n"):]
	if !strings.HasSuffix(ps, "\n} @args\n") {
		t.Error("the script must be one script block invoked with @args on the last line")
	}
	steps := []string{
		"throw \"$name installer: no release key or no pinned verifier",
		"Invoke-RestMethod -UseBasicParsing -Uri $apiUrl",
		"Invoke-WebRequest -UseBasicParsing",
		"Get-FileHash -Algorithm SHA256 -LiteralPath (Join-Path $work $verifier)",
		"throw 'Signature check failed'",
		"& (Join-Path $work $verifier) -key $releaseKey",
		"if ($LASTEXITCODE -ne 0) {\n            throw 'Signature check failed'",
		"Expand-Archive",
		"& (Join-Path $bin \"$cli.exe\") install @args",
		"Remove-Item -LiteralPath $work -Recurse -Force",
	}
	at := 0
	for _, s := range steps {
		i := strings.Index(body[at:], s)
		if i < 0 {
			t.Fatalf("install.ps1: %q missing or out of order", s)
		}
		at += i + len(s)
	}
	for _, bad := range []string{"Invoke-Expression", "iex", "exit", "http://"} {
		for _, line := range strings.Split(body, "\n") {
			if strings.Contains(line, bad) {
				t.Errorf("install.ps1 code line %q contains %q", line, bad)
			}
		}
	}
}

func TestF05_A3_ShellInstallerFailureText(t *testing.T) {
	sh := string(gen(t, committed(t), "core")[installSh])
	if strings.Count(sh, `fail "Signature check failed"`) != 2 {
		t.Error(`install.sh: want "Signature check failed" for both the verifier pin and the signature`)
	}
	if !strings.HasSuffix(sh, "\nmain \"$@\"\n") {
		t.Error("install.sh must run everything from main on its last line")
	}
}
