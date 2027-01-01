package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/terminal"
	"github.com/zalando/go-keyring"
	"golang.org/x/oauth2"
)

func TestTerminalCallback(t *testing.T) {
	results := make(chan string, 1)
	state, code := oauth2.GenerateVerifier(), oauth2.GenerateVerifier()
	host := "127.0.0.1:61542"
	h := callbackHandler(host, state, results)
	target := "/ensemble/return?code=" + code + "&state=" + state
	for i, test := range []struct {
		verb, host, url string
		want            int
	}{
		{"GET", "localhost:61542", target, 400}, {"GET", "127.0.0.1:1234", target, 400},
		{"POST", host, target, 400}, {"GET", host, "/other?code=" + code + "&state=" + state, 400},
		{"GET", host, target + "&code=" + code, 400}, {"GET", host, target + "&state=" + state, 400},
		{"GET", host, target + "&other=x", 400}, {"GET", host, strings.Replace(target, code, "x", 1), 400},
		{"GET", host, strings.Replace(target, state, code, 1), 400},
		{"GET", host, target, 200}, {"GET", host, target, 409},
	} {
		r := httptest.NewRequest(test.verb, test.url, nil)
		r.Host = test.host
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != test.want || strings.Contains(w.Body.String(), code) || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("unexpected callback", i, w.Code)
		}
	}
	if len(results) != 1 || <-results != code {
		t.Fatal("wrong response")
	}
}
func TestTerminalOrigins(t *testing.T) {
	for _, s := range []string{"https://example.test/", "https://example.test#", "http://localhost:5000", "https://user@example.test", "https://host?", "https://host?x", "http://example.test", "https://%00", "https://a.example/../", "https://host:123/path", "https:///path"} {
		if apiOrigin(s) {
			t.Error(s)
		}
	}
	t.Setenv("ENSEMBLE_TOKEN", "")
	t.Setenv("ENSEMBLE_PROFILE", "acme/maya")
	t.Setenv("ENSEMBLE_SPACE", "a")
	t.Setenv("ENSEMBLE_ORIGIN", "https://api.example.test")
	p, err := profile()
	if err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{"ENSEMBLE_PROFILE": "other/maya", "ENSEMBLE_SPACE": "other", "ENSEMBLE_ORIGIN": "https://other.example.test"} {
		prev := os.Getenv(name)
		t.Setenv(name, value)
		q, err := profile()
		if err != nil || q.key() == p.key() {
			t.Fatal("shared key", name)
		}
		t.Setenv(name, prev)
	}
	t.Setenv("ENSEMBLE_TOKEN", "different-principal")
	if _, err = profile(); err == nil {
		t.Fatal("ambiguous token")
	}
}
func TestTerminalNativeClient(t *testing.T) {
	keyring.MockInit()
	defer keyring.MockRestore()
	for _, redirect := range []bool{false, true} {
		for _, control := range []bool{true, false} {
			p := terminalProfile{Principal: core.Principal{Scope: core.Scope{Tenant: "alpha", Space: "home"}, User: "maya"}}
			code := oauth2.GenerateVerifier()
			var proof, ticket string
			var out bytes.Buffer
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.Header.Get("Cookie") != "" {
					t.Error("wrong request")
				}
				if r.URL.Path == "/auth/terminal/logout" {
					if ticket == "" || r.Header.Get("Authorization") != "Bearer "+ticket {
						t.Error("bad logout")
					}
					w.WriteHeader(200)
					return
				}
				var in terminal.Exchange
				if r.URL.Path != "/auth/terminal/exchange" || json.NewDecoder(r.Body).Decode(&in) != nil || in.Principal != p.Principal || r.Header.Get("Authorization") != "Bearer "+code ||
					in.Control != control || in.Challenge != oauth2.S256ChallengeFromVerifier(in.Verifier) {
					t.Error("unexpected exchange")
					http.Error(w, "bad", 400)
					return
				}
				proof = in.Verifier
				ticket = in.Token()
				if redirect {
					http.Redirect(w, r, "/leaked", 307)
					return
				}
				_ = json.NewEncoder(w).Encode(terminal.Session{Access: ticket, Expires: time.Now().Add(time.Hour)})
			}))
			defer srv.Close()
			p.origin = srv.URL
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			open := func(target string) error {
				u, err := url.Parse(target)
				if err != nil {
					t.Fatal(err)
				}
				r, ok := terminal.ParseFragment(u.Fragment)
				if !ok || r.Principal != p.Principal || r.Control != control || !strings.Contains(out.String(), r.Match(p.origin)) {
					t.Fatal("wrong browser link")
				}
				client := http.Client{Timeout: time.Second}
				res, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/ensemble/return?code=%s&state=%s", r.Port, code, r.State))
				if err != nil {
					t.Fatal("loopback request failed")
				}
				res.Body.Close()
				if res.StatusCode != 200 {
					t.Fatal(res.StatusCode)
				}
				return nil
			}
			err := p.signIn(ctx, control, &out, open)
			if (err != nil) != redirect {
				t.Fatal(err)
			}
			for _, secret := range []string{ticket, code, proof} {
				if secret == "" || strings.Contains(out.String(), secret) {
					t.Fatal("secret printed or exchange failed")
				}
			}
			saved, err := p.read()
			if redirect {
				if err == nil {
					t.Fatal("redirect persisted")
				}
				continue
			}
			if err != nil || saved != ticket {
				t.Fatal("missing credential")
			}
			if err = p.signIn(ctx, control, &out, open); err == nil {
				t.Fatal("credential overwritten")
			}
			if err = p.signedOut(ctx); err != nil {
				t.Fatal(err)
			}
			if _, err = p.read(); err == nil {
				t.Fatal("logout retained access")
			}
		}
	}
	keyring.MockInitWithError(errors.New("locked"))
	if err := (terminalProfile{}).signIn(t.Context(), false, io.Discard, func(string) error { t.Fatal("opened before checking OS credential store"); return nil }); err == nil {
		t.Fatal("ignored credential error")
	}
}

// Spawned solely by the browser suite on a separate port, with a synthetic
// workspace and a process-local memory provider. Never launch an OS browser
// or write to the real keychain from tests.
func TestBrowserTerminal(t *testing.T) {
	if os.Getenv("ENSEMBLE_TEST_LOGIN") != "yes" {
		t.Skip("use make e2e")
	}
	p, err := profile()
	if err != nil || p.origin != "http://127.0.0.1:7312" || !strings.HasPrefix(p.Tenant, "ui-browser-") || p.User != "alex" {
		t.Fatal("requires the isolated browser fixture")
	}
	keyring.MockInit()
	defer keyring.MockRestore()
	control := os.Getenv("ENSEMBLE_TEST_CONTROL") == "yes"
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	if err := p.signIn(ctx, control, os.Stdout, func(string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	token, err := p.read()
	if err != nil {
		t.Fatal(err)
	}
	client := apiClient{p.origin, p.Space, token}
	var data struct {
		Tenant string      `json:"tenant"`
		Actor  core.Member `json:"actor"`
	}
	if err = client.call(ctx, "/v1/overview", nil, &data); err != nil || data.Tenant != p.Tenant || data.Actor.ID != p.User {
		t.Fatal("bad identity")
	}
	if data.Actor.Security() {
		for _, cmd := range []string{"incidents", "review-access"} {
			endpoint, e := inspectionPath([]string{cmd})
			var records map[string]any
			if e != nil {
				t.Fatal("invalid inspection path")
			}
			if err := client.call(ctx, endpoint, nil, &records); err != nil {
				// Expose the status only, never the URL, credential or response.
				status := "transport"
				for _, prefix := range []string{"400", "401", "403", "404", "500", "503"} {
					if strings.HasPrefix(err.Error(), prefix+" ") {
						status = prefix
					}
				}
				t.Fatal("inspection failed", cmd, status)
			}
			if records["items"] == nil {
				t.Fatal("missing inspection page", cmd)
			}
		}
	}
	var history core.HistoryPage
	if err = client.call(ctx, "/v1/workspaces/"+p.Space+"/history", core.HistoryQuery{Mine: true}, &history); err != nil {
		t.Fatal("unable to read own history", err)
	}
	for _, row := range history.Items {
		if row.Owner != p.User {
			t.Fatal("mission outside filter")
		}
	}
	fmt.Println("Terminal authenticated through the API")
	if control {
		for {
			if ctx.Err() != nil {
				t.Fatal("revocation not observed")
			}
			err = client.call(ctx, "/v1/overview", nil, &data)
			if err != nil {
				if !strings.HasPrefix(err.Error(), "401 ") {
					t.Fatal("unexpected revocation status")
				}
				break
			}
			time.Sleep(90 * time.Millisecond)
		}
	}
	if err := run(ctx, []string{"logout"}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.read(); err == nil {
		t.Fatal("logout retained token")
	}
	fmt.Println("Access ended")
}
