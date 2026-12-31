package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/intake"
	"github.com/eoisa/isa-harness/internal/publication"
)

func TestGitHubCheck(t *testing.T) {
	const cfg = "../../examples/staging/publication/workspace.json"
	const scope = "acme/product"
	dir := t.TempDir()
	fp := filepath.Join(dir, "review.json")
	t.Setenv("ACME_GITHUB", "never use this value for a preview")
	r := intake.Receipt{Base: strings.Repeat("a", 40), FilesDigest: strings.Repeat("b", 64), Action: "created", Bytes: 352, SHA256: strings.Repeat("c", 64), Files: []intake.File{{Path: "src/invite.js", Bytes: 22, SHA256: strings.Repeat("d", 64)}}}
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(fp, b, 0600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	var view publication.DestinationReview
	if err = githubCheck(t.Context(), cfg, []string{scope, fp}, &out); err != nil || json.Unmarshal(out.Bytes(), &view) != nil || view.Mode != "offline" || view.Repository != "acme/delivery" || view.Snapshot != "src_example" || view.Commit != r.Base || view.Files != 1 || view.Selection != r.SHA256 || view.FilesDigest != r.FilesDigest || len(view.Confirmation) != 64 || strings.Contains(out.String(), "ACME_GITHUB") || strings.Contains(out.String(), "src/invite.js") {
		t.Fatal("bad preview", err, view)
	}
	for _, args := range [][]string{nil, {scope}, {scope, fp, "--live", view.Confirmation}, {scope, fp, "--contact-github", ""}, {scope, fp, "--contact-github", r.SHA256}, {scope, fp, "--contact-github", view.Confirmation}, {"acme/other", fp}, {"acme", fp}, {scope, fp + "missing"}} {
		out.Reset()
		err = githubCheck(t.Context(), cfg, args, &out)
		if err == nil || out.Len() != 0 || strings.Contains(err.Error(), dir) || strings.Contains(err.Error(), "never use") {
			t.Fatal("failed command disclosed input or returned success", err)
		}
	}
	if err = os.WriteFile(fp, append([]byte(`{"base":"secret-file-detail",`), b[1:]...), 0600); err != nil {
		t.Fatal(err)
	}
	if err = githubCheck(t.Context(), cfg, []string{scope, fp}, &out); err == nil || strings.Contains(err.Error(), "secret-file-detail") {
		t.Fatal("duplicate key", err)
	}
}
