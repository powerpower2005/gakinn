// Package i18n renders diagnostics without changing protocol values or error identity.
package i18n

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
)

type Language uint8

const (
	English Language = iota
	Korean
)

// Parse deliberately ignores system locales so CI has a deterministic default.
func Parse(value string) (Language, error) {
	switch strings.ToLower(strings.ReplaceAll(strings.TrimSpace(value), "_", "-")) {
	case "", "en", "en-us", "en-gb":
		return English, nil
	case "ko", "kr", "ko-kr":
		return Korean, nil
	default:
		return English, fmt.Errorf("unsupported language %q, use en or ko", value)
	}
}

func Environment() Language {
	l, _ := Parse(os.Getenv("GAKINN_LANG"))
	return l
}

func (l Language) Text(key string) string {
	if l == Korean {
		if s, ok := korean[key]; ok {
			return s
		}
	}
	return key
}

// Keep the original error chain for errors.Is/As. Translate only the format
// string, never paths, project names, versions or third-party output.
type diagnostic struct {
	error
	format string
	args   []any
}

func (d *diagnostic) Unwrap() error { return d.error }
func Errorf(format string, args ...any) error {
	return &diagnostic{fmt.Errorf(format, args...), format, args}
}

func (l Language) Message(err error) string {
	if err == nil {
		return ""
	}
	if l != Korean {
		return err.Error()
	}
	switch e := err.(type) {
	case *diagnostic:
		args := make([]any, len(e.args))
		for i, v := range e.args {
			if nested, ok := v.(error); ok {
				v = errors.New(l.Message(nested))
			}
			args[i] = v
		}
		return fmt.Errorf(l.Text(e.format), args...).Error()
	case interface{ Unwrap() []error }:
		var parts []string
		for _, item := range e.Unwrap() {
			parts = append(parts, l.Message(item))
		}
		return strings.Join(parts, "\n")
	case *fs.PathError:
		switch {
		case errors.Is(e, fs.ErrPermission):
			return e.Path + ": " + l.Text("permission denied")
		case errors.Is(e, fs.ErrNotExist):
			return e.Path + ": " + l.Text("file does not exist")
		case errors.Is(e, fs.ErrExist):
			return e.Path + ": " + l.Text("file already exists")
		}
		return "파일 처리 오류: " + e.Error()
	}
	msg := err.Error()
	if translated, ok := korean[msg]; ok {
		return translated
	}
	for prefix, label := range map[string]string{
		"flag provided but not defined: ": "알 수 없는 옵션입니다: ",
		"flag needs an argument: ":        "값이 필요한 옵션입니다: ",
		"bad flag syntax: ":               "잘못된 옵션 구문입니다: ",
		"invalid value ":                  "잘못된 옵션 값입니다: ",
		"invalid boolean value ":          "잘못된 불리언 값입니다: ",
		"flag: help requested":            "도움말을 요청했습니다",
	} {
		if suffix, ok := strings.CutPrefix(msg, prefix); ok {
			return label + suffix
		}
	}
	return "오류: " + msg
}
