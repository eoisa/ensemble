package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/intake"
	"github.com/eoisa/ensemble/internal/publication"
	"github.com/eoisa/ensemble/internal/strictjson"
)

func githubCheck(ctx context.Context, path string, args []string, out io.Writer) error {
	return githubReview(ctx, path, args, out, false)
}

func githubReview(ctx context.Context, path string, args []string, out io.Writer, delivered bool) error {
	usage := errors.New("use ensemble github-check TENANT/SPACE RECEIPT.json [--contact-github REVIEW_SHA256]")
	if delivered {
		usage = errors.New("use ensemble github-audit TENANT/SPACE RECORD.json [--contact-github REVIEW_SHA256]")
	}
	if len(args) != 2 && len(args) != 4 {
		return usage
	}
	tenant, space, found := strings.Cut(args[0], "/")
	scope := core.Scope{Tenant: tenant, Space: space}
	if !found || !scope.Valid() {
		return usage
	}
	pin := ""
	if len(args) == 4 {
		if args[2] != "--contact-github" || len(args[3]) != 64 {
			return usage
		}
		pin = args[3]
	}
	raw, err := snapshotInput(args[1])
	if err != nil {
		return err
	}
	var receipt intake.Receipt
	var record core.GitHubRecord
	if delivered {
		if strictjson.Decode(bytes.NewReader(raw), &record, 4<<20) != nil {
			return errors.New("expected the JSON record from ensemble github-record")
		}
	} else if strictjson.Decode(bytes.NewReader(raw), &receipt, 4<<20) != nil {
		return errors.New("expected the JSON receipt from ensemble snapshot prepare --out or ensemble snapshot check")
	}
	cfg, err := config.Read(path)
	if err != nil {
		return errors.New("could not load a connected configuration for review")
	}
	if delivered {
		result, err := publication.AuditPublication(ctx, cfg, scope, record, pin)
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(result)
	}
	result, err := publication.ReviewDestination(ctx, cfg, scope, receipt, pin)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(result)
}

func (c apiClient) gitHubRecord(ctx context.Context, mission string, out io.Writer) error {
	if !core.ValidID(mission) {
		return errors.New("expected a mission ID")
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	res, err := c.request(ctx, "GET", "/v1/missions/"+mission+"/github-record", nil)
	if err != nil {
		return errors.New("could not export this publication as a workspace administrator")
	}
	defer res.Body.Close()
	var r core.GitHubRecord
	if strictjson.Decode(res.Body, &r, 4<<20) != nil || r.Mission != mission || !r.Scope.Valid() || r.Scope.Space != c.space || r.Record != r.Digest() {
		return errors.New("expected an intact GitHub record for this mission")
	}
	return json.NewEncoder(out).Encode(r)
}
