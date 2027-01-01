package sandbox

import (
	"bytes"
	"context"
	"encoding/json"
	"testing/fstest"
	"time"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
	"github.com/eoisa/isa-harness/internal/strictjson"
	"github.com/tetratelabs/wazero"
)

// SampleFunction is an optional observation on a builder's read of the
// original source. Send no suite, digest, candidate, context or other file.
// Unavailable samples cannot confer verification or timing credit.
func SampleFunction(ctx context.Context, c config.Sandbox, j core.Job, path string) string {
	info, valid := j.Mission.BuilderCheck(j.Task)
	if !valid || j.Checks != nil || j.Task.Role != "builder" || !j.Task.Grant.Read || !j.Task.Grant.Edit || j.Task.Provider != "local/"+core.DeviceModel ||
		j.Mission.DeviceChecker() != "local/wasi-function-checker" || j.Mission.Snapshot != j.Snapshot.ID || j.Snapshot.ID != c.Snapshot || j.Reservation != 0 ||
		!c.TestProgress || path != info.Path || !project.Modifiable(path) || j.Snapshot.Validate() != nil {
		return ""
	}
	if info.ObjectInput {
		return "The entry takes one object. Numeric and text probes were skipped. Use the source and product brief to review the fields."
	}
	src, ok := j.Snapshot.Files[path]
	if !ok || len(src) > 3200 {
		return ""
	}
	deadline, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	r, module, err := openChecker(deadline, c)
	if err != nil {
		return ""
	}
	defer r.Close(context.Background())
	data, err := json.Marshal(struct{ Path, Function string }{path, info.Function})
	if err != nil {
		return ""
	}
	fs := fstest.MapFS{path: {Data: []byte(src), Mode: 0444}}
	var out limited
	cfg := wazero.NewModuleConfig().WithName("").WithArgs("verify", "sample").WithFS(fs).WithStdin(bytes.NewReader(data)).WithStdout(&out)
	v, err := r.InstantiateModule(deadline, module, cfg)
	if v != nil {
		_ = v.Close(ctx)
	}
	if err != nil {
		return ""
	}
	var view struct {
		Samples string `json:"samples"`
	}
	if strictjson.Decode(bytes.NewReader(out.Bytes()), &view, 8192) != nil || view.Samples == "" || !project.SafeText(view.Samples, 480) {
		return ""
	}
	return "Sampled current behavior of " + info.Function + " on generated inputs. Expected values are unknown. " + view.Samples
}
