package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/strictjson"
)

func retirement(ctx context.Context, args []string, out io.Writer) error {
	url := os.Getenv("ENSEMBLE_ADMIN_URL")
	if url == "" {
		return errors.New("set ENSEMBLE_ADMIN_URL for offline retirement review")
	}
	var result any
	var err error
	switch {
	case len(args) == 3 && args[0] == "inventory":
		result, err = core.InspectRetirement(ctx, url, core.Scope{Tenant: args[1], Space: args[2]})
	case len(args) == 5 && args[0] == "verify" && args[3] == "--proof":
		result, err = core.VerifyRetirement(ctx, url, core.Scope{Tenant: args[1], Space: args[2]}, args[4])
	case len(args) == 2 && args[0] == "plan", len(args) == 4 && args[0] == "apply" && args[2] == "--approve":
		file, e := os.Open(args[1])
		if e != nil {
			return e
		}
		defer file.Close()
		var review core.RetirementReview
		if e = strictjson.Decode(file, &review, 1<<16); e != nil || !review.Valid() {
			return errors.New("provide a complete workspace retirement review")
		}
		if args[0] == "plan" {
			result, err = core.PlanRetirement(ctx, url, review)
		} else {
			result, err = core.ApplyRetirement(ctx, url, review, args[3])
		}
	default:
		return errors.New("use ensemble retirement inventory TENANT SPACE, plan REVIEW.json, apply REVIEW.json --approve DIGEST or verify TENANT SPACE --proof DIGEST")
	}
	if err != nil {
		var conn *pgconn.ConnectError
		var db *pgconn.PgError
		if errors.As(err, &conn) || errors.As(err, &db) {
			return errors.New("offline database operation failed. Keep the database isolated and verify the receipt before any retry")
		}
		return err
	}
	return json.NewEncoder(out).Encode(result)
}
