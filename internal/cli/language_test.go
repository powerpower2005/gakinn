package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestLanguageSelection(t *testing.T) {
	t.Setenv("LANG", "ko_KR.UTF-8")
	t.Setenv("GAKINN_LANG", "")
	if help := run(t, "--help"); !strings.Contains(help, "Usage: gakinn") {
		t.Fatal(help)
	}
	for _, name := range []string{"ko", "KR", "ko-KR", "ko_KR"} {
		if help := run(t, "--lang", name, "--help"); !strings.Contains(help, "사용법: gakinn") {
			t.Fatal(help)
		}
	}
	t.Setenv("GAKINN_LANG", "ko")
	if !strings.Contains(run(t, "product", "-h"), "사용법") {
		t.Fatal("missing Korean help")
	}
	if !strings.Contains(run(t, "--lang=en", "help"), "Usage:") {
		t.Fatal("override ignored")
	}
	fail(t, "unsupported language", "--lang=fr", "version")
	fail(t, "알 수 없는 옵션", "--bogus")
	fail(t, "하위 명령", "product")
	if run(t, "--version") != Version {
		t.Fatal("version changed")
	}
}

func TestKoreanPipeline(t *testing.T) {
	fixture(t)
	t.Setenv("GAKINN_LANG", "ko")
	if !strings.Contains(run(t, "generate", "--dry-run"), "미리 보기") {
		t.Fatal("preview not localized")
	}
	v := run(t, "generate")
	if run(t, "--lang", "en", "generate") != v {
		t.Fatal("locale changed version")
	}
	appendFile(t, "linux/amd64", "https://example.org/build")
	if !strings.Contains(run(t, "inspect"), "결과물=1") {
		t.Fatal("summary not localized")
	}
	run(t, "publish")
	if !strings.Contains(run(t, "list"), "버전") {
		t.Fatal("localized header missing")
	}
	for _, args := range [][]string{{"get", v}, {"list", "--json"}, {"inspect", "--json"}, {"latest", "--branch", "main", "--json"}} {
		ko := run(t, args...)
		en := run(t, append([]string{"--lang=en"}, args...)...)
		if ko != en || !json.Valid([]byte(ko)) {
			t.Fatalf("%v: %s != %s", args, ko, en)
		}
	}
	var out, stderr bytes.Buffer
	status := Run([]string{"get", "absent"}, &out, &stderr)
	var obj map[string]string
	if status != 1 || out.Len() != 0 || json.Unmarshal(stderr.Bytes(), &obj) != nil || obj["code"] != "NOT_FOUND" || !strings.Contains(obj["message"], "찾을 수 없습니다") {
		t.Fatalf("%d %s %s", status, &out, &stderr)
	}
	fail(t, "--branch를 지정하세요", "latest")
	fail(t, "알 수 없는 명령 \"changed\"", "changed")
	save(t, ".gakinn.yaml", "bad-key: sample\n")
	fail(t, "옵션 \"bad-key\"", "doctor")
}

func TestLocalizedWarning(t *testing.T) {
	fixture(t)
	save(t, ".gakinn.yaml", strings.Replace(configText, "base: \"1.2.3\" # keep this comment\n", "", 1))
	var out, stderr bytes.Buffer
	if Run([]string{"--lang=ko", "generate"}, &out, &stderr) != 0 || !strings.Contains(stderr.String(), "경고:") || !strings.HasPrefix(out.String(), "0.0.0-") {
		t.Fatalf("%s %s", &out, &stderr)
	}
}
