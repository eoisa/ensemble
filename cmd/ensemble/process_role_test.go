package main

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/core"
)

func TestProcessCredentials(t *testing.T) {
	c, err := config.Read("../../examples/staging/publication/workspace.json")
	if err != nil {
		t.Fatal(err)
	}
	w := &c.Workspaces[0]
	keys := []string{c.OIDC.Secret, w.GitHub.Key, "ENSEMBLE_ADMIN_URL", "ACME_OPENAI_TOKEN", "ACME_ANTHROPIC_TOKEN", "ENSEMBLE_POOL_LOGIN"}
	for _, key := range keys {
		t.Setenv(key, "")
	}
	ids := w.ProcessLogins
	for login, role := range map[string]core.ProcessRole{ids.API: core.APIProcess, ids.Tasks: core.TaskProcess, ids.Publisher: core.PublisherProcess} {
		t.Run(string(role), func(t *testing.T) {
			t.Setenv("ENSEMBLE_POOL_LOGIN", login)
			api := role == core.APIProcess
			run := func() error { return checkProcess(c, role, api, !api) }
			if err := run(); err != nil {
				t.Fatal(err)
			}
			if checkProcess(c, role, !api, api) == nil || checkProcess(c, role, false, false) == nil || checkProcess(c, core.Combined, api, !api) == nil {
				t.Fatal("command mismatch")
			}
			for _, key := range keys {
				allowed := role == core.APIProcess && key == c.OIDC.Secret || role == core.PublisherProcess && key == w.GitHub.Key || role == core.TaskProcess && strings.HasSuffix(key, "_TOKEN")
				t.Run(key, func(t *testing.T) {
					v := rand.Text()
					t.Setenv(key, v)
					err := run()
					if (err == nil) != allowed || err != nil && strings.Contains(err.Error(), v) {
						t.Fatal("incorrect process check")
					}
				})
			}
		})
	}
	if checkProcess(c, "unknown", false, true) == nil {
		t.Fatal("unknown role accepted")
	}

	tmp := t.TempDir()
	w.Sandbox.Function = nil
	w.Sandbox.TestProgress = false
	w.Sandbox.Module = filepath.Join(tmp, "checker.wasm")
	marker := []byte("\x00asm\x01\x00\x00\x00")
	stageFile(t, w.Sandbox.Module, marker)
	w.Sandbox.Digest = core.Digest(marker)
	model := map[string]string{"ACME_OPENAI_TOKEN": rand.Text(), "ACME_ANTHROPIC_TOKEN": rand.Text()}
	for name, r := range w.Routes {
		r.KeyDigest = core.Digest([]byte(model[r.Secret]))
		w.Routes[name] = r
	}
	data, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(tmp, "config.json")
	stageFile(t, path, data)
	validate := func(args ...string) error { return validateDeployment(path, args, &bytes.Buffer{}) }
	if validate() != nil || validate("--publisher") == nil || validate("--worker") == nil {
		t.Fatal("wrong uncredentialed validation")
	}
	t.Run("task-only", func(t *testing.T) {
		for k, v := range model {
			t.Setenv(k, v)
		}
		if err := validate("--worker"); err != nil {
			t.Fatal(err)
		}
		if validate("--publisher") == nil {
			t.Fatal("model account validated as publisher")
		}
	})
	t.Run("publication-only", func(t *testing.T) {
		key, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv(w.GitHub.Key, string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})))
		if err := os.Remove(w.Sandbox.Module); err != nil {
			t.Fatal(err)
		}
		if err := validate("--publisher"); err != nil {
			t.Fatal(err)
		}
		if validate("--worker") == nil {
			t.Fatal("publication key validated as task account")
		}
	})
}

func TestProcessRotation(t *testing.T) {
	c, err := config.Read("../../examples/staging/publication/workspace.json")
	if err != nil {
		t.Fatal(err)
	}
	w := &c.Workspaces[0]
	d := c.Installation()[0]
	policy, binding := d.Digest, w.Binding()
	w.ProcessLogins.API = "ensemble_pool_api_b"
	if c.Installation()[0].Digest == policy || w.Binding() != binding {
		t.Fatal("rotation must fence old processes while preserving separation")
	}
	w.ProcessLogins = nil
	if w.Binding() == binding {
		t.Fatal("removed split without changing destination binding")
	}
}

func TestSeparateWorkerGroups(t *testing.T) {
	t.Setenv("ENSEMBLE_WORKER_GROUP", "")
	if workerGroup(core.TaskProcess) != "tasks" || workerGroup(core.PublisherProcess) != "publisher" || workerGroup(core.Combined) != "default" {
		t.Fatal("hints cross process roles")
	}
	t.Setenv("ENSEMBLE_WORKER_GROUP", "approved_group")
	if workerGroup(core.PublisherProcess) != "approved_group" {
		t.Fatal("lost explicit consumer group")
	}
}
