// Command check validates product.json and scans tracked files for the product
// name and slug (the brand-literal check). With --release it also fails on any
// null value and on a change to identifiers locked by publishing.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"

	"example.invalid/product/internal/product"
)

const snapshotName = "published-identifiers.json"

func main() {
	release := flag.Bool("release", false, "also fail on null values and changed published identifiers")
	root := flag.String("root", "", "only run the brand-literal scan on the git work tree at `DIR`")
	flag.Parse()
	if flag.NArg() > 0 {
		fmt.Fprintln(os.Stderr, "check: unexpected argument", flag.Arg(0))
		os.Exit(2)
	}
	if *root != "" && *release {
		fmt.Fprintln(os.Stderr, "check: -root and --release cannot be combined")
		os.Exit(2)
	}
	var err error
	if *root != "" {
		err = scanBrand(*root)
	} else if err = run(*release); err == nil && bareScan() {
		err = scanBrand(".")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "check:", err)
		os.Exit(1)
	}
}

func run(release bool) error {
	path := "product.json"
	if _, err := os.Stat(filepath.Join("product", "product.json")); err == nil {
		path = filepath.Join("product", "product.json")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	p, err := product.Parse(data)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if !release {
		return nil
	}
	nulls, err := product.Nulls(data)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	for _, n := range nulls {
		fmt.Fprintln(os.Stderr, "null: "+n)
	}
	var changed []string
	if p.Identifiers.Published {
		changed, err = checkPublished(filepath.Join(filepath.Dir(path), snapshotName), p.Identifiers.Snapshot())
		if err != nil {
			return err
		}
		for _, c := range changed {
			fmt.Fprintln(os.Stderr, "changed: identifiers."+c)
		}
	}
	if n := len(nulls) + len(changed); n > 0 {
		return fmt.Errorf("release check failed: %d problem(s)", n)
	}
	return nil
}

// checkPublished writes the snapshot when there is none and every identifier is
// set. Otherwise it returns the identifiers that differ from the snapshot.
func checkPublished(snapPath string, cur map[string]*string) ([]string, error) {
	data, err := os.ReadFile(snapPath)
	if errors.Is(err, fs.ErrNotExist) {
		for _, v := range cur {
			if v == nil {
				return nil, nil // reported as null
			}
		}
		out, err := json.MarshalIndent(cur, "", "  ")
		if err != nil {
			return nil, err
		}
		return nil, os.WriteFile(snapPath, append(out, '\n'), 0o644)
	}
	if err != nil {
		return nil, err
	}
	var snap map[string]*string
	if err := json.Unmarshal(data, &snap); err != nil {
		return nil, fmt.Errorf("%s: %w", snapPath, err)
	}
	var changed []string
	for k, v := range cur {
		if s, ok := snap[k]; !ok || !reflect.DeepEqual(v, s) {
			changed = append(changed, k)
		}
	}
	for k := range snap {
		if _, ok := cur[k]; !ok {
			changed = append(changed, k)
		}
	}
	slices.Sort(changed)
	return changed, nil
}
