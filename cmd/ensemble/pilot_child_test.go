package main

// This file is compiled into the opt-in worker test binary only. There
// are no alternative provider locations in the service or its policy.
import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/sandbox"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"syscall"
	"testing"
	"time"
)

// Send only the expected role's synthetic requests to one loopback test
// listener. Preserve the method, request body, user-facing host and path.
// Pin the fixture certificate. No proxy, redirects or DNS are needed.
type rehearsalTransport struct {
	address string
	models  bool
	wire    *http.Transport
}

func (p rehearsalTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	host := req.URL.Host
	allowed := host == "api.github.com"
	if p.models {
		allowed = host == "api.openai.com" || host == "api.anthropic.com"
	}
	if !allowed || req.URL.Scheme != "https" || req.URL.User != nil {
		if req.Body != nil {
			req.Body.Close()
		}
		return nil, errors.New("unexpected rehearsal service")
	}
	r := req.Clone(req.Context())
	r.URL.Host = p.address
	r.Host = host
	return p.wire.RoundTrip(r)
}

func TestPilotChildProcess(t *testing.T) {
	if os.Getenv("ENSEMBLE_TEST_PILOT_CHILD") != "yes" {
		t.Skip("use make hosted-processes")
	}
	var test struct {
		Endpoint    string
		Certificate []byte
		Role        string
		Refuse      bool
	}
	if err := json.NewDecoder(io.LimitReader(os.Stdin, 16<<10)).Decode(&test); err != nil {
		t.Fatal("missing process rehearsal")
	}
	addr, err := netip.ParseAddrPort(test.Endpoint)
	if err != nil || addr.Addr() != netip.MustParseAddr("127.0.0.1") || addr.Port() == 0 ||
		(test.Role != "tasks" && test.Role != "publisher") {
		t.Fatal("expected a disposable loopback endpoint")
	}
	cert, err := x509.ParseCertificate(test.Certificate)
	if err != nil {
		t.Fatal("missing test certificate")
	}
	trust := x509.NewCertPool()
	trust.AddCert(cert)
	wire := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: trust, MinVersion: tls.VersionTLS13},
		DialContext: func(ctx context.Context, network, target string) (net.Conn, error) {
			if target != test.Endpoint {
				return nil, errors.New("unexpected connection")
			}
			return (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, "tcp4", test.Endpoint)
		}}
	defer wire.CloseIdleConnections()
	saved := http.DefaultTransport
	http.DefaultTransport = rehearsalTransport{test.Endpoint, test.Role == "tasks", wire}
	defer func() { http.DefaultTransport = saved }()
	fmt.Println("starting pilot", test.Role)
	ctx, done := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer done()
	if test.Refuse {
		cfg, err := config.Read(os.Getenv("ENSEMBLE_CONFIG"))
		if err != nil || test.Role != "publisher" || len(cfg.Workspaces) != 1 || cfg.Workspaces[0].Sandbox == nil {
			t.Fatal("missing rehearsal policy")
		}
		want := sandbox.Validate(*cfg.Workspaces[0].Sandbox)
		if want == nil {
			t.Fatal("checker unexpectedly valid")
		}
		deadline, cancel := context.WithTimeout(ctx, 7*time.Second)
		defer cancel()
		if got := run(deadline, []string{"worker"}); got == nil || got.Error() != want.Error() {
			t.Fatal("publisher did not fail its checker validation")
		}
		fmt.Println("withheld on changed owner examples")
		return
	}
	if err := run(ctx, []string{"worker"}); err != nil && !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if ctx.Err() == nil {
		t.Fatal("worker exited before being stopped")
	}
}
