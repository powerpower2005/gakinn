package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/powerpower2005/gakinn/internal/app"
	"github.com/powerpower2005/gakinn/internal/config"
	"github.com/powerpower2005/gakinn/internal/i18n"
	"github.com/powerpower2005/gakinn/internal/plugin"
	"github.com/powerpower2005/gakinn/internal/record"
	"github.com/powerpower2005/gakinn/internal/source"
	"github.com/powerpower2005/gakinn/internal/storage"
	"github.com/powerpower2005/gakinn/internal/verify"
	"github.com/powerpower2005/gakinn/internal/version"
)

const Version = "v0.1.0-dev"
const help = `gakinn ` + Version + ` — build and product version tracking

Usage: gakinn [--lang en|ko] [--config FILE] [--debug] COMMAND
Language: --lang overrides GAKINN_LANG. Default: English.

  generate                                      create version.json
  append --name N --type T --platform P --uri U register a build artifact
  append --from FILE [--from FILE ...]          merge matching jobs
  publish [--target-store-id ID]                publish immutable build
  get [--project NAME] VERSION                  read JSON
  latest [--project NAME] --branch NAME [--json]
  list [--project NAME] [--branch NAME] [--limit N] [--before V] [--json]
  bump major|minor|patch|auto [--from BASE] [--write|--tag]
  store init [--target store|counter|all]       initialize storage
  store info --target store|counter [--json]    read ID
  version

  init | doctor | inspect [--field PATH|--json] | render
  projects | products [--after NAME] [--limit N] [--json]
  product compose -f FILE -o LOCK
  product publish -f LOCK --expected-sha256 HEX
  product get|latest|list|diff --product NAME [VERSION ...]
  verify --project NAME --version V [--mode auto|access|integrity] [--json]
  product verify --product NAME --version V [--mode auto|access|integrity] [--json]
  plugin check                                  test only on isolated targets (may write data)
  export --target TARGET --project NAME|--product NAME --version V

Use --dry-run with generate, publish, product compose or product publish.
Use append --file PATH to include SHA-256 and size.
`

const helpKO = `gakinn ` + Version + ` — 빌드 및 제품 버전 관리

사용법: gakinn [--lang en|ko] [--config FILE] [--debug] COMMAND
언어: 기본값은 영어입니다. --lang이 환경 변수 GAKINN_LANG보다 우선합니다.

빌드와 결과물
  generate                                      version.json 생성
  append --name N --type T --platform P --uri U 결과물 등록
  append --from FILE [--from FILE ...]           병렬 빌드 결과 병합
  publish [--target-store-id ID]                 변경할 수 없는 빌드 기록 발행
  get [--project NAME] VERSION                   JSON 조회
  latest [--project NAME] --branch NAME [--json] 최신 버전 조회
  list [--project NAME] [--branch NAME] [--limit N] [--before V] [--json]
  bump major|minor|patch|auto [--from BASE] [--write|--tag]   기준 버전 증가

설정과 저장소
  init | doctor | inspect [--field PATH|--json] | render
  store init [--target store|counter|all]        저장소 초기화
  store info --target store|counter [--json]     저장소 식별자 조회
  projects | products [--after NAME] [--limit N] [--json]
  version                                        CLI 버전 출력

제품 구성, 검증 및 내보내기
  product compose -f FILE -o LOCK                제품 구성 확정 및 잠금 파일 생성
  product publish -f LOCK --expected-sha256 HEX  검증한 구성 발행
  product get|latest|list|diff --product NAME [VERSION ...]
  verify --project NAME --version V [--mode auto|access|integrity] [--json]
  product verify --product NAME --version V [--mode auto|access|integrity] [--json]
  plugin check                                   플러그인 규약 검사(시험 환경 전용)
  export --target TARGET --project NAME|--product NAME --version V

generate, publish, product compose, product publish는 --dry-run으로 미리 볼 수 있습니다.
append --file PATH로 SHA-256과 파일 크기를 기록할 수 있습니다.
`

func (cmd *command) help() string {
	if cmd.lang == i18n.Korean {
		return helpKO
	}
	return help
}

func code(err error) string {
	for _, kind := range []error{record.Recovery, record.Unknown, record.CounterMismatch, record.StoreMismatch, record.Conflict, record.Unsupported, record.NotFound} {
		if errors.Is(err, kind) {
			return kind.Error()
		}
	}
	switch {
	case errors.Is(err, os.ErrPermission):
		return "ACCESS_DENIED"
	case errors.Is(err, record.Storage):
		return "STORE_UNAVAILABLE"
	case errors.Is(err, os.ErrNotExist):
		return "NOT_FOUND"
	default:
		return "INVALID_INPUT"
	}
}

type command struct {
	lang        i18n.Language
	out, warn   io.Writer
	json, debug bool
	exit        int
}

func Run(args []string, out, stderr io.Writer) int {
	var result bytes.Buffer
	c := command{out: &result, warn: stderr, json: slices.Contains(args, "--json")}
	err := c.execute(args)
	if err != nil {
		if c.json {
			json.NewEncoder(stderr).Encode(map[string]string{"code": code(err), "message": c.lang.Message(err)})
		} else {
			fmt.Fprintf(stderr, "%s: %v\n", code(err), c.lang.Message(err))
		}
		return 1
	}
	if _, err := result.WriteTo(out); err != nil {
		return 1
	}
	return c.exit
}

func flags(name string) *flag.FlagSet {
	f := flag.NewFlagSet(name, flag.ContinueOnError)
	f.SetOutput(io.Discard)
	return f
}

func (cmd *command) execute(args []string) error {
	global := flags("gakinn")
	configPath := global.String("config", "", "")
	global.BoolVar(&cmd.debug, "debug", false, "")
	showVersion := global.Bool("version", false, "")
	lang := global.String("lang", os.Getenv("GAKINN_LANG"), "")
	err := global.Parse(args)
	var langErr error
	cmd.lang, langErr = i18n.Parse(*lang)
	if langErr != nil {
		return langErr
	}
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(cmd.out, cmd.help())
		return nil
	}
	if err != nil {
		return err
	}
	args = global.Args()
	if *showVersion || len(args) == 1 && args[0] == "version" {
		fmt.Fprintln(cmd.out, Version)
		return nil
	}
	if len(args) == 0 || args[0] == "help" || slices.Contains(args, "--help") || slices.Contains(args, "-h") {
		fmt.Fprint(cmd.out, cmd.help())
		return nil
	}
	name, rest := args[0], args[1:]
	if name == "store" || name == "bump" || name == "product" || name == "plugin" {
		if len(rest) == 0 {
			return i18n.Errorf("missing %s subcommand", name)
		}
		name += " " + rest[0]
		rest = rest[1:]
	}
	cmd.json = cmd.json || name == "get" || name == "product get"
	if cmd.json {
		cmd.warn = io.Discard
	}
	path, err := config.Path(*configPath)
	if err != nil {
		return err
	}
	if cmd.debug {
		fmt.Fprintf(cmd.warn, cmd.lang.Text("command=%s config=%s\n"), name, path)
	}
	if name == "init" {
		return cmd.init(path, rest)
	}
	c, err := config.Load(path, *configPath != "")
	if err != nil {
		return err
	}
	c.SetLanguage(cmd.lang)
	if cmd.debug {
		for _, s := range []*plugin.Spec{c.SourcePlugin, c.BumpPlugin, c.Counter.External, c.Store.External} {
			if s != nil {
				s.Debug = cmd.warn
			}
		}
		for k, s := range c.Exporters {
			s.Debug = cmd.warn
			c.Exporters[k] = s
		}
	}
	f := flags(name)
	if name == "generate" || name == "publish" {
		f.BoolVar(&c.Preview, "dry-run", false, "")
	}
	parse := func(count int) error {
		if err := f.Parse(rest); err != nil {
			return err
		}
		if c.Preview {
			c.DryRun()
		}
		if f.NArg() != count {
			return i18n.Errorf("%s: expected %d positional argument(s)", name, count)
		}
		return nil
	}
	line := func(v string, err error) error {
		if err == nil {
			fmt.Fprintln(cmd.out, v)
		}
		return err
	}
	encode := func(v any) error { return json.NewEncoder(cmd.out).Encode(v) }
	if (name == "publish" || name == "get" || name == "latest" || name == "list") && c.Store.Type == "" {
		return errors.New("configure store: {type: file}")
	}
	switch name {
	case "generate":
		if err = parse(0); err != nil {
			return err
		}
		return line(app.Generate(c, cmd.warn))
	case "bump auto", "bump major", "bump minor", "bump patch":
		from := f.String("from", "", "")
		write := f.Bool("write", false, "")
		tag := f.Bool("tag", false, "")
		if err = parse(0); err != nil {
			return err
		}
		return line(app.Bump(path, strings.TrimPrefix(name, "bump "), *from, *write, *tag, cmd.warn, cmd.lang))
	case "append":
		var a record.Artifact
		file := f.String("file", "", "")
		f.StringVar(&a.Description, "description", "", "")
		f.StringVar(&a.HumanURI, "human-uri", "", "")
		var inputs []string
		f.Func("from", "", func(v string) error { inputs = append(inputs, v); return nil })
		f.StringVar(&a.Name, "name", "", "")
		f.StringVar(&a.Platform, "platform", "", "")
		f.StringVar(&a.Type, "type", "", "")
		f.StringVar(&a.URI, "uri", "", "")
		if err = parse(0); err != nil {
			return err
		}
		if len(inputs) > 0 && f.NFlag() > 1 {
			return errors.New("--from cannot be combined with artifact options")
		}
		if *file != "" {
			if err = verify.Attach(&a, *file); err != nil {
				return err
			}
		}
		return app.Append(c, a, inputs)
	case "publish":
		target := f.String("target-store-id", "", "")
		if err = parse(0); err != nil {
			return err
		}
		return line(app.Publish(c, *target))
	case "store info", "store init":
		def := "store"
		if name == "store init" {
			def = "all"
		}
		target := f.String("target", def, "")
		asJSON := f.Bool("json", false, "")
		if err = parse(0); err != nil {
			return err
		}
		if *target == "all" && name == "store init" {
			results := map[string]string{}
			seen := map[string]storage.Meta{}
			for _, d := range []storage.Target{c.Counter, c.Store} {
				if d.Type != "git" {
					continue
				}
				m, ok := seen[d.Remote]
				if !ok {
					var e error
					m, e = storage.Info(d, false, true)
					if e != nil {
						return i18n.Errorf("init after %v: %w", results, e)
					}
					seen[d.Remote] = m
				}
				if c.Counter.Type == "git" && d.Remote == c.Counter.Remote {
					results["counterId"] = m.CounterID
				}
				if c.Store.Type == "git" && d.Remote == c.Store.Remote {
					results["storeId"] = m.StoreID
				}
			}
			if len(results) == 0 {
				return errors.New("no Git targets")
			}
			return encode(results)
		}
		isCounter := *target == "counter"
		if *target != "store" && !isCounter {
			return errors.New("target must be store or counter")
		}
		dir := c.Store
		if !isCounter && dir.External != nil && name == "store info" {
			if c.Project == "" {
				return errors.New("external store info requires project")
			}
			meta, e := storage.ExternalInfo(dir, c.Project)
			id := meta.StoreID
			if e != nil {
				return e
			}
			if *asJSON {
				return encode(map[string]any{"storeId": id, "storageVersion": meta.Version})
			}
			return line(id, nil)
		}
		if isCounter {
			if name == "store init" && c.Counter.Type != "git" {
				return errors.New("local counter initializes on first generate")
			}
			dir = c.Counter
		}
		meta, e := storage.Info(dir, isCounter, name == "store init")
		if e != nil {
			return e
		}
		if *asJSON {
			id := meta.StoreID
			if isCounter {
				id = meta.CounterID
			}
			return encode(map[string]any{"storageVersion": meta.Version, *target + "Id": id})
		}
		if isCounter {
			return line(meta.CounterID, nil)
		}
		return line(meta.StoreID, nil)
	case "get", "latest", "list":
		project := f.String("project", c.Project, "")
		branch, before := "", ""
		limit := 20
		if name != "get" {
			f.StringVar(&branch, "branch", "", "")
		}
		if name == "list" {
			f.StringVar(&before, "before", "", "")
			f.IntVar(&limit, "limit", 20, "")
		}
		asJSON := f.Bool("json", false, "")
		n := 0
		if name == "get" {
			n = 1
		}
		if err = parse(n); err != nil {
			return err
		}
		if *project == "" {
			if root := source.Root(); root != "" {
				*project = filepath.Base(root)
			}
		}
		if !version.Name.MatchString(*project) {
			return errors.New("specify a valid --project")
		}
		switch name {
		case "get":
			r, e := storage.Get(c.Store, *project, f.Arg(0))
			if e != nil {
				return e
			}
			return encode(r)
		case "latest":
			if branch == "" {
				return errors.New("--branch required")
			}
			v, e := storage.Latest(c.Store, *project, branch)
			if e != nil {
				return e
			}
			if *asJSON {
				return encode(map[string]string{"version": v})
			}
			return line(v, nil)
		}
		if limit <= 0 {
			return errors.New("--limit must be positive")
		}
		rows, e := storage.List(c.Store, *project, branch, before, limit)
		if e != nil {
			return e
		}
		if *asJSON {
			return encode(rows)
		}
		tw := tabwriter.NewWriter(cmd.out, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, cmd.lang.Text("VERSION\tREVISION\tBRANCH\tPUBLISHED"))
		for _, row := range rows {
			rev := "-"
			if row.Revision != 0 {
				rev = fmt.Sprint(row.Revision)
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", row.Version, rev, row.Branch, row.Published.Format(time.RFC3339))
		}
		return tw.Flush()
	default:
		return cmd.more(c, name, rest)
	}
}
