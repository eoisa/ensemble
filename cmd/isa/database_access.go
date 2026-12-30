package main

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"io"
	"os"
)

func databaseAccess(ctx context.Context, args []string, out io.Writer) error {
	if !(len(args) == 3 && (args[0] == "allow" || args[0] == "revoke") || len(args) == 2 && args[0] == "show") {
		return errors.New("use isa db-access allow|revoke LOGIN CASE or isa db-access show LOGIN")
	}
	admin := os.Getenv("ISA_ADMIN_URL")
	if admin == "" {
		return errors.New("set ISA_ADMIN_URL for offline database access management")
	}
	var deploy *core.Deployment
	if args[0] == "allow" {
		path := os.Getenv("ISA_CONFIG")
		if path == "" {
			return errors.New("set ISA_CONFIG to a file with exactly one deployed workspace")
		}
		c, err := config.Read(path)
		if err != nil {
			return err
		}
		scopes := c.Installation()
		if len(scopes) != 1 {
			return errors.New("a dedicated database login requires exactly one workspace")
		}
		deploy = &scopes[0]
	}
	var ref string
	if len(args) == 3 {
		ref = args[2]
	}
	r, err := core.PoolAccess(ctx, admin, args[0], args[1], ref, deploy)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(r)
}
