// Command gen renders the brand outputs of one repo from product.json:
//
//	gen -repo core|cloud|apps|product -out DIR [-verifier-sums FILE]
//	gen -rename
//
// product.json is read from product/product.json when that file exists, otherwise
// from product.json. Null values take their development value. Outputs are written
// under DIR, which must exist. -verifier-sums (core only, used by the release process) names a
// sha256sum-style list of the six verifier binaries whose SHA-256 the installers pin; without it
// the installers refuse to run. -rename, run in the root of a core-like git repo,
// rewrites the Go module path to identifiers.go_module (no development value) in
// go.mod and in the tracked .go files outside product/.
package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"text/template"
	"unicode"
	"unicode/utf16"

	"example.invalid/product/internal/product"
)

//go:embed templates/*
var templates embed.FS

func main() {
	repo := flag.String("repo", "", "core, cloud, apps or product")
	out := flag.String("out", "", "existing directory to write into")
	sums := flag.String("verifier-sums", "", "core only: sha256sum-style `FILE` of the verifier binaries the installers pin")
	renameFlag := flag.Bool("rename", false, "rewrite the Go module path from identifiers.go_module")
	flag.Parse()
	var err error
	switch {
	case *renameFlag && (flag.NFlag() > 1 || flag.NArg() > 0):
		err = fmt.Errorf("-rename takes no other flag or argument")
	case *renameFlag:
		err = renameModule()
	default:
		err = run(*repo, *out, *sums, flag.Args())
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
}

// readProduct parses product.json from product/product.json when that file exists,
// otherwise from ./product.json. It returns the path it read.
func readProduct() (*product.Product, string, error) {
	path := "product.json"
	if _, err := os.Stat(filepath.Join("product", "product.json")); err == nil {
		path = filepath.Join("product", "product.json")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, "", err
	}
	p, err := product.Parse(data)
	if err != nil {
		return nil, "", fmt.Errorf("%s: %w", path, err)
	}
	return p, path, nil
}

func run(repo, out, sums string, args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("unexpected argument %q", args[0])
	}
	list, ok := targets[repo]
	if !ok {
		return fmt.Errorf("-repo must be core, cloud, apps or product, got %q", repo)
	}
	if out == "" {
		return fmt.Errorf("-out is required")
	}
	if sums != "" && repo != "core" {
		return fmt.Errorf("-verifier-sums is for -repo core only")
	}
	p, path, err := readProduct()
	if err != nil {
		return err
	}
	if err := checkText(reflect.ValueOf(p), ""); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	v := newView(p.Dev(), repo)
	if sums != "" {
		if v.Install.Pins, err = readPins(sums, v.Install.CLI); err != nil {
			return err
		}
	}
	if repo == "apps" {
		if err := checkXcconfig(v); err != nil {
			return err
		}
	}
	files, err := render(v, list)
	if err != nil {
		return err
	}
	if info, err := os.Stat(out); err != nil {
		return err
	} else if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", out)
	}
	for i, t := range list {
		name := filepath.Join(out, filepath.FromSlash(t.path))
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(name, files[i], 0o644); err != nil {
			return err
		}
	}
	return nil
}

// checkText fails on the first string, in field order, that holds a control character or a line or
// paragraph separator, so none can reach a template. It names the dotted product.json key, never the value.
func checkText(v reflect.Value, key string) error {
	switch v.Kind() {
	case reflect.Pointer:
		if !v.IsNil() {
			return checkText(v.Elem(), key)
		}
	case reflect.String:
		if strings.IndexFunc(v.String(), func(r rune) bool {
			return unicode.IsControl(r) || unicode.In(r, unicode.Zl, unicode.Zp)
		}) >= 0 {
			return fmt.Errorf("%s holds a control character or a line separator", key)
		}
	case reflect.Slice:
		for i := 0; i < v.Len(); i++ {
			if err := checkText(v.Index(i), fmt.Sprintf("%s[%d]", key, i)); err != nil {
				return err
			}
		}
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			name, _, _ := strings.Cut(v.Type().Field(i).Tag.Get("json"), ",")
			if key != "" {
				name = key + "." + name
			}
			if err := checkText(v.Field(i), name); err != nil {
				return err
			}
		}
	}
	return nil
}

// render returns the bytes of every target, in order. Each ends with one newline,
// and Go files are gofmt-formatted.
func render(v view, list []target) ([][]byte, error) {
	tpl, err := template.New("").Funcs(funcs).ParseFS(templates, "templates/*")
	if err != nil {
		return nil, err
	}
	var files [][]byte
	for _, t := range list {
		var buf bytes.Buffer
		if err := tpl.ExecuteTemplate(&buf, t.tmpl, v); err != nil {
			return nil, fmt.Errorf("%s: %w", t.path, err)
		}
		b := buf.Bytes()
		if strings.HasSuffix(t.path, ".go") {
			if b, err = format.Source(b); err != nil {
				return nil, fmt.Errorf("%s: %w", t.path, err)
			}
		}
		files = append(files, append(bytes.TrimRight(b, "\n"), '\n'))
	}
	return files, nil
}

var funcs = template.FuncMap{
	// json encodes v without HTML escaping, nested lines indented two spaces.
	"json": func(v any) (string, error) {
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		enc.SetIndent("  ", "  ")
		err := enc.Encode(v)
		return strings.TrimRight(buf.String(), "\n"), err
	},
	"swift":  strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`, "\t", `\t`).Replace,
	"kotlin": strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`, "\n", `\n`, "\r", `\r`, "\t", `\t`).Replace,
	// props escapes a value for a Java .properties file read as ISO-8859-1: pure ASCII,
	// one line, no continuation.
	"props": func(s string) string {
		var b strings.Builder
		for i, r := range s {
			switch {
			case strings.ContainsRune(`\=:#!`, r):
				b.WriteByte('\\')
				b.WriteRune(r)
			case r == '\n':
				b.WriteString(`\n`)
			case r == '\r':
				b.WriteString(`\r`)
			case r == '\t':
				b.WriteString(`\t`)
			case r == '\f':
				b.WriteString(`\f`)
			case r == ' ' && i == 0:
				b.WriteString(`\ `)
			case r < 0x20 || r >= 0x7f:
				for _, u := range utf16.Encode([]rune{r}) {
					fmt.Fprintf(&b, `\u%04X`, u)
				}
			default:
				b.WriteRune(r)
			}
		}
		return b.String()
	},
	// sh quotes s for a POSIX shell: single quotes, each ' written as '\''.
	"sh": func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" },
	// ps quotes s for PowerShell: single quotes, each single-quote character doubled. PowerShell also
	// reads U+2018 to U+201B as single quotes.
	"ps": func(s string) string {
		return "'" + strings.NewReplacer("'", "''", "\u2018", "\u2018\u2018", "\u2019", "\u2019\u2019", "\u201a", "\u201a\u201a", "\u201b", "\u201b\u201b").Replace(s) + "'"
	},
	// dot ends a sentence: s with one period added unless it already ends in one.
	"dot": func(s string) string {
		if strings.HasSuffix(s, ".") {
			return s
		}
		return s + "."
	},
	// price is a Go expression for an optional amount: nil, or Price(19).
	"price": func(p *float64) string {
		if p == nil {
			return "nil"
		}
		return "Price(" + strconv.FormatFloat(*p, 'f', -1, 64) + ")"
	},
}
