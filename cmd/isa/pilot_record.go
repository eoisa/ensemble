package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"time"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/strictjson"
)

func (c apiClient) pilotRecord(ctx context.Context, mission string, out io.Writer) error {
	if !core.ValidID(mission) {
		return errors.New("expected a mission ID")
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	res, err := c.request(ctx, "GET", "/v1/missions/"+mission+"/pilot-record", nil)
	if err != nil {
		return errors.New("could not export this delivery as a workspace administrator")
	}
	defer res.Body.Close()
	var r core.PilotRecord
	if strictjson.Decode(res.Body, &r, 4<<20) != nil || r.GitHub.Mission != mission ||
		r.GitHub.Scope.Space != c.space || !r.Consistent() {
		return errors.New("expected an intact pilot record for this mission")
	}
	return json.NewEncoder(out).Encode(r)
}
