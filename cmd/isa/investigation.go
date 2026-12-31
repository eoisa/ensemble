package main

import (
	"context"
	"errors"
	"io"
	"strings"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
)

// No inherited provider, snapshot or authority from shell defaults.
// A delivered revision is immutable. The API checks it again on admission.
func (c apiClient) investigation(ctx context.Context, args []string, input io.Reader) (core.NewMission, error) {
	var empty core.NewMission
	if len(args) != 3 || !core.ValidID(args[0]) || !strings.HasPrefix(args[0], "mission_") || args[1] != "--device" {
		return empty, errors.New("use isa investigate MISSION --device \"Question\" (or - for stdin)")
	}
	question := args[2]
	if question == "-" {
		b, err := io.ReadAll(io.LimitReader(input, 4003))
		if err != nil {
			return empty, errors.New("could not read the question")
		}
		question = strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r")
	}
	if strings.TrimSpace(question) == "" || !project.SafeText(question, 4000) {
		return empty, errors.New("provide a non-sensitive question up to 4,000 UTF-8 bytes")
	}
	var d core.Detail
	if err := c.call(ctx, "/v1/missions/"+args[0], nil, &d); err != nil {
		return empty, err
	}
	m := d.Mission
	if m.ID != args[0] || m.State != "delivered" || m.Mode != core.Local || m.LocalModel != core.DeviceModel ||
		m.Withheld >= m.Revision || m.Generation < 1 || m.Snapshot == "" || m.BaseBudget < 1 || m.RepeatPost != "" {
		return empty, errors.New("choose an available delivered on-device mission")
	}
	ref := core.MissionRef{ID: m.ID, Revision: m.Revision, Generation: m.Generation}
	return core.NewMission{Goal: question, Mode: core.Local, LocalModel: core.DeviceModel, Snapshot: m.Snapshot,
		Deliverable: "report", Budget: m.BaseBudget, InvestigationOf: &ref}, nil
}
