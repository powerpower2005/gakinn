package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/powerpower2005/gakinn/internal/fsutil"
	"github.com/powerpower2005/gakinn/internal/i18n"
)

type Spec struct {
	Language   i18n.Language
	Debug      io.Writer
	Kind, Type string
	Timeout    time.Duration
	Options    map[string]any
}
type Info struct {
	Protocol     int              `json:"protocol"`
	Schemas      map[string][]int `json:"schemas,omitempty"`
	Kinds        []string         `json:"kinds,omitempty"`
	Capabilities []string         `json:"capabilities,omitempty"`
}
type Request struct {
	Protocol int             `json:"protocol"`
	Options  map[string]any  `json:"options"`
	Input    json.RawMessage `json:"input"`
}

var name = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_-]*$")
var ProtocolRejected = errors.New("plugin rejected protocol")
var Conflict = errors.New("plugin conflict")
var Missing = errors.New("plugin not found record")

func (s Spec) execute(op string, input, out any, protocol int) error {
	if !name.MatchString(s.Type) || !name.MatchString(s.Kind) {
		return errors.New("invalid plugin name")
	}
	if s.Timeout == 0 {
		s.Timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), s.Timeout)
	defer cancel()
	path := "gakinn-" + s.Kind + "-" + s.Type
	if s.Options == nil {
		s.Options = map[string]any{}
	}
	b, err := json.Marshal(map[string]any{"protocol": protocol, "options": s.Options, "input": input})
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, path, op)
	if s.Language == i18n.Korean {
		cmd.Env = append(os.Environ(), "GAKINN_LANG=ko")
	} else {
		cmd.Env = append(os.Environ(), "GAKINN_LANG=en")
	}
	cmd.Stdin = bytes.NewReader(b)
	start := time.Now()
	data, e := cmd.Output()
	if s.Debug != nil {
		code := -1
		if cmd.ProcessState != nil {
			code = cmd.ProcessState.ExitCode()
		}
		fmt.Fprintf(s.Debug, s.Language.Text("plugin=%s operation=%s exit=%d duration=%s\n"), path, op, code, time.Since(start).Round(time.Millisecond))
	}
	if ctx.Err() != nil {
		return i18n.Errorf("%s %s timeout", path, op)
	}
	if e != nil {
		var x *exec.ExitError
		if errors.As(e, &x) {
			if protocol != 1 && x.ExitCode() > 0 && x.ExitCode() != 3 && x.ExitCode() != 4 && len(bytes.TrimSpace(data)) == 0 && strings.Contains(strings.ToLower(string(x.Stderr)), "protocol") {
				return ProtocolRejected
			}
			switch x.ExitCode() {
			case 3:
				return Conflict
			case 4:
				return Missing
			}
			return i18n.Errorf("%s %s: %s", path, op, bytes.TrimSpace(x.Stderr))
		}
		return i18n.Errorf("%s %s: %w", path, op, e)
	}
	if out == nil && len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	if out == nil || !json.Valid(data) || bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return i18n.Errorf("%s %s: invalid output", path, op)
	}
	// Allow protocol extensions while rejecting duplicate keys and explicit
	// null schema versions before decoding historical records with defaults.
	if err := fsutil.ValidateJSON(data); err != nil {
		return i18n.Errorf("%s %s: %w", path, op, err)
	}
	return json.Unmarshal(data, out)
}
func (s Spec) Info() (Info, error) {
	var i Info
	if err := s.execute("info", struct{}{}, &i, 1); err != nil {
		return i, err
	}
	if i.Protocol != 1 {
		return i, errors.New("unsupported plugin protocol")
	}
	return i, nil
}
func (s Spec) Call(op, schema, capability string, input, out any) error {
	i, e := s.Info()
	if e != nil {
		return e
	}
	if schema != "" && (!slices.Contains(i.Schemas[schema], 1) || s.Kind == "exporter" && !slices.Contains(i.Kinds, schema)) {
		return i18n.Errorf("unsupported %s schema", schema)
	}
	if capability != "" && !slices.Contains(i.Capabilities, capability) {
		return i18n.Errorf("plugin lacks %s capability", capability)
	}
	return s.execute(op, input, out, 1)
}
func (s Spec) Check() error {
	if _, err := s.Info(); err != nil {
		return err
	}
	if err := s.execute("info", struct{}{}, &Info{}, 999); !errors.Is(err, ProtocolRejected) {
		if err != nil {
			return i18n.Errorf("expected explicit protocol rejection: %w", err)
		}
		return errors.New("plugin accepted unsupported protocol")
	}
	return nil
}
