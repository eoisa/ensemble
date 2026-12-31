package main

import (
	"errors"
	"io"
	"strconv"
	"strings"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
)

// The revision and generation must come from the stop the human read. Looking
// them up here could silently submit a reply to a later request.
func parseClarification(args []string, input io.Reader) (core.Control, error) {
	var c core.Control
	usage := errors.New("use isa clarify MISSION --revision N --generation N \"Missing detail\" (or - for stdin)")
	if len(args) != 5 || args[0] != "--revision" || args[2] != "--generation" {
		return c, usage
	}
	revision, revErr := strconv.Atoi(args[1])
	generation, genErr := strconv.Atoi(args[3])
	if revErr != nil || genErr != nil || revision <= 0 || generation <= 0 {
		return c, usage
	}
	text := args[4]
	if text == "-" {
		b, err := io.ReadAll(io.LimitReader(input, 2003))
		if err != nil {
			return c, errors.New("could not read the clarification")
		}
		text = strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r")
	}
	if strings.TrimSpace(text) == "" || !project.SafeText(text, 2000) {
		return c, errors.New("provide a non-sensitive clarification up to 2,000 UTF-8 bytes")
	}
	return core.Control{Action: "clarify", Revision: revision, Generation: generation, Text: text}, nil
}
