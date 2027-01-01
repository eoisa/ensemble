package dispatch

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/eoisa/ensemble/internal/core"
	"github.com/nats-io/nats.go/jetstream"
)

func TestConfiguration(t *testing.T) {
	c := Config{URL: "nats://127.0.0.1:4222", Namespace: "test", Group: "workers", Replicas: 1, Local: true}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"nats://other.test", "nats://127.0.0.1,other.test", "nats://person@127.0.0.1", "http://127.0.0.1", "nats://127.0.0.1/extra"} {
		c.URL = bad
		if c.Validate() == nil {
			t.Fatal("allowed demo URL", bad)
		}
	}
	c.Local = false
	c.URL = "tls://broker.example.test:4222"
	if c.Validate() == nil {
		t.Fatal("no credentials")
	}
	c.Credentials = "/run/secrets/queue.creds"
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	c.Group = "*"
	if c.Validate() == nil {
		t.Fatal("wildcard group")
	}
}

type capture func(context.Context, string, []byte, ...jetstream.PublishOpt) (*jetstream.PubAck, error)

func (c capture) Publish(ctx context.Context, key string, b []byte, opts ...jetstream.PublishOpt) (*jetstream.PubAck, error) {
	return c(ctx, key, b, opts...)
}

func TestOutboxReplaysWithoutPayload(t *testing.T) {
	if testing.Short() || os.Getenv("ENSEMBLE_ADMIN_URL") == "" || os.Getenv("ENSEMBLE_DATABASE_URL") == "" {
		t.Skip("requires isolated database")
	}
	ctx := t.Context()
	if err := core.Migrate(ctx, os.Getenv("ENSEMBLE_ADMIN_URL")); err != nil {
		t.Fatal(err)
	}
	store, err := core.Open(ctx, os.Getenv("ENSEMBLE_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Pool.Close()
	scope := core.Scope{Tenant: core.ID("synthetic"), Space: "home"}
	p := core.Principal{Scope: scope, User: "operator"}
	if err = store.Provision(ctx, scope, core.Workspace{ID: "home", Budget: 50000, MaxWorkers: 16}, []core.Member{{ID: p.User, Role: "admin"}}); err != nil {
		t.Fatal(err)
	}
	b, err := New(Config{URL: "nats://127.0.0.1:4222", Namespace: "test", Group: "pool", Replicas: 1, Local: true}, store, []core.Scope{scope}, nil)
	if err != nil {
		t.Fatal(err)
	}
	pending := func() int64 {
		n, err := store.PendingHint(ctx, scope)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if err = store.Write(ctx, p, func(tx *core.Tx) error {
		_, err := tx.CreateThread(core.NewThread{Title: "private topic", Private: true})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if pending() != 0 {
		t.Fatal("private activity entered queue")
	}
	mission := func() error {
		return store.Write(ctx, p, func(tx *core.Tx) error { _, err := tx.Create(core.NewMission{Goal: "mission canary"}); return err })
	}
	if err = mission(); err != nil {
		t.Fatal(err)
	}
	seq := pending()
	if seq <= 0 {
		t.Fatal("event was not committed to outbox")
	}
	outage := errors.New("broker unavailable")
	deliveries := 0
	js := capture(func(ctx context.Context, key string, body []byte, opts ...jetstream.PublishOpt) (*jetstream.PubAck, error) {
		if key != "ensemble.test.work" || len(body) != 0 || len(opts) != 1 {
			t.Fatal("unexpected message")
		}
		deliveries++
		switch deliveries {
		case 1:
			return nil, outage
		case 2:
			return &jetstream.PubAck{Stream: "unrelated", Sequence: 1}, nil
		case 3:
			if err := mission(); err != nil {
				return nil, err
			}
		}
		return &jetstream.PubAck{Stream: "ENSEMBLE_test", Sequence: uint64(deliveries), Duplicate: true}, nil
	})
	if err = b.publish(ctx, js, "ensemble.test.work"); !errors.Is(err, outage) || pending() != seq {
		t.Fatal("lost message on outage")
	}
	if err = b.publish(ctx, js, "ensemble.test.work"); err == nil || pending() != seq {
		t.Fatal("unrelated acknowledgment accepted")
	}
	if err = b.publish(ctx, js, "ensemble.test.work"); err != nil || pending() <= seq {
		t.Fatal("concurrent event lost", err)
	}
	for range 2 {
		if err = b.publish(ctx, js, "ensemble.test.work"); err != nil {
			t.Fatal(err)
		}
	}
	if deliveries != 4 || pending() != 0 {
		t.Fatal("acknowledged message reissued")
	}
}
