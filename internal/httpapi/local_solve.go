package httpapi

import (
	"bytes"
	"regexp"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
	"github.com/eoisa/isa-harness/internal/strictjson"
)

// A reviewer sends only the selected snapshot. The private comparison,
// other areas and local file locations stay in the browser. The service
// receives no caller-selected tools, routes, publication or forum grants.
type localSolve struct {
	Goal    string `json:"goal"`
	SHA256  string `json:"sha256"`
	Binding string `json:"binding"`
	Source  []byte `json:"source"`
}

var gitRevision = regexp.MustCompile(`^[0-9a-f]{40}$`)

func (s *Server) startLocalSolve(t *core.Tx, _ string, in localSolve) (core.Receipt, error) {
	if !s.Config.Demo || s.DeviceBinding == "" || in.Binding != s.DeviceBinding || !t.Actor.Admin() {
		return core.Receipt{}, core.ErrDenied
	}
	var source project.Submission
	// Preserve the exact bytes (including the trailing newline). This is
	// subject to the same 4 MiB HTTP limit including the base64 envelope.
	if len(in.Source) == 0 || in.SHA256 != core.Digest(in.Source) ||
		strictjson.Decode(bytes.NewReader(in.Source), &source, 4<<20) != nil ||
		source.Checks == nil || !gitRevision.MatchString(source.Base) {
		return core.Receipt{}, core.ErrInvalid
	}
	// Both writes and the command receipt commit in the same transaction.
	// A rejected goal must leave no extra workspace source behind.
	imported, err := t.ImportSubmission(source)
	if err != nil {
		return core.Receipt{}, err
	}
	return t.Create(core.NewMission{
		Mode: core.Local, Goal: in.Goal, Snapshot: imported.ID, Deliverable: "change",
		LocalModel: core.DeviceModel, Binding: s.DeviceBinding, Forum: true, TeamOnly: true,
	})
}
