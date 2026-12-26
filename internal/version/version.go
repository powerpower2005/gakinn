package version

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/powerpower2005/gakinn/internal/i18n"
)

const DefaultFormat = "{{.Base}}-{{.Branch}}.{{.Commit}}"

var (
	Name         = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)
	baseRE       = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)
	unsafeBranch = regexp.MustCompile(`[^a-z0-9.-]`)
	field        = regexp.MustCompile(`\{\{\s*\.([A-Za-z]+)\s*\}\}`)
)

func Valid(s string) bool {
	return strings.TrimSpace(s) != "" && strings.IndexFunc(s, unicode.IsControl) < 0
}

func Parse(base string) ([3]uint64, error) {
	var nums [3]uint64
	if !baseRE.MatchString(base) {
		return nums, fmt.Errorf("base must be MAJOR.MINOR.PATCH")
	}
	for i, n := range strings.Split(base, ".") {
		v, err := strconv.ParseUint(n, 10, 64)
		if err != nil {
			return nums, err
		}
		nums[i] = v
	}
	return nums, nil
}

func Bump(base, unit string) (string, error) {
	nums, err := Parse(base)
	if err != nil {
		return "", err
	}
	index, ok := map[string]int{"major": 0, "minor": 1, "patch": 2}[unit]
	if !ok {
		return "", fmt.Errorf("expected major, minor or patch")
	}
	nums[index]++
	if nums[index] == 0 {
		return "", fmt.Errorf("version overflow")
	}
	for i := index + 1; i < 3; i++ {
		nums[i] = 0
	}
	return fmt.Sprintf("%d.%d.%d", nums[0], nums[1], nums[2]), nil
}

// Render accepts only the documented scalar fields, never arbitrary template code.
func Render(format, base, branch, commit string, revision uint64) (string, error) {
	if _, err := Parse(base); err != nil {
		return "", err
	}
	if len(commit) < 7 {
		return "", fmt.Errorf("invalid commit")
	}
	parts := strings.Split(base, ".")
	id := sha256.Sum256([]byte(branch))
	vars := map[string]string{
		"Base": base, "Major": parts[0], "Minor": parts[1], "Patch": parts[2],
		"RawBranch": branch, "Branch": unsafeBranch.ReplaceAllString(strings.ToLower(branch), "-"),
		"BranchID": fmt.Sprintf("%x", id[:4]), "Commit": commit[:7], "FullCommit": commit,
	}
	if revision > 0 {
		vars["Revision"] = strconv.FormatUint(revision, 10)
	}
	rest := field.ReplaceAllString(format, "")
	if strings.ContainsAny(rest, "{}") {
		return "", fmt.Errorf("invalid version format")
	}
	var err error
	result := field.ReplaceAllStringFunc(format, func(s string) string {
		key := field.FindStringSubmatch(s)[1]
		v, ok := vars[key]
		if !ok {
			err = i18n.Errorf("unknown or unavailable format field .%s", key)
		}
		return v
	})
	if err != nil {
		return "", err
	}
	if !Valid(result) {
		return "", fmt.Errorf("invalid version")
	}
	return result, nil
}
