package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
)

func toolExample(args []string, out io.Writer) error {
	if len(args) != 2 || args[0] != "example" {
		return errors.New("use isa tools example PROGRAM.wasm")
	}
	name, err := filepath.Abs(args[1])
	if err != nil {
		return err
	}
	meta, err := os.Stat(name)
	if err != nil || !meta.Mode().IsRegular() || meta.Size() > 32<<20 {
		return errors.New("choose the regular WASI activation module")
	}
	f, err := os.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, (32<<20)+1))
	if err != nil || len(b) < 8 || len(b) > 32<<20 || string(b[:8]) != "\x00asm\x01\x00\x00\x00" {
		return errors.New("invalid WASI header or length")
	}
	p := config.ActivationExample(name, core.Digest(b))
	if !(p.Spec.Valid()) {
		return errors.New("invalid activation tool definition")
	}
	return json.NewEncoder(out).Encode(p)
}

func reviewableRequest(m core.Mission, id, post string) bool {
	c := m.CrossCheck
	return m.ID == id && m.State == "delivered" && !m.Publish && m.Withheld < m.Revision && m.Forum && c != nil &&
		c.State == "proposed" && c.Revision == m.Revision && c.Origin == id && c.Thread == m.Topic && c.Post == post && core.ValidID(c.Original)
}
