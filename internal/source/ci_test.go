package source

import "testing"

func TestSources(t *testing.T) {
	for _, k := range []string{"JENKINS_URL", "TF_BUILD", "TEAMCITY_VERSION", "GITHUB_SERVER_URL"} {
		t.Setenv(k, "")
	}
	for k, v := range map[string]string{"GITHUB_ACTIONS": "true", "GITHUB_REPOSITORY": "team/api", "GITHUB_REPOSITORY_ID": "123", "GITHUB_RUN_ID": "234", "GITHUB_RUN_ATTEMPT": "2", "GITHUB_HEAD_REF": "feature/a", "GITHUB_BASE_REF": "main"} {
		t.Setenv(k, v)
	}
	git, run, ci, e := Resolve("auto", "base", "", nil, false)
	if e != nil || git.Branch != "main" || run != "github-actions/123/234/2" || ci.Attempt != 2 {
		t.Fatal(git, run, ci, e)
	}
	t.Setenv("RELEASE_ID", "private")
	git, run, ci, e = Resolve("auto", "", "RELEASE_ID", nil, false)
	if e != nil || git.Branch != "feature/a" || run != "private" || ci.RunID != "234" {
		t.Fatal(git, run, ci, e)
	}
	t.Setenv("JENKINS_URL", "https://ci.example.org")
	if _, _, _, e = Resolve("auto", "", "", nil, false); e == nil {
		t.Fatal("ambiguous")
	}
	for k, v := range map[string]string{"JOB_NAME": "job/name", "BUILD_TAG": "42", "BUILD_URL": "https://ci.example.org/42", "SYSTEM_COLLECTIONURI": "org", "SYSTEM_TEAMPROJECTID": "project", "BUILD_BUILDID": "123", "SYSTEM_JOBATTEMPT": "1", "TEAMCITY_SERVER_URL": "team", "TEAMCITY_BUILDCONF_NAME": "job", "BUILD_NUMBER": "4"} {
		t.Setenv(k, v)
	}
	for _, name := range providers {
		if _, id, _, e := Resolve(name, "", "", nil, false); e != nil || id == "" {
			t.Fatal(name, id, e)
		}
	}
}
