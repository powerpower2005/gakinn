package version

import "testing"

func TestRender(t *testing.T) {
	for branch, want := range map[string]string{"feature/a": "951d42dc", "feature_a": "14d425a9"} {
		got, err := Render("{{.Base}}-{{.Branch}}.{{.BranchID}}.{{.Revision}}.{{.Commit}}", "1.2.3", branch, "38cdcab91", 42)
		if err != nil || got != "1.2.3-feature-a."+want+".42.38cdcab" {
			t.Fatal(got, err)
		}
	}
	if _, err := Bump("1.0.18446744073709551615", "patch"); err == nil {
		t.Fatal("wrapped overflow")
	}
}
