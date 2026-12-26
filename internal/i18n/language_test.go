package i18n

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestWrappedErrors(t *testing.T) {
	sentinel := errors.New("STORE_UNAVAILABLE")
	underlying := errors.New("file does not exist")
	err := Errorf("%w: %w", sentinel, Errorf("%s: %w", "changed", underlying))
	if !errors.Is(err, sentinel) || !errors.Is(err, underlying) {
		t.Fatal(err)
	}
	if got := English.Message(err); got != "STORE_UNAVAILABLE: changed: file does not exist" {
		t.Fatal(got)
	}
	if got := Korean.Message(err); got != "저장소를 사용할 수 없습니다: changed: 파일이 없습니다" {
		t.Fatal(got)
	}
}

func TestCatalog(t *testing.T) {
	verbs := regexp.MustCompile("%[a-zA-Z]")
	for key, translation := range korean {
		if translation == "" || !slices.Equal(verbs.FindAllString(key, -1), verbs.FindAllString(translation, -1)) {
			t.Errorf("format mismatch %q -> %q", key, translation)
		}
	}
	// Require translations for literal diagnostics in the CLI and its dependencies.
	for _, root := range []string{"..", "../../cmd"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && d.Name() == "i18n" {
				return filepath.SkipDir
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				return err
			}
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok || len(call.Args) == 0 {
					return true
				}
				fn, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				pkg, _ := fn.X.(*ast.Ident)
				if !(pkg != nil && pkg.Name == "errors" && fn.Sel.Name == "New") && fn.Sel.Name != "Errorf" && fn.Sel.Name != "Text" {
					return true
				}
				literal, ok := call.Args[0].(*ast.BasicLit)
				if !ok || literal.Kind != token.STRING {
					return true
				}
				key, _ := strconv.Unquote(literal.Value)
				if korean[key] == "" {
					t.Errorf("%v: missing translation for %q", fset.Position(literal.Pos()), key)
				}
				if fn.Sel.Name == "Errorf" && strings.Contains(key, "%") && pkg != nil && pkg.Name == "fmt" {
					t.Errorf("%v: use i18n.Errorf for formatted errors", fset.Position(literal.Pos()))
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
