package record

import (
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"time"

	"github.com/powerpower2005/gakinn/internal/fsutil"
	"github.com/powerpower2005/gakinn/internal/i18n"
	"github.com/powerpower2005/gakinn/internal/source"
	"github.com/powerpower2005/gakinn/internal/version"
)

var (
	Recovery        = errors.New("RECOVERY_REQUIRED")
	Unknown         = errors.New("OUTCOME_UNKNOWN")
	Conflict        = errors.New("CONFLICT")
	NotFound        = errors.New("NOT_FOUND")
	StoreMismatch   = errors.New("STORE_MISMATCH")
	CounterMismatch = errors.New("COUNTER_MISMATCH")
	Unsupported     = errors.New("UNSUPPORTED_FORMAT")
	Storage         = errors.New("STORE_UNAVAILABLE")
	commit          = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)
)

var digestRE = regexp.MustCompile("^sha256:[a-f0-9]{64}$")

type Artifact struct {
	Digest      string  `json:"digest,omitempty"`
	Size        *uint64 `json:"size,omitempty"`
	Name        string  `json:"name"`
	Type        string  `json:"type"`
	Platform    string  `json:"platform"`
	URI         string  `json:"uri"`
	HumanURI    string  `json:"humanUri,omitempty"`
	Description string  `json:"description,omitempty"`
}
type Record struct {
	CI            *source.CI `json:"ci,omitempty"`
	SchemaVersion int        `json:"schemaVersion"`
	Project       string     `json:"project"`
	Version       string     `json:"version"`
	Base          string     `json:"baseVersion"`
	Revision      uint64     `json:"revision,omitempty"`
	Git           source.Git `json:"git"`
	CreatedAt     time.Time  `json:"createdAt,omitzero"`
	PublishedAt   *time.Time `json:"publishedAt,omitempty"`
	Artifacts     []Artifact `json:"artifacts"`
}
type Issuer struct {
	ID    string `json:"counterId,omitempty"`
	Type  string `json:"counterType,omitempty"`
	Scope string `json:"counterScope,omitempty"`
}
type Work struct {
	Record
	Issuer
	Run    string  `json:"run"`
	Target *string `json:"targetStoreId"`
}

func (a Artifact) valid() bool {
	return (a.Size == nil && a.Digest == "" || a.Size != nil && digestRE.MatchString(a.Digest)) && version.Valid(a.Name) && version.Valid(a.Type) && version.Valid(a.Platform) && version.Valid(a.URI)
}

func (r Record) Validate() error { return r.validate(false) }

// ValidateStored allows absent provenance on historical publications only.
func (r Record) ValidateStored() error { return r.validate(true) }
func (r Record) validate(legacy bool) error {
	if r.SchemaVersion != 1 {
		return Unsupported
	}
	if !r.CI.Valid() || !version.Name.MatchString(r.Project) || !version.Valid(r.Version) || !commit.MatchString(r.Git.Commit) || !version.Valid(r.Git.Branch) || !version.Valid(r.Git.Repository) || (!legacy && r.CreatedAt.IsZero()) || r.Artifacts == nil {
		return fmt.Errorf("invalid build metadata")
	}
	if _, err := version.Parse(r.Base); err != nil {
		return err
	}
	keys := map[[2]string]bool{}
	for _, a := range r.Artifacts {
		key := [2]string{a.Name, a.Platform}
		if !a.valid() || keys[key] {
			return i18n.Errorf("invalid or duplicate artifact %s/%s", a.Name, a.Platform)
		}
		keys[key] = true
	}
	return nil
}

func Read(path string) (Work, error) {
	// Distinguish explicit null (generated offline) from a missing target field.
	missing := ""
	w := Work{Target: &missing}
	if err := fsutil.ReadJSON(path, &w); err != nil {
		return w, err
	}
	if err := w.Validate(); err != nil {
		return w, err
	}
	if w.PublishedAt != nil || w.Target != nil && *w.Target == "" {
		return w, fmt.Errorf("not a working record or targetStoreId missing")
	}
	if w.Revision == 0 {
		if w.Issuer != (Issuer{}) {
			return w, fmt.Errorf("counter specified without revision")
		}
	} else if !version.Name.MatchString(w.Type) || w.Type == "none" || w.ID == "" || w.Scope != "project" && w.Scope != "branch" {
		return w, fmt.Errorf("invalid or missing counter fields")
	}
	return w, nil
}

func (w Work) SameBuild(other Work) bool {
	return w.Run != "" && w.Run == other.Run && w.Project == other.Project && w.Version == other.Version && w.Base == other.Base && w.Git == other.Git && w.Revision == other.Revision && w.Issuer == other.Issuer &&
		(w.Target == nil && other.Target == nil || w.Target != nil && other.Target != nil && *w.Target == *other.Target)
}

func (w *Work) Add(a Artifact, merge bool) error {
	if !a.valid() {
		return fmt.Errorf("name, type, platform and uri required")
	}
	for i, old := range w.Artifacts {
		if a.Name == old.Name && a.Platform == old.Platform {
			if merge && !reflect.DeepEqual(a, old) {
				return i18n.Errorf("%w: artifact %s/%s", Conflict, a.Name, a.Platform)
			}
			w.Artifacts[i] = a
			return nil
		}
	}
	w.Artifacts = append(w.Artifacts, a)
	return nil
}

func (r Record) SameContent(o Record) bool {
	if r.Project != o.Project || r.Version != o.Version || r.Base != o.Base || r.Git != o.Git || len(r.Artifacts) != len(o.Artifacts) {
		return false
	}
	for _, a := range r.Artifacts {
		if !slices.ContainsFunc(o.Artifacts, func(b Artifact) bool { return reflect.DeepEqual(a, b) }) {
			return false
		}
	}
	return true
}
