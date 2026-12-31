package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/providers"
)

func TestModelCheckCLI(t *testing.T) {
	const cfg = "../../examples/staging/publication/workspace.json"
	const scope = "acme/product"
	t.Setenv("ACME_OPENAI_TOKEN", "")
	t.Setenv("ACME_ANTHROPIC_TOKEN", "")
	var out bytes.Buffer
	if err := modelCheck(t.Context(), cfg, []string{scope}, &out); err != nil {
		t.Fatal(err)
	}
	var preview providers.ModelReview
	if json.Unmarshal(out.Bytes(), &preview) != nil || preview.Mode != "offline" || len(preview.ReviewSHA256) != 64 ||
		len(preview.Checks) != 2 || len(preview.Checks[0].Uses)+len(preview.Checks[1].Uses) != 5 ||
		strings.Contains(out.String(), "ACME_") || strings.Contains(out.String(), "Digest") {
		t.Fatal("invalid preview")
	}
	for _, args := range [][]string{nil, {"acme"}, {"acme/other"}, {"acme//product"}, {scope, "--contact-models"}, {scope, "--contact-models", ""}, {scope, "--contact-models", strings.Repeat("x", 64)}, {scope, "--contact-models", preview.ReviewSHA256}, {scope, "--live", preview.ReviewSHA256}} {
		out.Reset()
		if err := modelCheck(t.Context(), cfg, args, &out); err == nil || out.Len() != 0 {
			t.Fatal("accepted unbound metadata request", args)
		}
	}
}
