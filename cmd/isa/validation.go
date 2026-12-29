package main

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/eoisa/isa-harness/internal/config"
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
	if len(args) > 1 || len(args) == 1 && args[0] != "--worker" {
		return errors.New("use isa validate [--worker]")
	}
	cfg, err := config.Read(path)
	if err != nil {
		return err
	}
	scope := "Configuration and account policies"
	if len(args) == 1 {
		if err := providers.Validate(cfg); err != nil {
			return err
		}
		if err := publication.Validate(cfg); err != nil {
			return err
		}
		scope = "Configuration, account policies and local worker dependencies"
	}
	_, err = fmt.Fprintf(out, "%s passed for %d workspace(s). No network or database checks were made.\n", scope, len(cfg.Workspaces))
	return err
}
