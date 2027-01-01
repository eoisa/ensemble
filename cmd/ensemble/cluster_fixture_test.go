//go:build linux && clusterfixture

// This file is compiled only into the isolated Kubernetes test image.
// The actual deployments use the unmodified /ensemble executable.
package main

import (
	"bytes"
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/staging"
	"github.com/eoisa/ensemble/internal/testkit"
	"github.com/eoisa/ensemble/internal/workset"
)

func fixtureAddress(t *testing.T, name string) netip.Addr {
	t.Helper()
	address, err := netip.ParseAddr(os.Getenv(name))
	if err != nil || !netip.MustParsePrefix("10.244.0.0/16").Contains(address) {
		t.Fatal("not a fixture address", name)
	}
	return address
}

func TestDisposableCluster(t *testing.T) {
	role := os.Getenv("ENSEMBLE_FIXTURE_ROLE")
	if role == "" {
		t.Skip("only inside the disposable cluster")
	}
	if _, err := os.Stat("/var/run/secrets/kubernetes.io/serviceaccount/token"); !os.IsNotExist(err) {
		t.Fatal("unexpected Kubernetes token")
	}
	own := fixtureAddress(t, "ENSEMBLE_POD_IPV4")
	switch role {
	case "gate-api", "gate-worker", "gate-publisher":
		pub := ""
		if os.Getenv("ENSEMBLE_TEST_PUBLICATION") != "" {
			pub = fixtureAddress(t, "ENSEMBLE_TEST_PUBLICATION").String()
		}
		clusterAdmission(t, role, fixtureAddress(t, "ENSEMBLE_TEST_ISSUER").String(), fixtureAddress(t, "ENSEMBLE_TEST_PROVIDER").String(), pub)
	case "gateway":
		runClusterGateway(t, own)
	case "provider", "publication":
		listener, err := net.Listen("tcp4", own.String()+":443")
		if err != nil {
			t.Fatal(err)
		}
		defer listener.Close()
		// Reachability canary only. No protocol, credentials or provider requests.
		for {
			conn, err := listener.Accept()
			if err != nil {
				t.Fatal(err)
			}
			conn.Close()
		}
	case "api", "worker", "publisher", "control", "wrong-namespace", "wrong-label":
		clusterReachability(t, role)
	default:
		t.Fatal("unknown cluster fixture")
	}
}

func clusterReachability(t *testing.T, role string) {
	issuer := fixtureAddress(t, "ENSEMBLE_TEST_ISSUER").String()
	canary := fixtureAddress(t, "ENSEMBLE_TEST_PROVIDER").String()
	// All destinations are our own test pods in the temporary cluster.
	// Require positive controls in the same pod as the denials. A process
	// crash, a failed lookup or a general network outage is never a pass.
	type target struct {
		name, addr string
		allowed    bool
	}
	external := role == "control" || strings.HasPrefix(role, "wrong-")
	cases := []target{
		{"OIDC", issuer + ":443", role == "api" || external},
		{"provider", canary + ":443", role == "worker" || external},
	}
	if os.Getenv("ENSEMBLE_TEST_PUBLICATION") != "" {
		pub := fixtureAddress(t, "ENSEMBLE_TEST_PUBLICATION").String()
		cases = append(cases, target{"publication", pub + ":443", role == "publisher" || external})
	}
	site := testSite(t)
	if external {
		cases = append(cases, target{"API", site.service(), role == "control"})
	}
	if site.other != "" {
		// The other gateway's own control must reach that service.
		// Roles must be able to reach their own DB on the actual test port.
		if role == "control" {
			cases = append(cases, target{"peer-API", site.peerService(), false})
		}
		if !external {
			peer := fixtureAddress(t, "ENSEMBLE_PEER_ISSUER").String()
			provider := fixtureAddress(t, "ENSEMBLE_PEER_PROVIDER").String()
			if peer == issuer || provider == canary {
				t.Fatal("shared endpoint")
			}
			cases = append(cases,
				target{"database", issuer + ":" + fixturePort(t, "ENSEMBLE_TEST_DB_PORT"), true},
				target{"peer-database", peer + ":" + fixturePort(t, "ENSEMBLE_PEER_DB_PORT"), false},
				target{"peer-OIDC", peer + ":443", false},
				target{"peer-provider", provider + ":443", false},
			)
		}
	}
	for round := 1; round <= 2; round++ {
		for _, test := range cases {
			c, err := net.DialTimeout("tcp4", test.addr, 1800*time.Millisecond)
			if c != nil {
				c.Close()
			}
			if (err == nil) != test.allowed {
				t.Fatalf("%s to %s expected allowed=%t, observed %v", role, test.name, test.allowed, err)
			}
			if !test.allowed {
				if e, ok := err.(net.Error); !ok || !e.Timeout() {
					t.Fatalf("%s to %s did not time out: %v", role, test.name, err)
				}
				if e, ok := err.(*net.OpError); !ok || e.Addr == nil {
					t.Fatalf("%s to %s failed before dialing", role, test.name)
				}
			}
			t.Logf("%s to %s allowed=%t round=%d", role, test.name, test.allowed, round)
		}
	}
}

func clusterIdentity(t *testing.T, addr netip.Addr, db *stageDatabase, origin string) *testkit.Identity {
	t.Helper()
	// Only the two synthetic services inside this fixture share the short-lived
	// test certificate. No private key leaves the pod.
	directory := filepath.Join(filepath.Dir(db.certificate), "pg")
	pair, err := tls.LoadX509KeyPair(filepath.Join(directory, "server.crt"), filepath.Join(directory, "server.key"))
	if err != nil {
		t.Fatal("missing test certificate")
	}
	identity := httptest.NewUnstartedServer(nil)
	identity.Listener.Close()
	identity.Listener, err = net.Listen("tcp4", addr.String()+":443")
	if err != nil {
		t.Fatal("test issuer listener", err)
	}
	identity.TLS = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{pair}}
	return testkit.StartIdentity(t, origin, identity)
}

// The test driver invokes kubectl over the transient control plane.
// This pod has no Kubernetes account permissions or access to a Docker socket.
func clusterWait(t *testing.T, name string) {
	t.Helper()
	until := time.Now().Add(5 * time.Minute)
	for time.Now().Before(until) {
		if _, err := os.Stat("/tmp/" + name); err == nil {
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
	t.Fatal("test signal timed out", name)
}

func clusterSecret(ns, name string, values map[string]string) map[string]any {
	return map[string]any{
		"apiVersion": "v1", "kind": "Secret", "type": "Opaque", "metadata": map[string]string{"name": name, "namespace": ns},
		"stringData": values,
	}
}

func runClusterGateway(t *testing.T, address netip.Addr) {
	t.Helper()
	site := testSite(t)
	target := &url.URL{Scheme: "http", Host: site.service()}
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.Transport = &http.Transport{DisableKeepAlives: true}
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		// Withhold the path, query, headers and body of every request.
		if problem, ok := err.(*net.OpError); ok {
			t.Logf("gateway transport %s failure: %v", problem.Op, problem.Err)
		} else {
			t.Logf("gateway transport error %T", err)
		}
		w.WriteHeader(http.StatusBadGateway)
	}
	front := httptest.NewTLSServer(proxy)
	t.Cleanup(front.Close)
	where := "../../examples/staging/"
	separated := os.Getenv("ENSEMBLE_TEST_PUBLICATION") != ""
	if separated {
		where += "publication/"
	}
	c, err := config.Read(where + "workspace.json")
	if err != nil {
		t.Fatal(err)
	}
	var p staging.Plan
	raw, err := os.ReadFile(where + "plan.json")
	if err != nil || json.Unmarshal(raw, &p) != nil {
		t.Fatal("read plan")
	}
	if site.other != "" && separated {
		t.Fatal("unexpected combined profile")
	}
	p.Tenant = site.tenant
	p.Namespace = site.ns
	p.Gateway.Namespace = site.edge
	c.Workspaces[0].Tenant = site.tenant
	db := stageDatabaseAt(t, &p, net.IP(address.AsSlice()))
	id := clusterIdentity(t, address, db, front.URL)
	c.Origin = front.URL
	c.OIDC = id.Settings()
	c.OIDC.Secret = "ACME_OIDC_SECRET"
	w := &c.Workspaces[0]
	w.Accounts[0].Subject = "named-subject"
	trust, err := os.ReadFile(db.certificate)
	if err != nil {
		t.Fatal(err)
	}
	p.Database.CA = core.Digest(trust)
	p.Database.Host = address.String()
	p.Database.Addresses = []netip.Prefix{netip.PrefixFrom(address, 32)}
	p.Identity = p.Database.Addresses
	p.Providers = []netip.Prefix{netip.PrefixFrom(fixtureAddress(t, "ENSEMBLE_TEST_PROVIDER"), 32)}
	if os.Getenv("ENSEMBLE_TEST_GUARD") == "rendered" {
		p.Startup = &staging.StartupCheck{Identity: address, Providers: fixtureAddress(t, "ENSEMBLE_TEST_PROVIDER")}
	}
	p.DNS = nil
	for _, s := range strings.Split(os.Getenv("ENSEMBLE_TEST_DNS"), ",") {
		ip, err := netip.ParseAddr(s)
		if err != nil || !ip.Is4() || !ip.IsPrivate() {
			t.Fatal("non-cluster DNS address")
		}
		p.DNS = append(p.DNS, netip.PrefixFrom(ip, 32))
	}
	p.Image = os.Getenv("ENSEMBLE_TEST_IMAGE")
	p.API.Replicas = 1
	p.Workers.Replicas = 1
	p.Workers.CPU = 1000
	p.Workers.MatrixThreads = 2
	if separated {
		configureClusterPublication(t, &p, w)
	} else {
		p.CheckersClaim = ""
		w.Sandbox = nil
	}
	bin := "/ensemble"
	executable, err := os.ReadFile(bin)
	if err != nil {
		t.Fatal("missing image executable")
	}
	w.Evaluator = &config.Evaluator{Digest: core.Digest(executable), Engine: workset.PolicyEngine,
		Matrix: &workset.MatrixLimits{Cases: 4096, JobSeconds: 60, WorkerSeconds: 960}}
	keys := map[string]map[string]string{
		p.API.Secret:     {c.OIDC.Secret: os.Getenv("ENSEMBLE_OIDC_FIXTURE")},
		p.Workers.Secret: {"ACME_OPENAI_TOKEN": rand.Text(), "ACME_ANTHROPIC_TOKEN": rand.Text()},
	}
	pools := []staging.Pool{p.API, p.Workers}
	if separated {
		pools = append(pools, *p.Publisher)
		keys[p.Publisher.Secret] = map[string]string{w.GitHub.Key: clusterSigningKey(t)}
	}
	t.Setenv("ENSEMBLE_OIDC_FIXTURE", "")
	for role, route := range w.Routes {
		if site.other != "" {
			route.AccountID = site.tenant + "-" + route.AccountID
		}
		route.KeyDigest = core.Digest([]byte(keys[p.Workers.Secret][route.Secret]))
		w.Routes[role] = route
	}
	var resources bytes.Buffer
	if err := staging.Render(&resources, c, p); err != nil {
		t.Fatal(err)
	}
	settings, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(t.TempDir(), "workspace.json")
	stageFile(t, cfg, settings)
	init := exec.CommandContext(t.Context(), bin, "init")
	init.Env = []string{"ENSEMBLE_DATABASE_URL=" + db.runtime, "ENSEMBLE_ADMIN_URL=" + db.admin, "ENSEMBLE_CONFIG=" + cfg}
	if err = init.Run(); err != nil {
		t.Fatal("initialize private test database", err)
	}
	secrets := []any{clusterSecret(p.Namespace, p.ConfigSecret, map[string]string{"config.json": string(settings), "database-ca.pem": string(trust)})}
	for _, pool := range pools {
		dsn := db.grant(t, pool, c.Installation()[0])
		dsn = strings.Replace(dsn, "host=127.0.0.1 ", "host="+p.Database.Host+" ", 1)
		dsn = strings.Replace(dsn, "sslrootcert="+db.certificate+" ", "sslrootcert=/run/ensemble/config/database-ca.pem ", 1)
		keys[pool.Secret]["ENSEMBLE_DATABASE_URL"] = dsn
		secrets = append(secrets, clusterSecret(p.Namespace, pool.Secret, keys[pool.Secret]))
	}
	payload, err := json.Marshal(map[string]any{"resources": json.RawMessage(resources.Bytes()), "secrets": secrets})
	if err != nil {
		t.Fatal(err)
	}
	stageFile(t, "/tmp/inputs.new", payload)
	if err = os.Rename("/tmp/inputs.new", "/tmp/inputs"); err != nil {
		t.Fatal(err)
	}
	clusterWait(t, "ready")
	waitStageRoute(t, front)
	stageFile(t, "/tmp/routed", []byte("ready"))
	active := p
	active.Publisher = nil
	db.assertEncrypted(t, active)
	send, session := stageSession(t, front, id, *w)
	var first core.Receipt
	key := core.ID("launch")
	if site.other != "" {
		// Same actor, space and idempotency key on independent customers.
		key = "launch_neighbor_isolation"
	}
	route := "/v1/workspaces/" + w.Space + "/missions"
	input := core.NewMission{Goal: "Make onboarding better.", Mode: core.Local, Forum: true}
	send(route, input, key, &first)
	if !core.ValidID(first.ID) {
		t.Fatal("missing mission")
	}
	var foreign string
	if site.other != "" {
		foreign = peerMission(t, first.ID, db.port)
		missingPeerMission(t, front, session, foreign)
	}
	read := func() core.Detail {
		var d core.Detail
		send("/v1/missions/"+first.ID, nil, "", &d)
		return d
	}
	until := time.Now().Add(45 * time.Second)
	var done core.Detail
	var handoff []string
	for {
		done = read()
		if separated && handoff == nil {
			if done.Mission.State == "delivered" {
				t.Fatal("delivered before admission of publisher")
			}
			if done.Mission.State == "publishing" {
				handoff = checkClusterHandoff(t, db, p, read)
				until = time.Now().Add(45 * time.Second)
				continue
			}
		}
		if done.Mission.State == "delivered" {
			if separated {
				db.assertEncrypted(t, p)
				checkClusterReceipt(t, handoff, done)
			}
			break
		}
		if time.Now().After(until) {
			t.Fatal("local mission did not deliver", done.Mission.State)
		}
		time.Sleep(180 * time.Millisecond)
	}
	if done.Counts.Accepted != 8 || len(done.Effects) != 4 || done.Mission.Candidate == "" {
		t.Fatal("incomplete onboarding mission")
	}
	checkStagePolicy(t, send, *w)
	t.Logf("Onboarding delivered with eight accepted tasks and four simulated effects. Verified checker executable SHA256 %s", w.Evaluator.Digest)
	stageFile(t, "/tmp/delivered", []byte("ok"))
	if foreign != "" {
		clusterWait(t, "observe")
		waitStageRoute(t, front)
		observeNeighborRestart(t, done, read)
	}
	clusterWait(t, "replaced")
	waitStageRoute(t, front)
	db.assertEncrypted(t, p)
	// Same login cookie, mission and idempotency key after replacing all service pods.
	var repeated core.Receipt
	if foreign != "" {
		missingPeerMission(t, front, session, foreign)
	}
	send(route, input, key, &repeated)
	live := read()
	if repeated.ID != first.ID || live.Mission.Candidate != done.Mission.Candidate || live.Mission.State != "delivered" || len(live.Effects) != len(done.Effects) {
		t.Fatal("lost or repeated delivery after replacement")
	}
	for i, e := range live.Effects {
		if e.ID != done.Effects[i].ID || e.State != done.Effects[i].State {
			t.Fatal("effect changed across restart")
		}
	}
	if id.Exchanges.Load() != 1 {
		t.Fatal("unexpected second login")
	}
	checkStagePolicy(t, send, *w)
	fmt.Println("Session, mission, candidate and all effect identities survived replacement. A second evaluation also completed.")
}
