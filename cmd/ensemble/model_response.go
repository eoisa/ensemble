package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/project"
	"github.com/eoisa/ensemble/internal/strictjson"
)

func (c apiClient) modelResponse(ctx context.Context, args []string, in io.Reader, out io.Writer) error {
	usage := errors.New("pipe one response object ID to ensemble model-response openai - or ensemble model-response anthropic -")
	if len(args) != 2 || (args[0] != "openai" && args[0] != "anthropic") || args[1] != "-" {
		return usage
	}
	b, err := io.ReadAll(io.LimitReader(in, 99))
	id := strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r")
	if err != nil || !core.ValidID(id) || !project.SafeText(id, 96) {
		return usage
	}
	q := core.ResponseQuery{Provider: args[0], SHA256: core.Digest([]byte(id))}
	body, err := json.Marshal(q)
	if err != nil {
		return usage
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	res, err := c.send(ctx, "POST", "/v1/workspaces/"+c.space+"/model-response", "application/json", body)
	if err != nil {
		return errors.New("no accessible metered response confirmed. Check the ID, workspace and administrator session")
	}
	defer res.Body.Close()
	var trace core.ResponseTrace
	if strictjson.Decode(res.Body, &trace, 256<<10) != nil || trace.ResponseQuery != q || !trace.Scope.Valid() || trace.Scope.Space != c.space ||
		len(trace.Matches) < 1 || trace.Multiple != (len(trace.Matches) > 1) || (trace.More && !trace.Multiple) {
		return errors.New("expected a matching model response trace")
	}
	return json.NewEncoder(out).Encode(trace)
}
