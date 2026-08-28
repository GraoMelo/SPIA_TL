package evidence_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNoTimeNowInEvidencePackages(t *testing.T) {
	root := filepath.Join("..")
	targets := []string{
		filepath.Join(root, "ingest"),
		filepath.Join(root, "timeline"),
		filepath.Join(root, "gapdetect"),
		filepath.Join(root, "index"),
	}
	fset := token.NewFileSet()
	var hits []string
	for _, dir := range targets {
		if err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if info.IsDir() {
				if info.Name() == "testdata" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			file, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				return err
			}
			ast.Inspect(file, func(n ast.Node) bool {
				sel, ok := n.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				ident, ok := sel.X.(*ast.Ident)
				if !ok {
					return true
				}
				if ident.Name == "time" && sel.Sel.Name == "Now" {
					pos := fset.Position(n.Pos())
					hits = append(hits, pos.String())
				}
				return true
			})
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	if len(hits) > 0 {
		t.Fatalf("time.Now() forbidden in evidence pipeline packages: %s", strings.Join(hits, ", "))
	}
}
