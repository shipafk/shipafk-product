package main

import (
	"regexp"
	"strings"

	"example.invalid/product/internal/product"
)

// orgRE is the GitHub login charset: 1 to 39 characters, no leading or trailing hyphen.
var orgRE = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,37}[A-Za-z0-9])?$`)

// repoSuffixes are the four repositories of SPEC 3.7: the slug plus each suffix.
var repoSuffixes = []string{"", "-apps", "-cloud", "-product"}

// masks returns the strings the brand-literal scan removes from a line before
// looking for the name and slug (D-45): the exact identifiers.go_module and the
// four URLs github.com/<github_org>/<slug>[-apps|-cloud|-product]. A null or
// unusable value contributes nothing. p is the raw document, never Dev().
func masks(p *product.Product) []string {
	var out []string
	if m := p.Identifiers.GoModule; m != nil && usableModule(*m) {
		out = append(out, *m)
	}
	if o := p.Identifiers.GitHubOrg; o != nil && orgRE.MatchString(*o) {
		for _, s := range repoSuffixes {
			out = append(out, "github.com/"+*o+"/"+p.Slug+s)
		}
	}
	return out
}

// usableModule reports whether m can be a module path: printable ASCII without
// a space, no empty element, a "/" and a "." in the first element.
func usableModule(m string) bool {
	for i := 0; i < len(m); i++ {
		if m[i] <= ' ' || m[i] > '~' {
			return false
		}
	}
	els := strings.Split(m, "/")
	if len(els) < 2 || !strings.Contains(els[0], ".") {
		return false
	}
	for _, e := range els {
		if e == "" {
			return false
		}
	}
	return true
}

// maskLine overwrites with spaces every occurrence of a mask in line that has
// a boundary on both sides, matched with exact case. The left boundary is the
// start of the line or a byte outside [A-Za-z0-9_.-]. The right boundary is the
// end of the line, a byte outside [A-Za-z0-9_.-], or a "." or ".git" followed by
// the end of the line or a byte outside [A-Za-z0-9_-]; a ".git" is masked too.
// Boundaries are read from the original line, so the order of masks is free.
func maskLine(line string, masks []string) string {
	var b []byte
	for _, m := range masks {
		for from := 0; from < len(line); {
			i := strings.Index(line[from:], m)
			if i < 0 {
				break
			}
			i += from
			from = i + 1
			if i > 0 && (isWordByte(line[i-1]) || line[i-1] == '.') {
				continue
			}
			end, ok := rightEdge(line, i+len(m))
			if !ok {
				continue
			}
			if b == nil {
				b = []byte(line)
			}
			for j := i; j < end; j++ {
				b[j] = ' '
			}
		}
	}
	if b == nil {
		return line
	}
	return string(b)
}

// rightEdge reports whether a match ending at end has a right boundary, and
// where the masked span stops (after a ".git" suffix).
func rightEdge(line string, end int) (int, bool) {
	rest := line[end:]
	if rest == "" || (!isWordByte(rest[0]) && rest[0] != '.') {
		return end, true
	}
	if rest[0] != '.' {
		return end, false
	}
	if tail, ok := strings.CutPrefix(rest, ".git"); ok && endsWord(tail) {
		return end + 4, true
	}
	return end, endsWord(rest[1:])
}

// endsWord reports whether s is empty or starts with a byte outside [A-Za-z0-9_-].
func endsWord(s string) bool { return s == "" || !isWordByte(s[0]) }

// isWordByte reports whether c is in [A-Za-z0-9_-].
func isWordByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-'
}
