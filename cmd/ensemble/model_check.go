package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"

	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/providers"
)

func modelCheck(ctx context.Context, path string, args []string, out io.Writer) error {
	usage := errors.New("use ensemble model-check TENANT/SPACE [--contact-models REVIEW_SHA256]")
	if len(args) != 1 && len(args) != 3 {
		return usage
	}
	tenant, space, found := strings.Cut(args[0], "/")
	scope := core.Scope{Tenant: tenant, Space: space}
	if !found || !scope.Valid() {
		return usage
	}
	var pin string
	if len(args) == 3 {
		if args[1] != "--contact-models" || len(args[2]) != 64 {
			return usage
		}
		pin = args[2]
	}
	cfg, err := config.Read(path)
	if err != nil {
		return errors.New("could not load a connected configuration for review")
	}
	review, err := providers.ReviewModels(ctx, cfg, scope, pin)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(review)
}
