package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/intake"
	"github.com/eoisa/isa-harness/internal/publication"
	"github.com/eoisa/isa-harness/internal/strictjson"
)

func githubCheck(ctx context.Context, path string, args []string, out io.Writer) error {
	usage := errors.New("use isa github-check TENANT/SPACE RECEIPT.json [--contact-github REVIEW_SHA256]")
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
	if strictjson.Decode(bytes.NewReader(raw), &receipt, 4<<20) != nil {
		return errors.New("expected the JSON receipt from isa snapshot prepare --out or isa snapshot check")
	}
	cfg, err := config.Read(path)
	if err != nil {
		return errors.New("could not load a connected configuration for review")
	}
	result, err := publication.ReviewDestination(ctx, cfg, scope, receipt, pin)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(result)
}
