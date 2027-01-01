package voice

import (
	"bytes"
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWAV(t *testing.T) {
	raw := bytes.Repeat([]byte{0, 1}, 16000)
	b := WAV(raw)
	if len(b) != 32044 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WAVE" || binary.LittleEndian.Uint32(b[24:]) != 16000 || !bytes.Equal(b[44:], raw) {
		t.Fatal("invalid 16kHz mono WAV")
	}
}
func TestLocalTranscription(t *testing.T) {
	path, err := filepath.Abs("../../scripts/test-transcriber")
	if err != nil {
		t.Fatal(err)
	}
	transcribe, err := LocalWhisper(path, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ENSEMBLE_TEST_DO_NOT_FORWARD", "test")
	if _, err = LocalWhisper("bin", path); err == nil {
		t.Fatal("accepted relative binary")
	}
	if _, err = LocalWhisper(path, path+"missing"); err == nil {
		t.Fatal("accepted missing model")
	}
	text, err := transcribe(t.Context(), bytes.Repeat([]byte{0, 2}, 64000))
	if err != nil || text != "Make onboarding better" {
		t.Fatalf("transcribe %q: %v", text, err)
	}
	text, err = transcribe(t.Context(), make([]byte, 32000))
	if text != "" || err != nil {
		t.Fatal("no silent output", err)
	}
	tool := filepath.Join(t.TempDir(), "tool")
	if err := os.WriteFile(tool, []byte("#!/bin/sh\ncat >/dev/null\nif [ -n \"$ENSEMBLE_TEST_DO_NOT_FORWARD\" ]; then exit 2; fi\necho safe\n"), 0700); err != nil {
		t.Fatal(err)
	}
	fn, err := LocalWhisper(tool, path)
	if err != nil {
		t.Fatal(err)
	}
	out, err := fn(t.Context(), make([]byte, 1024))
	if err != nil || out != "safe" {
		t.Fatal("command isolation failed", err)
	}
}
func TestRejectMalformedOffers(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	r := Relay{Root: ctx, Local: true, Transcribe: func(context.Context, []byte) (string, error) { t.Fatal("untrusted audio accepted"); return "", nil }}
	for _, sdp := range []string{"", "m=audio 0", "v=0\nm=application 2", "v=0\r\nm=application 0\r\nm=video 0\r\n", strings.Repeat("x", 32769)} {
		if _, err := r.Answer("actor", "first", sdp, func(context.Context) bool { return true }); err == nil {
			t.Fatal("accepted invalid offer")
		}
	}
	if len(r.active) != 0 {
		t.Fatal("malformed request consumed a slot")
	}
}

func TestEndCannotCancelAnotherSession(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	current := &slot{"new", cancel}
	r := Relay{active: map[string]*slot{"me": current}}
	r.End("other", "new")
	r.End("me", "old")
	r.remove("me", &slot{"old", func() {}})
	if ctx.Err() != nil || r.active["me"] != current {
		t.Fatal("stale release closed a new session")
	}
	r.End("me", "new")
	if ctx.Err() == nil || len(r.active) != 0 {
		t.Fatal("release did not end session")
	}
}
