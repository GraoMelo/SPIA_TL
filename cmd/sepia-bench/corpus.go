package main

import (
	"fmt"
	"io"

	"github.com/armorking/sepia/internal/testdata/gen"
)

func cmdGenCorpus(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("gen-corpus", stderr)
	kind := fs.String("kind", "", "corpus kind: a, gap, mini")
	seed := fs.Int64("seed", 42, "deterministic seed")
	out := fs.String("out", "", "output directory")
	if err := fs.Parse(reorderArgs(args)); err != nil {
		return err
	}
	if *kind == "" || *out == "" {
		return fmt.Errorf("%w: gen-corpus requires --kind and --out", errUsage)
	}
	if err := gen.Generate(*kind, *seed, *out); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "wrote %s kind=%s seed=%d\n", *out, *kind, *seed)
	return nil
}
