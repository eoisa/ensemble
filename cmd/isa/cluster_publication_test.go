//go:build linux && clusterfixture

package main

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/netip"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/staging"
)

// The gateway gets digests. Both checker claims are on other nodes.
func configureClusterPublication(t *testing.T, p *staging.Plan, w *config.Workspace) {
	t.Helper()
	var pins map[string]string
	b, err := os.ReadFile("/trial/bindings.json")
	if err != nil || json.Unmarshal(b, &pins) != nil || len(pins) != 4 ||
		p.Startup == nil || p.Publisher == nil || w.ProcessLogins == nil || w.GitHub == nil ||
		w.Sandbox == nil || w.Sandbox.Function == nil || w.Sandbox.Function.Holdout == nil {
		t.Fatal("missing publication fixture")
	}
	addr := fixtureAddress(t, "ISA_TEST_PUBLICATION")
	p.Startup.Publication = &addr
	p.Publication = []netip.Prefix{netip.PrefixFrom(addr, 32)}
	p.Publisher.Replicas = 1
	w.Sandbox.Digest = pins["verify.wasm"]
	w.Sandbox.Function.SHA256 = pins["private.json"]
	w.Sandbox.Function.Holdout.SHA256 = pins["owner.json"]
	w.Sandbox.Function.Review = pins["review"]
	w.GitHub.Files = []string{"examples/intake/setup.js"}
}

// Throwaway fixture only. No installation exists for this key.
func clusterSigningKey(t *testing.T) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
}

// Keep the publisher absent across repeated observations, including a two-second
// interval with the deployment withheld. No task worker should claim effects.
func checkClusterHandoff(t *testing.T, db *stageDatabase, p staging.Plan, read func() core.Detail) []string {
	t.Helper()
	var original []string
	check := func() {
		var count int
		if err := db.conn.QueryRow(t.Context(), "SELECT count(*) FROM pg_stat_activity WHERE usename=$1", p.Publisher.Login).Scan(&count); err != nil || count != 0 {
			t.Fatal("unexpected publisher database login", err)
		}
		m := read()
		if m.Mission.State != "publishing" || m.Counts.Accepted != 8 || m.Mission.Candidate == "" || len(m.Effects) != 4 {
			t.Fatal("missing prepared handoff")
		}
		var ids []string
		for _, e := range m.Effects {
			if e.ID == "" || slices.Contains(ids, e.ID) || e.State != "pending" || e.Attempt != "" || e.Reference != "" {
				t.Fatal("unexpected dispatch while publisher absent")
			}
			ids = append(ids, e.ID)
		}
		if original == nil {
			original = ids
		} else if !slices.Equal(ids, original) {
			t.Fatal("changed handoff")
		}
	}
	check()
	time.Sleep(2 * time.Second)
	check()
	stageFile(t, "/tmp/handoff", []byte("ready"))
	clusterWait(t, "release")
	return original
}

func checkClusterReceipt(t *testing.T, ids []string, result core.Detail) {
	t.Helper()
	if len(ids) != 4 || len(result.Effects) != 4 {
		t.Fatal("incomplete handoff")
	}
	for i, e := range result.Effects {
		if e.State != "confirmed" || e.ID != ids[i] {
			t.Fatal("changed effect, or missing confirmation")
		}
	}
	t.Log("Publisher admitted. Four original effects confirmed and all three database logins encrypted.")
}
