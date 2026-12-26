package storage

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/powerpower2005/gakinn/internal/fsutil"
	"github.com/powerpower2005/gakinn/internal/i18n"
	"github.com/powerpower2005/gakinn/internal/plugin"
	"github.com/powerpower2005/gakinn/internal/record"
)

type Plan struct{ Status, Latest, Strategy string }

func (p Plan) Describe(lang i18n.Language) string {
	if p.Status == "" {
		return lang.Text("status=unconfirmed latest=<pending>")
	}
	return fmt.Sprintf(lang.Text("status=%s latest=%s policy=%s"), lang.Text(p.Status), p.Latest, p.Strategy)
}

type Target struct {
	Plan                        *Plan
	checkpointWriter            func(string, checkpoint) error // injectable final write for crash tests
	Type, Dir, Remote, Recovery string
	Attempts                    int
	Timeout                     time.Duration
	Preview                     bool
	External                    *plugin.Spec
}

const DataRef = "refs/gakinn/data"

var transient = errors.New("temporary Git failure")
var race = errors.New("Git reference changed")
var safeEntry = regexp.MustCompile(`^100644 [a-f0-9]+ 0\t[a-zA-Z0-9/_-]+\.json$`)

type gitTxn struct {
	ctx               context.Context
	dir, remote, head string
}

func (g *gitTxn) git(args ...string) (string, error) {
	cmd := exec.CommandContext(g.ctx, "git", append([]string{"-c", "core.autocrlf=false", "-c", "user.name=gakinn", "-c", "user.email=gakinn@localhost", "-c", "protocol.ext.allow=never"}, args...)...)
	cmd.Dir = g.dir
	cmd.Env = append(os.Environ(), "LC_ALL=C", "GIT_TERMINAL_PROMPT=0", "GIT_DIR="+filepath.Join(g.dir, ".git"), "GIT_WORK_TREE="+g.dir, "GIT_INDEX_FILE="+filepath.Join(g.dir, ".git", "index"))
	b, e := cmd.Output()
	if e != nil {
		var exit *exec.ExitError
		if errors.As(e, &exit) {
			// --porcelain reports rejected leases on stdout, while server-side ref lock failures use stderr.
			msg := strings.ToLower(string(exit.Stderr) + "\n" + string(b))
			if args[0] == "push" && (strings.Contains(msg, "stale info") || strings.Contains(msg, "[rejected] (fetch first)") || strings.Contains(msg, "cannot lock ref") || strings.Contains(msg, "failed to update ref")) {
				return "", race
			}
			// Git for Windows can report a sharing violation while moving a
			// competing pack or locking the ref. Only retry rejected local pushes.
			if args[0] == "push" && filepath.IsAbs(g.remote) && strings.Contains(msg, "[remote rejected]") && strings.Contains(msg, "permission denied") {
				return "", race
			}
			if (args[0] == "fetch" || args[0] == "ls-remote") && (strings.Contains(msg, "connection timed out") || strings.Contains(msg, "connection reset") || strings.Contains(msg, "temporary failure") || strings.Contains(msg, "returned error: 503") || strings.Contains(msg, "returned error: 502")) {
				return "", i18n.Errorf("%w: %w", record.Storage, transient)
			}
			if strings.Contains(msg, "authentication failed") || strings.Contains(msg, "permission denied") || strings.Contains(msg, "returned error: 403") {
				return "", i18n.Errorf("%w: git %s", os.ErrPermission, args[0])
			}
		}
		return "", i18n.Errorf("%w: git %s failed (%v)", record.Storage, args[0], e)
	}
	return strings.TrimSuffix(string(b), "\n"), nil
}
func (g *gitTxn) tip() (string, error) {
	b, e := g.git("ls-remote", "--refs", g.remote, DataRef)
	if e != nil || b == "" {
		return "", e
	}
	fields := strings.Fields(b)
	if len(fields) != 2 || fields[1] != DataRef {
		return "", record.Storage
	}
	return fields[0], nil
}
func (g *gitTxn) load() (snapshot, error) {
	s := snapshot{path: g.dir, git: g}
	if _, err := g.git("fetch", "--no-tags", "--no-recurse-submodules", g.remote, DataRef); err != nil {
		return s, i18n.Errorf("%w (check access and run store init for new repositories)", err)
	}
	var err error
	g.head, err = g.git("rev-parse", "FETCH_HEAD^{commit}")
	if err != nil {
		return s, err
	}
	return g.checkout(g.head, g.dir)
}

// checkout materializes a validated tree in a fresh directory. All readers of
// a controller pass share the fetched object database, never a moving ref.
func (g *gitTxn) checkout(head, dest string) (snapshot, error) {
	s := snapshot{path: dest, git: g}
	if _, err := g.git("read-tree", head); err != nil {
		return s, err
	}
	files, err := g.git("ls-files", "--stage", "-z")
	if err != nil {
		return s, err
	}
	for line := range strings.SplitSeq(strings.TrimSuffix(files, "\x00"), "\x00") {
		if !safeEntry.MatchString(line) {
			return s, record.Unsupported
		}
	}
	if _, err = g.git("checkout-index", "-a", "--prefix="+filepath.ToSlash(dest)+"/"); err != nil {
		return s, err
	}
	if err = s.read("meta.json", &s.meta); err != nil {
		return s, err
	}
	if s.meta.Version != 1 || s.meta.StoreID == "" || s.meta.CounterID == "" || !generation.MatchString(s.meta.Op) {
		return s, record.Unsupported
	}
	return s, nil
}
func (g *gitTxn) commit(r root, old snapshot, change func(snapshot) error) error {
	s := old
	s.meta.Op = randomID()
	if g.head == "" && r.Recovery != "" {
		s.meta.Recovery = randomID()
	}
	if err := change(s); err != nil {
		return err
	}
	if err := s.write("meta.json", s.meta); err != nil {
		return err
	}
	if _, err := g.git("add", "-f", "--", "."); err != nil {
		return err
	}
	tree, err := g.git("write-tree")
	if err != nil {
		return err
	}
	args := []string{"commit-tree", tree, "-m", "gakinn " + s.meta.Op}
	if g.head != "" {
		args = append(args, "-p", g.head)
	}
	next, err := g.git(args...)
	if err != nil {
		return err
	}
	return r.guarded(old, s, g.head, next, func() error {
		// The proposed commit always has the observed tip as its sole parent.
		_, err := g.git("push", "--porcelain", "--force-with-lease="+DataRef+":"+g.head, g.remote, next+":"+DataRef)
		if err == nil || errors.Is(err, race) || errors.Is(err, os.ErrPermission) {
			return err
		}
		tip, e := g.tip()
		if e == nil && tip == next {
			return nil
		}
		if e == nil && tip != "" && tip != g.head {
			if _, e = g.git("fetch", "--no-tags", g.remote, DataRef); e == nil {
				if _, e = g.git("merge-base", "--is-ancestor", next, "FETCH_HEAD"); e == nil {
					return nil
				}
			}
		}
		return i18n.Errorf("%w: %v", record.Unknown, err)
	})
}
func initGit(t Target) (Meta, error) {
	var m Meta
	err := (root{t, false}).transaction(true, true, func(s snapshot) error { m = s.meta; return nil })
	return m, err
}
func (r root) gitAccess(write bool, fn func(snapshot) error) error {
	return r.transaction(write, false, fn)
}

// ResolveRemote is shared by Git transactions and output path checks.
func ResolveRemote(ctx context.Context, remote string) (string, error) {
	if remote == "" {
		remote = "origin"
	}
	valid := func(s string) bool {
		return s != "" && !strings.HasPrefix(s, "-") && !strings.ContainsAny(s, "\r\n") && !(strings.Contains(s, "::") && !strings.Contains(s, "://"))
	}
	if !valid(remote) {
		return "", errors.New("invalid Git remote")
	}
	if b, e := exec.CommandContext(ctx, "git", "remote", "get-url", remote).Output(); e == nil {
		remote = strings.TrimSpace(string(b))
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if !valid(remote) {
		return "", errors.New("invalid Git remote")
	}
	if strings.HasPrefix(remote, "file://") {
		u, e := url.Parse(remote)
		if e != nil || (u.Host != "" && u.Host != "localhost") || u.RawQuery != "" || u.Fragment != "" {
			return "", errors.New("invalid local Git URL")
		}
		remote = u.Path
		if runtime.GOOS == "windows" && len(remote) > 2 && remote[2] == ':' {
			remote = remote[1:]
		}
		remote = filepath.FromSlash(remote)
		if !filepath.IsAbs(remote) {
			return "", errors.New("expected absolute Git file URL")
		}
	}
	if filepath.IsAbs(remote) || !strings.Contains(remote, ":") {
		return filepath.Abs(remote)
	}
	return remote, nil
}
func (r root) transaction(write, init bool, fn func(snapshot) error) error {
	if r.Timeout <= 0 {
		r.Timeout = time.Minute
	}
	if r.Attempts <= 0 {
		r.Attempts = 30
	}
	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), r.Timeout)
	defer cancel()
	remote, err := ResolveRemote(ctx, r.Remote)
	if err != nil {
		return err
	}
	r.Remote = remote
	// Serialize processes sharing a local bare repository to avoid dozens
	// of redundant pack transfers. The remote lease remains authoritative.
	if write && !r.Preview && filepath.IsAbs(remote) {
		queue := filepath.Join(os.TempDir(), "gakinn-"+hash(remote))
		return fsutil.LockedContext(ctx, queue, true, func() error { return r.attempts(ctx, start, init, write, fn) })
	}
	return r.attempts(ctx, start, init, write, fn)
}
func (r root) attempts(ctx context.Context, start time.Time, init, write bool, fn func(snapshot) error) error {
	remote := r.Remote
	for attempt := 1; ; attempt++ {
		err := func() error {
			dir, e := os.MkdirTemp("", "gakinn-git-")
			if e != nil {
				return e
			}
			defer os.RemoveAll(dir)
			g := &gitTxn{ctx: ctx, remote: remote, dir: dir}
			if _, e = g.git("init", "--quiet"); e != nil {
				return e
			}
			if init {
				tip, e := g.tip()
				if e != nil {
					return e
				}
				if tip == "" {
					s := snapshot{path: dir, git: g, meta: Meta{Version: 1, StoreID: "store-" + randomID(), CounterID: "counter-" + randomID()}}
					if e = g.commit(r, s, func(snapshot) error { return nil }); e != nil {
						return e
					}
					if e = s.read("meta.json", &s.meta); e != nil {
						return e
					}
					return fn(s)
				}
			}
			s, e := g.load()
			if e != nil {
				return e
			}
			if write || r.Preview {
				if e = r.checkRecovery(s, g.head); e != nil {
					return e
				}
			}
			return fn(s)
		}()
		if err == nil {
			return nil
		}
		if (!errors.Is(err, race) && !errors.Is(err, transient)) || attempt >= r.Attempts || ctx.Err() != nil {
			return i18n.Errorf("Git attempt %d after %s: %w", attempt, time.Since(start).Round(time.Millisecond), err)
		}
		select {
		case <-ctx.Done():
			return i18n.Errorf("%w: Git timeout after %d attempts", record.Storage, attempt)
		case <-time.After(rand.N(min(5*time.Second, 100*time.Millisecond<<min(attempt-1, 6)))):
		}
	}
}
