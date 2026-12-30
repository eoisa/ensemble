package sandbox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
)

type toolWriter struct {
	data      bytes.Buffer
	excessive bool
}

func (w *toolWriter) Write(data []byte) (int, error) {
	if w.data.Len()+len(data) > 1024 {
		w.excessive = true
		return 0, errors.New("output limit")
	}
	return w.data.Write(data)
}

func (w *toolWriter) counts(s core.ToolSpec, input []byte) (*core.ToolResult, error) {
	var numbers []*int64
	if w.excessive || json.Unmarshal(w.data.Bytes(), &numbers) != nil || len(numbers) != len(s.Fields) {
		return nil, core.ErrDenied
	}
	r := &core.ToolResult{ID: s.Digest(), Input: core.Digest(input)}
	for _, n := range numbers {
		if n == nil {
			return nil, core.ErrDenied
		}
		r.Values = append(r.Values, *n)
	}
	if _, err := s.Format(*r); err != nil {
		return nil, err
	}
	return r, nil
}

func toolBytes(c config.Tool) ([]byte, error) {
	if !c.Spec.Valid() {
		return nil, core.ErrDenied
	}
	return readModule(config.Sandbox{Module: c.Program, Digest: c.Spec.Module, Snapshot: c.Spec.Snapshot})
}

func ValidateTool(c config.Tool) error {
	_, err := toolBytes(c)
	return err
}

// Analyze creates a new WASI instance per approved call. The only input is
// the canonical JSON map of approved text files on stdin. Leave the file
// system, arguments, environment and stderr unconfigured. Discard guest
// diagnostic text, even when it fails, and never evaluate it as an action.
func Analyze(ctx context.Context, c config.Tool, j core.Job, approve core.DispatchGate) core.Outcome {
	input, err := j.ToolInput(c.Spec)
	if err != nil || approve == nil {
		return core.Outcome{Failure: "Analysis inputs did not match the grant"}
	}
	code, err := toolBytes(c)
	if err != nil {
		return core.Outcome{Failure: "The approved analysis program changed or is unavailable"}
	}
	if approve(nil) != nil {
		return core.Outcome{Failure: "Analysis dispatch declined"}
	}
	limit, cancel := context.WithTimeout(ctx, core.ToolSeconds*time.Second)
	defer cancel()
	runtime := wazero.NewRuntimeWithConfig(limit, wazero.NewRuntimeConfigInterpreter().WithMemoryLimitPages(core.ToolMemoryMiB*16).WithCloseOnContextDone(true))
	defer runtime.Close(context.Background())
	if _, err := wasi_snapshot_preview1.Instantiate(limit, runtime); err != nil {
		return core.Outcome{Failure: "Analysis runtime unavailable"}
	}
	var output toolWriter
	_, err = runtime.InstantiateWithConfig(limit, code, wazero.NewModuleConfig().WithStdin(bytes.NewReader(input)).WithStdout(&output))
	if limit.Err() != nil {
		return core.Outcome{Failure: "Analysis cancelled or time limit reached"}
	}
	if err != nil {
		return core.Outcome{Failure: "Analysis program did not complete successfully"}
	}
	results, err := output.counts(c.Spec, input)
	if err != nil {
		return core.Outcome{Failure: "Analysis did not return the approved counts"}
	}
	return core.Outcome{Action: core.Action{Kind: "counts"}, Tool: results}
}
