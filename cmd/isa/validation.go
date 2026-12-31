package main

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/providers"
	"github.com/eoisa/isa-harness/internal/publication"
)

// Never use command arguments for keys, echo an input on failure or send the
// digest to a network service. Accept just one final line ending from a pipe.
func keyDigest(in io.Reader, out io.Writer) error {
	data, err := io.ReadAll(io.LimitReader(in, 8195))
	if err != nil {
		return errors.New("could not read model key")
	}
	key := string(data)
	if strings.HasSuffix(key, "\n") {
		key = strings.TrimSuffix(strings.TrimSuffix(key, "\n"), "\r")
	}
	sum, ok := config.ModelKeyDigest(key)
	if !ok {
		return errors.New("expected one nonempty printable model key without whitespace")
	}
	_, err = fmt.Fprintln(out, sum)
	return err
}

func validateDeployment(path string, args []string, out io.Writer) error {
	if len(args) > 1 || len(args) == 1 && args[0] != "--worker" && args[0] != "--publisher" {
		return errors.New("use isa validate [--worker|--publisher]")
	}
	cfg, err := config.Read(path)
	if err != nil {
		return err
	}
	if err := publication.ValidateDestinations(cfg); err != nil {
		return err
	}
	scope := "Configuration and account policies"
	if len(args) == 1 {
		role := core.Combined
		if len(cfg.Workspaces) == 1 && cfg.Workspaces[0].ProcessLogins != nil {
			role = core.TaskProcess
			if args[0] == "--publisher" {
				role = core.PublisherProcess
			}
		} else if args[0] == "--publisher" {
			return errors.New("a separate publisher requires processLogins")
		}
		if err := checkProcess(cfg, role, false, true); err != nil {
			return err
		}
		if role != core.PublisherProcess {
			if err := providers.Validate(cfg); err != nil {
				return err
			}
		}
		if role != core.TaskProcess {
			if err := publication.Validate(cfg); err != nil {
				return err
			}
		}
		scope = "Configuration, account policies and local worker dependencies"
		if role == core.PublisherProcess {
			scope = "Configuration and local publisher dependencies"
		}
		if role == core.TaskProcess {
			scope = "Configuration and local task worker dependencies"
		}
	}
	_, err = fmt.Fprintf(out, "%s passed for %d workspace(s). No network or database checks were made.\n", scope, len(cfg.Workspaces))
	return err
}
