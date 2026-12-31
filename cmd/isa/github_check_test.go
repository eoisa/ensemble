package main

import (
	"bytes"
	"encoding/json"
	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"net/http"
	"net/http/httptest"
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

func TestGitHubRecordAndAudit(t *testing.T) {
	const name = "../../examples/staging/publication/workspace.json"
	const scope = "acme/product"
	cfg, err := config.Read(name)
	if err != nil {
		t.Fatal(err)
	}
	w := cfg.Workspaces[0]
	r := core.GitHubRecord{Scope: w.Scope, Mission: "mission_test", Revision: 2, Snapshot: w.GitHub.Snapshot, Binding: w.Binding(), Paths: w.GitHub.Files,
		Base:    core.GitHubCommit{Commit: strings.Repeat("a", 40), Files: strings.Repeat("1", 64)},
		Commits: []core.GitHubCommit{{Commit: strings.Repeat("b", 40), Files: strings.Repeat("2", 64)}},
		Pull:    "https://github.com/acme/delivery/pull/42", Comment: "https://github.com/acme/delivery/issues/5#issuecomment-9007199254740993"}
	r.Record = r.Digest()
	raw, _ := json.Marshal(r)
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != "GET" || req.URL.String() != "/v1/missions/mission_test/github-record" || req.Header.Get("Authorization") != "Bearer test" {
			t.Error("wrong request")
		}
		w.Write(raw)
	}))
	defer endpoint.Close()
	c := apiClient{endpoint.URL, "product", "test"}
	var out bytes.Buffer
	if err := c.gitHubRecord(t.Context(), r.Mission, &out); err != nil || !bytes.Equal(bytes.TrimSpace(out.Bytes()), raw) {
		t.Fatal("export", err)
	}
	fp := filepath.Join(t.TempDir(), "record.json")
	if err := os.WriteFile(fp, out.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	var preview publication.PublicationAudit
	if err := githubReview(t.Context(), name, []string{scope, fp}, &out, true); err != nil || json.Unmarshal(out.Bytes(), &preview) != nil || preview.Mode != "offline" || preview.Record != r.Record || preview.Comment != r.Comment || preview.TokenRevoked || preview.Head != r.Commits[0].Commit || len(preview.Confirmation) != 64 || strings.Contains(out.String(), "ACME_GITHUB") {
		t.Fatal("preview", err)
	}
	for _, args := range [][]string{nil, {scope}, {scope, fp, "--live", preview.Confirmation}, {scope, fp, "--contact-github", ""}, {scope, fp, "--contact-github", r.Record}, {"acme/other", fp}, {"acme", fp}, {scope, fp + "missing"}} {
		out.Reset()
		if err := githubReview(t.Context(), name, args, &out, true); err == nil || out.Len() != 0 || strings.Contains(err.Error(), fp) {
			t.Fatal("audit accepted invalid input", err)
		}
	}
	c.space = "else"
	if err := c.gitHubRecord(t.Context(), r.Mission, &out); err == nil || out.Len() != 0 {
		t.Fatal("exported other space")
	}
	bad := append([]byte(`{"mission":"secret-file-detail",`), raw[1:]...)
	if err := os.WriteFile(fp, bad, 0600); err != nil {
		t.Fatal(err)
	}
	if err := githubReview(t.Context(), name, []string{scope, fp}, &out, true); err == nil || strings.Contains(err.Error(), "secret-file-detail") {
		t.Fatal("ambiguous record", err)
	}
}
