package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/everything-dies/mtc-blueprints/internal/bloodgen"
)

func main() {
	inPath := flag.String("in", "openapi.json", "path to mtc-generated openapi.json")
	outPath := flag.String("out", "polyglot/blood/client/src/generated.blood", "path to generated Blood client")
	ns := flag.String("namespace", "mtc_blood_client", "Blood namespace")
	check := flag.Bool("check", false, "verify out matches generated output without writing")
	flag.Parse()

	if err := run(*inPath, *outPath, *ns, *check); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(inPath, outPath, ns string, check bool) error {
	root, err := os.OpenRoot(".")
	if err != nil {
		return fmt.Errorf("open workspace root: %w", err)
	}
	defer func() { _ = root.Close() }()

	cleanIn := filepath.Clean(inPath)
	cleanOut := filepath.Clean(outPath)

	spec, err := root.ReadFile(cleanIn)
	if err != nil {
		return fmt.Errorf("read %s: %w", cleanIn, err)
	}
	got, err := bloodgen.Generate(spec, ns)
	if err != nil {
		return fmt.Errorf("generate blood client: %w", err)
	}

	if check {
		existing, readErr := root.ReadFile(cleanOut)
		if readErr != nil {
			return fmt.Errorf("read %s: %w", cleanOut, readErr)
		}
		if !bytes.Equal(existing, got) {
			return fmt.Errorf("blood client drift detected in %s; regenerate with go run ./cmd/gen-blood", cleanOut)
		}
		return nil
	}

	if err := root.WriteFile(cleanOut, got, 0o600); err != nil {
		return fmt.Errorf("write %s: %w", cleanOut, err)
	}
	return nil
}
