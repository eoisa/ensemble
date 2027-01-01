// Package dispatch carries content-free wakeups. A broker outage delays
// notification only. Workers reconcile independently and claim via PostgreSQL.
package dispatch

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/eoisa/ensemble/internal/core"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

type Config struct {
	URL         string
	Credentials string
	Namespace   string
	Group       string
	Replicas    int
	Local       bool
}

var name = regexp.MustCompile("^[A-Za-z0-9_-]{1,48}$")

func (c Config) Validate() error {
	u, err := url.Parse(c.URL)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || strings.ContainsAny(c.URL, ", \t\r\n") || !name.MatchString(c.Namespace) || !name.MatchString(c.Group) || c.Replicas != 1 && c.Replicas != 3 {
		return errors.New("invalid queue configuration")
	}
	if c.Local {
		if u.Scheme != "nats" || !net.ParseIP(u.Hostname()).IsLoopback() || c.Credentials != "" {
			return errors.New("demo queue requires a loopback nats:// URL and no credentials")
		}
	} else if u.Scheme != "tls" || c.Credentials == "" {
		return errors.New("connected queue requires a tls:// URL and a NATS credentials file")
	}
	return nil
}

type Bridge struct {
	cfg    Config
	store  *core.Store
	scopes []core.Scope
	signal chan struct{}
	wake   func()
}

func New(cfg Config, db *core.Store, scopes []core.Scope, wake func()) (*Bridge, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if db == nil || len(scopes) == 0 {
		return nil, errors.New("missing broker scopes")
	}
	return &Bridge{cfg: cfg, store: db, scopes: scopes, wake: wake, signal: make(chan struct{}, 1)}, nil
}
func (b *Bridge) Notify() {
	select {
	case b.signal <- struct{}{}:
	default:
	}
}
func (b *Bridge) Run(ctx context.Context) {
	for ctx.Err() == nil {
		if err := b.connected(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("Queue disconnected. Database polling remains active.")
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
	}
}
func (b *Bridge) connected(ctx context.Context) error {
	opts := []nats.Option{nats.Name("ensemble-" + b.cfg.Namespace), nats.NoReconnect(), nats.Timeout(3 * time.Second), nats.ErrorHandler(func(*nats.Conn, *nats.Subscription, error) {})}
	if !b.cfg.Local {
		opts = append(opts, nats.Secure(&tls.Config{MinVersion: tls.VersionTLS12}), nats.UserCredentials(b.cfg.Credentials))
	}
	nc, err := nats.Connect(b.cfg.URL, opts...)
	if err != nil {
		return err
	}
	defer nc.Close()
	js, err := jetstream.New(nc)
	if err != nil {
		return err
	}
	setup, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	subject := "ensemble." + b.cfg.Namespace + ".work"
	stream, err := js.CreateStream(setup, jetstream.StreamConfig{
		Name: "ENSEMBLE_" + b.cfg.Namespace, Subjects: []string{subject}, MaxAge: time.Hour, MaxBytes: 64 << 20,
		MaxMsgSize: 4096, Replicas: b.cfg.Replicas, Storage: jetstream.FileStorage, Duplicates: 3 * time.Minute,
	})
	if err != nil {
		return err
	}
	var stopped <-chan struct{}
	if b.wake != nil {
		pull, err := stream.CreateConsumer(setup, jetstream.ConsumerConfig{
			Durable: "workers_" + b.cfg.Group, AckPolicy: jetstream.AckExplicitPolicy, AckWait: 15 * time.Second, MaxAckPending: 128,
		})
		if err != nil {
			return err
		}
		subscription, err := pull.Consume(func(msg jetstream.Msg) {
			if msg.Subject() == subject && len(msg.Data()) == 0 {
				b.wake()
			}
			_ = msg.Ack()
		}, jetstream.PullMaxMessages(16))
		if err != nil {
			return err
		}
		defer subscription.Stop()
		stopped = subscription.Closed()
	}
	cancel()
	slog.Info("Queue ready", "group", b.cfg.Group, "consumer", b.wake != nil)
	ticker := time.NewTicker(4 * time.Second)
	defer ticker.Stop()
	b.Notify()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-stopped:
			return errors.New("queue consumer stopped")
		case <-ticker.C:
		case <-b.signal:
		}
		if !nc.IsConnected() {
			return errors.New("lost broker connection")
		}
		if err := b.publish(ctx, js, subject); err != nil {
			return err
		}
	}
}

type publisher interface {
	Publish(context.Context, string, []byte, ...jetstream.PublishOpt) (*jetstream.PubAck, error)
}

func (b *Bridge) publish(ctx context.Context, js publisher, subject string) error {
	for _, scope := range b.scopes {
		seq, err := b.store.PendingHint(ctx, scope)
		if err != nil {
			return err
		}
		if seq == 0 {
			continue
		}
		// Neither the message, subject nor deduplication key contains an
		// identifier, goal, credential, tool argument or audit sequence in clear.
		id := core.Digest([]byte(strings.Join([]string{scope.Tenant, scope.Space, strconv.FormatInt(seq, 10)}, "/")))
		call, cancel := context.WithTimeout(ctx, 2*time.Second)
		ack, err := js.Publish(call, subject, nil, jetstream.WithMsgID(id))
		cancel()
		if err != nil {
			return err
		}
		if ack == nil || ack.Stream != "ENSEMBLE_"+b.cfg.Namespace || ack.Sequence == 0 {
			return fmt.Errorf("invalid broker receipt")
		}
		if err = b.store.ConfirmHint(ctx, scope, seq); err != nil {
			return err
		}
	}
	return nil
}
