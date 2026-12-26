package record

import (
	"strings"

	"github.com/powerpower2005/gakinn/internal/i18n"
)

// Report field names only. Artifact URLs and CI values may be sensitive.
func (r Record) ConflictWith(other Record) error {
	var fields []string
	if r.Project != other.Project {
		fields = append(fields, "project")
	}
	if r.Version != other.Version {
		fields = append(fields, "version")
	}
	if r.Base != other.Base {
		fields = append(fields, "baseVersion")
	}
	if r.Git != other.Git {
		fields = append(fields, "git")
	}
	copy := r
	copy.Artifacts = other.Artifacts
	if !r.SameContent(copy) {
		fields = append(fields, "artifacts")
	}
	return i18n.Errorf("%w: %s %s differs in %s", Conflict, r.Project, r.Version, strings.Join(fields, ", "))
}
func (p Product) ConflictWith(other Product) error {
	var fields []string
	if p.Revision != other.Revision {
		fields = append(fields, "revision")
	}
	for _, change := range Diff(p, other) {
		if change.Status != "unchanged" {
			fields = append(fields, "components."+change.Name)
		}
	}
	if len(fields) == 0 {
		fields = append(fields, "components")
	}
	return i18n.Errorf("%w: %s %s differs in %s", Conflict, p.Product, p.Version, strings.Join(fields, ", "))
}
