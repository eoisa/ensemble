package main

import (
	"errors"
	"io"
	"strings"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
)

// Keep a reply human-only unless a single, explicit option precedes
// the thread ID. Never parse flags inside the text or the stdin body.
func parseReply(args []string, input io.Reader) (string, core.NewPost, error) {
	var p core.NewPost
	usage := errors.New("use isa reply [--audience members|local|openai|anthropic|models|all] THREAD TEXT|-")
	if len(args) >= 2 && args[0] == "--audience" {
		switch args[1] {
		case "members":
		case "local", "openai", "anthropic", "models":
			p.AllowAgents = true
			p.Route = args[1]
		case "all":
			p.AllowAgents = true
		default:
			return "", core.NewPost{}, usage
		}
		args = args[2:]
	}
	if len(args) < 2 || !core.ValidID(args[0]) {
		return "", core.NewPost{}, usage
	}
	p.Intent = "finding"
	p.Text = strings.Join(args[1:], " ")
	if p.Text == "-" {
		b, err := io.ReadAll(io.LimitReader(input, 3003))
		if err != nil {
			return "", core.NewPost{}, err
		}
		p.Text = strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r")
	}
	if strings.TrimSpace(p.Text) == "" || !project.SafeText(p.Text, 3000) {
		return "", core.NewPost{}, core.ErrInvalid
	}
	return args[0], p, nil
}
