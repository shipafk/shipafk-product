//go:build (linux || darwin) && (amd64 || arm64)

package main_test

// Behaviour of the generated install.sh on this host (F-05 AC3 ordering, S03b): curl is a PATH
// stub that serves a fake release from a directory; the verifier and the CLI are stub scripts that
// record their arguments. S40 runs the real verifier against a real signature.

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const curlStub = `#!/bin/sh
out= url=
while [ $# -gt 0 ]; do
	case $1 in
	-o) out=$2; shift ;;
	*) url=$1 ;;
	esac
	shift
done
printf '%s\n' "$url" >>"$LOG/curl"
case $url in
*/releases/latest) cp "$SRV/release.json" "$out" ;;
*/releases/download/v1.2.3/*) cp "$SRV/${url##*/}" "$out" ;;
*) exit 22 ;;
esac
`

const (
	goodVerifier  = "#!/bin/sh\nprintf '%s\\n' \"$@\" >\"$LOG/verify-args\"\nexit 0\n"
	badVerifier   = "#!/bin/sh\nprintf '%s\\n' \"$@\" >\"$LOG/verify-args\"\nexit 1\n"
	otherVerifier = "#!/bin/sh\n: >\"$LOG/other-verifier-ran\"\nexit 0\n"
	cliStub       = "#!/bin/sh\nprintf '%s\\n' \"$@\" >\"$LOG/cli-args\"\n"
)

type shRelease struct {
	cli, key, home, log string
	r                   result
}

func sha256Hex(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

func tarGz(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// runShInstaller generates install.sh with key (empty: none) and, when pinned is not empty, the
// verifier pins of -verifier-sums set to its SHA-256; serves served as this host's verifier; runs
// the script with args.
func runShInstaller(t *testing.T, key, pinned, served, tag string, args ...string) shRelease {
	t.Helper()
	p := committedProduct(t)
	cli := p.Slug
	doc := committed(t)
	if key != "" {
		doc = withKey(t, key)
	}
	var files map[string][]byte
	if pinned != "" {
		r, f := genCoreSums(t, doc, sumsFor(cli, func(string) string { return sha256Hex([]byte(pinned)) }), "core")
		if r.code != 0 {
			t.Fatalf("gen: %s", r.stderr)
		}
		files = f
	} else {
		files = gen(t, doc, "core")
	}
	stubs, srv, home, log := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	write(t, filepath.Join(stubs, "curl"), []byte(curlStub))
	if err := os.Chmod(filepath.Join(stubs, "curl"), 0o755); err != nil {
		t.Fatal(err)
	}
	pair := runtime.GOOS + "_" + runtime.GOARCH
	write(t, filepath.Join(srv, "release.json"), []byte(`{"url":"x","tag_name":"`+tag+`","name":"n"}`))
	write(t, filepath.Join(srv, cli+"-verify_"+pair), []byte(served))
	write(t, filepath.Join(srv, "SHA256SUMS"), []byte("sums\n"))
	write(t, filepath.Join(srv, "SHA256SUMS.sig"), []byte("sig\n"))
	write(t, filepath.Join(srv, cli+"_"+pair+".tar.gz"), tarGz(t, map[string]string{cli: cliStub, cli + "d": "daemon\n"}))
	script := filepath.Join(t.TempDir(), "install.sh")
	write(t, script, files[installSh])

	cmd := exec.Command("sh", append([]string{script}, args...)...)
	cmd.Dir = home
	cmd.Env = []string{"PATH=" + stubs + ":/usr/bin:/bin", "HOME=" + home, "LOG=" + log, "SRV=" + srv}
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	err := cmd.Run()
	code := 0
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	if left, _ := filepath.Glob(filepath.Join(home, ".*")); len(left) != 0 {
		t.Errorf("work directory left behind: %v", left)
	}
	return shRelease{cli, key, home, log, result{code, so.String(), se.String()}}
}

func (s shRelease) logged(t *testing.T, name string) (string, bool) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(s.log, name))
	if errors.Is(err, os.ErrNotExist) {
		return "", false
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(b), true
}

func TestF05_A3_ShellInstaller_VerifiedArchiveRunsCliInstall(t *testing.T) {
	key := throwawayKey(t)
	s := runShInstaller(t, key, goodVerifier, goodVerifier, "v1.2.3", "--workspace-root", "/w x")
	if s.r.code != 0 {
		t.Fatalf("exit %d, stderr:\n%s", s.r.code, s.r.stderr)
	}
	pair := runtime.GOOS + "_" + runtime.GOARCH
	if got, _ := s.logged(t, "verify-args"); !strings.HasPrefix(got, "-key\n"+key+"\n-sums\n") ||
		!strings.Contains(got, "/SHA256SUMS\n-sig\n") || !strings.HasSuffix(got, "/"+s.cli+"_"+pair+".tar.gz\n") {
		t.Errorf("verifier arguments:\n%s", got)
	}
	if got, ok := s.logged(t, "cli-args"); got != "install\n--workspace-root\n/w x\n" {
		t.Errorf("cli install arguments %q (ran %v)", got, ok)
	}
	curl, _ := s.logged(t, "curl")
	if !strings.HasPrefix(curl, "https://api.github.com/repos/") || strings.Count(curl, "/releases/download/v1.2.3/") != 4 {
		t.Errorf("downloads:\n%s", curl)
	}
}

func TestF05_A3_ShellInstaller_SignatureRejectedStops(t *testing.T) {
	s := runShInstaller(t, throwawayKey(t), badVerifier, badVerifier, "v1.2.3")
	if s.r.code == 0 || !strings.Contains(s.r.stderr, "Signature check failed\n") {
		t.Fatalf("exit %d, stderr %q: want Signature check failed", s.r.code, s.r.stderr)
	}
	if _, ok := s.logged(t, "cli-args"); ok {
		t.Error("the CLI ran after a failed signature check")
	}
}

func TestF05_A3_ShellInstaller_TamperedVerifierNeverRuns(t *testing.T) {
	s := runShInstaller(t, throwawayKey(t), goodVerifier, otherVerifier, "v1.2.3")
	if s.r.code == 0 || !strings.Contains(s.r.stderr, "Signature check failed\n") {
		t.Fatalf("exit %d, stderr %q: want Signature check failed", s.r.code, s.r.stderr)
	}
	for _, f := range []string{"other-verifier-ran", "verify-args", "cli-args"} {
		if _, ok := s.logged(t, f); ok {
			t.Errorf("%s: a verifier that does not match its pin must never run, nor anything after it", f)
		}
	}
}

func TestF05_S03b_ShellInstaller_UnusableTagStopsBeforeDownloads(t *testing.T) {
	s := runShInstaller(t, throwawayKey(t), goodVerifier, goodVerifier, "v1.2.3/../../x")
	if s.r.code == 0 || !strings.Contains(s.r.stderr, "no usable tag") {
		t.Fatalf("exit %d, stderr %q", s.r.code, s.r.stderr)
	}
	if curl, _ := s.logged(t, "curl"); strings.Count(curl, "\n") != 1 {
		t.Errorf("only the API may be asked, got:\n%s", curl)
	}
}

// A development build (no key, no pin, or either one missing) refuses before any download.
func TestF05_S03b_ShellInstaller_DevelopmentBuildRefuses(t *testing.T) {
	for _, c := range []struct {
		name, key, pinned string
	}{
		{"neither", "", ""},
		{"key only", throwawayKey(t), ""},
		{"pin only", "", goodVerifier},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := runShInstaller(t, c.key, c.pinned, goodVerifier, "v1.2.3")
			if s.r.code == 0 || !strings.Contains(s.r.stderr, "no release key or no pinned verifier") {
				t.Fatalf("exit %d, stderr %q: want a development-build refusal", s.r.code, s.r.stderr)
			}
			if curl, ok := s.logged(t, "curl"); ok {
				t.Errorf("downloaded before refusing:\n%s", curl)
			}
		})
	}
}

// Shell metacharacters in the product name stay data.
func TestF05_S03b_ShellInstaller_NameIsNotExecuted(t *testing.T) {
	p := committedProduct(t)
	work, out := t.TempDir(), t.TempDir()
	write(t, filepath.Join(work, "product.json"), variant(t, func(m map[string]any) {
		m["name"] = p.Name + "'$(touch pwned)`touch pwned2`"
	}))
	if r := run(t, work, nil, "-repo", "core", "-out", out); r.code != 0 {
		t.Fatal(r.stderr)
	}
	home := t.TempDir()
	cmd := exec.Command("sh", filepath.Join(out, "install", "install.sh"))
	cmd.Dir, cmd.Env = home, []string{"PATH=/usr/bin:/bin", "HOME=" + home}
	msg, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(msg), "'$(touch pwned)`touch pwned2` installer: no release key or no pinned verifier") {
		t.Errorf("want the refusal with the literal name, got %v: %s", err, msg)
	}
	if left, _ := filepath.Glob(filepath.Join(home, "*")); len(left) != 0 {
		t.Errorf("name was executed: %v", left)
	}
}
