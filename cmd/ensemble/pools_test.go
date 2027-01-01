package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/core"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

func loopbackPort(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return fmt.Sprint(l.Addr().(*net.TCPAddr).Port)
}
func eventually(t *testing.T, label string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(40 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for %s", label)
}

func TestIndependentWorkerPools(t *testing.T) {
	if testing.Short() || os.Getenv("ENSEMBLE_POOLS_TEST") != "yes" {
		t.Skip("run make pools for real process and broker exercise")
	}
	root := t.TempDir()
	brokerPort := loopbackPort(t)
	endpoint := "nats://127.0.0.1:" + brokerPort
	bin, err := exec.LookPath("ensemble")
	if err != nil {
		t.Fatal(err)
	}
	server, err := exec.LookPath("nats-server")
	if err != nil {
		t.Fatal(err)
	}
	// Do not leak credentials, model config, proxies or alternate targets
	// inherited from the operator shell into the disposable processes.
	base := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + root, "TMPDIR=" + root}
	start := func(name, binary string, args, env []string) (func(), string) {
		t.Helper()
		logPath := filepath.Join(root, name+".log")
		file, err := os.Create(logPath)
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(binary, args...)
		cmd.Dir = root
		cmd.Env = append([]string(nil), env...)
		cmd.Stdout = file
		cmd.Stderr = file
		if err = cmd.Start(); err != nil {
			t.Fatal(err)
		}
		file.Close()
		exited := make(chan error, 1)
		go func() { exited <- cmd.Wait() }()
		var stop sync.Once
		cleanup := func() {
			stop.Do(func() {
				_ = cmd.Process.Signal(syscall.SIGTERM)
				select {
				case err := <-exited:
					if err != nil {
						t.Errorf("%s unexpectedly exited: %v", name, err)
					}
				case <-time.After(12 * time.Second):
					_ = cmd.Process.Kill()
					<-exited
					t.Errorf("%s did not stop gracefully", name)
				}
				if t.Failed() {
					data, _ := os.ReadFile(logPath)
					t.Logf("%s log: %s", name, string(data[max(0, len(data)-900):]))
				}
			})
		}
		t.Cleanup(cleanup)
		return cleanup, logPath
	}
	hasLog := func(path, part string) bool {
		data, _ := os.ReadFile(path)
		return strings.Contains(string(data), part)
	}
	launchBroker := func(label string) func() {
		stop, path := start(label, server, []string{"-js", "-a", "127.0.0.1", "-p", brokerPort, "-sd", filepath.Join(root, "jetstream")}, base)
		eventually(t, "broker ready", func() bool { return hasLog(path, "Server is ready") })
		return stop
	}
	stopBroker := launchBroker("broker")
	address := "http://127.0.0.1:" + loopbackPort(t)
	file := filepath.Join(root, "config.json")
	env := append(base, "ENSEMBLE_CONFIG="+file, "ENSEMBLE_ORIGIN="+address, "ENSEMBLE_TEST_NAMESPACE="+core.ID("pools")+"-", "ENSEMBLE_DATABASE_URL="+os.Getenv("ENSEMBLE_DATABASE_URL"), "ENSEMBLE_DEMO_DELAY=5ms", "ENSEMBLE_NATS_URL="+endpoint, "ENSEMBLE_NATS_NAMESPACE=testing")
	setup := exec.Command(bin, "init")
	setup.Dir = root
	setup.Env = append(env, "ENSEMBLE_ADMIN_URL="+os.Getenv("ENSEMBLE_ADMIN_URL"))
	if data, err := setup.CombinedOutput(); err != nil {
		t.Fatalf("init failed: %v, %s", err, data)
	}
	_, apiLog := start("api", bin, []string{"serve"}, append(env, "ENSEMBLE_API_ONLY=1"))
	eventually(t, "API and broker", func() bool { return hasLog(apiLog, "ensemble ready") && hasLog(apiLog, "Queue ready") })
	raw, err := os.ReadFile(config.TokenPath(file))
	if err != nil {
		t.Fatal(err)
	}
	var keys map[string]string
	if err = json.Unmarshal(raw, &keys); err != nil {
		t.Fatal(err)
	}
	client := apiClient{origin: address, space: "product", token: keys["northstar/alex"]}
	ctx, cancel := context.WithTimeout(t.Context(), 70*time.Second)
	defer cancel()
	newMission := func() string {
		var r core.Receipt
		if err := client.call(ctx, "/v1/workspaces/product/missions", core.NewMission{Goal: "Make onboarding better.", Forum: true}, &r); err != nil {
			t.Fatal(err)
		}
		return r.ID
	}
	detail := func(id string) core.Detail {
		var d core.Detail
		if err := client.call(ctx, "/v1/missions/"+id, nil, &d); err != nil {
			t.Fatal(err)
		}
		return d
	}
	readFleet := func() core.Fleet {
		var f core.Fleet
		if err := client.call(ctx, "/v1/fleet", nil, &f); err != nil {
			t.Fatal(err)
		}
		return f
	}
	if f := readFleet(); len(f.Items) != 0 || f.Recent != 0 {
		t.Fatal("API advertised workers", f)
	}
	first := newMission()
	if d := detail(first); len(d.Expenses) != 0 || len(d.Tasks) != 1 {
		t.Fatal("API-only process took work")
	}
	// Inspect the actual stored stream before any worker has been launched.
	conn, err := nats.Connect(endpoint)
	if err != nil {
		t.Fatal(err)
	}
	js, err := jetstream.New(conn)
	if err != nil {
		t.Fatal(err)
	}
	stream, err := js.Stream(ctx, "ENSEMBLE_testing")
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "outbox published", func() bool {
		info, err := stream.Info(ctx)
		return err == nil && info.State.Msgs >= 1
	})
	msg, err := stream.GetMsg(ctx, 1)
	if err != nil || msg.Subject != "ensemble.testing.work" || len(msg.Data) != 0 || len(msg.Header.Get(nats.MsgIdHdr)) != 64 {
		t.Fatal("expected content-free hint", err)
	}
	replay, err := js.Publish(ctx, msg.Subject, nil, jetstream.WithMsgID(msg.Header.Get(nats.MsgIdHdr)))
	if err != nil || !replay.Duplicate {
		t.Fatal("broker did not deduplicate replay", err)
	}
	conn.Close()
	_, w1 := start("worker1", bin, []string{"worker"}, append(env, "ENSEMBLE_WORKERS=2"))
	stopWorker, w2 := start("worker2", bin, []string{"worker"}, append(env, "ENSEMBLE_WORKERS=2"))
	eventually(t, "two consumers", func() bool { return hasLog(w1, "Queue ready") && hasLog(w2, "Queue ready") })
	check := func(id string) {
		eventually(t, "mission delivery", func() bool {
			d := detail(id)
			if d.Mission.State != "delivered" {
				return false
			}
			if len(d.Tasks) != 8 || len(d.Effects) != 4 || d.Mission.Held != 0 || d.Mission.Spent != 0 {
				t.Fatal("duplicate or incomplete delivery")
			}
			for _, e := range d.Effects {
				if e.State != "confirmed" {
					t.Fatal(e.State)
				}
			}
			return true
		})
	}
	eventually(t, "both worker processes visible in API", func() bool {
		f := readFleet()
		return f.Recent == 2 && len(f.Items) == 2 && f.ExclusiveSlots+f.SharedSlots == 4 && f.Items[0].Executor != f.Items[1].Executor
	})
	check(first)
	stopBroker()
	stopWorker()
	check(newMission())
	// PostgreSQL has remained live and the interrupted outbox must catch up.
	launchBroker("recovered")
	cfg, err := config.Read(file)
	if err != nil {
		t.Fatal(err)
	}
	db, err := core.Open(ctx, os.Getenv("ENSEMBLE_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Pool.Close()
	eventually(t, "republished pending outbox", func() bool {
		n, err := db.PendingHint(ctx, cfg.Workspaces[0].Scope)
		return err == nil && n == 0
	})
	check(newMission())
	t.Log("Independent API and two workers, duplicate broker message, one pool loss, polling through outage and broker recovery passed")
}
