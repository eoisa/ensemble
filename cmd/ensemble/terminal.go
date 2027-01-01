package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/servicelog"
	"github.com/eoisa/ensemble/internal/strictjson"
	"github.com/eoisa/ensemble/internal/terminal"
	"github.com/zalando/go-keyring"
	"golang.org/x/oauth2"
)

const terminalService = "ensemble/terminal-v1"

type terminalProfile struct {
	core.Principal
	origin string
}

func apiOrigin(origin string) bool {
	u, err := url.Parse(origin)
	return err == nil && u.Hostname() != "" && u.User == nil && origin == u.Scheme+"://"+u.Host &&
		!strings.ContainsAny(origin, "\\%#?") &&
		(u.Scheme == "https" || u.Scheme == "http" && u.Hostname() == "127.0.0.1")
}
func profile() (terminalProfile, error) {
	var p terminalProfile
	p.origin = os.Getenv("ENSEMBLE_ORIGIN")
	p.Space = os.Getenv("ENSEMBLE_SPACE")
	p.Tenant, p.User, _ = strings.Cut(os.Getenv("ENSEMBLE_PROFILE"), "/")
	if !apiOrigin(p.origin) || !p.Scope.Valid() || !core.ValidID(p.User) || os.Getenv("ENSEMBLE_TOKEN") != "" {
		return terminalProfile{}, errors.New("set ENSEMBLE_ORIGIN, ENSEMBLE_SPACE and ENSEMBLE_PROFILE=tenant/user and unset ENSEMBLE_TOKEN for browser sign-in")
	}
	return p, nil
}

// Keep even account names and host paths out of credential-manager arguments.
func (p terminalProfile) key() string {
	return core.Digest([]byte(strings.Join([]string{p.origin, p.Tenant, p.Space, p.User}, "\x00")))
}
func (p terminalProfile) read() (string, error) {
	value, err := keyring.Get(terminalService, p.key())
	principal, _, ok := terminal.ParseToken(value)
	if err != nil || !ok || principal != p.Principal {
		return "", errors.New("no usable terminal credential in the system keyring. Run ensemble login")
	}
	return value, nil
}

func openPage(target string) error {
	var name string
	switch runtime.GOOS {
	case "darwin":
		name = "/usr/bin/open"
	case "linux":
		name = "/usr/bin/xdg-open"
	default:
		return errors.New("open the displayed address on this computer")
	}
	// The launcher needs the display and user session. Avoid inheriting ENSEMBLE
	// configuration, account secrets and model credentials from the CLI.
	cmd := exec.Command(name, target)
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	for _, k := range []string{"HOME", "USER", "LANG", "TMPDIR", "DISPLAY", "XAUTHORITY", "XDG_CURRENT_DESKTOP", "XDG_RUNTIME_DIR", "WAYLAND_DISPLAY", "DBUS_SESSION_BUS_ADDRESS"} {
		if v, ok := os.LookupEnv(k); ok {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}
	if err := cmd.Start(); err != nil {
		return errors.New("open the displayed address on this computer")
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// Listen for one reply on the literal IPv4 loopback address. Only the exact
// path and unpredictable state for this invocation can finish the login.
// The browser receives no access token and the verifier never enters a URL.
func callbackHandler(address, state string, results chan<- string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; base-uri 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		q, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil || r.Host != address || r.Method != "GET" || r.URL.IsAbs() || r.URL.EscapedPath() != "/ensemble/return" ||
			len(q) != 2 || len(q["state"]) != 1 || len(q["code"]) != 1 || q.Get("state") != state || !terminal.Secret(q.Get("code")) {
			http.Error(w, "Unexpected response. Return to your terminal.", http.StatusBadRequest)
			return
		}
		select {
		case results <- q.Get("code"):
			_, _ = io.WriteString(w, "Approval received. Return to your terminal to confirm sign-in. You can close this tab.")
		default:
			http.Error(w, "Response already received.", http.StatusConflict)
		}
	})
}

func (p terminalProfile) browser(ctx context.Context, control bool, out io.Writer, open func(string) error) (terminal.Exchange, string, error) {
	var in terminal.Exchange
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return in, "", errors.New("could not open a loopback callback")
	}
	defer ln.Close()
	in.Verifier = oauth2.GenerateVerifier()
	in.Request = terminal.Request{Principal: p.Principal, Control: control, Port: ln.Addr().(*net.TCPAddr).Port,
		State: oauth2.GenerateVerifier(), Challenge: oauth2.S256ChallengeFromVerifier(in.Verifier)}
	if !in.Valid() {
		return in, "", errors.New("invalid pairing request")
	}
	received := make(chan string, 1)
	serveErr := make(chan error, 1)
	srv := &http.Server{ErrorLog: servicelog.HTTPErrorLog(), Handler: callbackHandler(ln.Addr().String(), in.State, received),
		ReadHeaderTimeout: 3 * time.Second, WriteTimeout: 3 * time.Second, MaxHeaderBytes: 4096, IdleTimeout: 3 * time.Second}
	srv.SetKeepAlivesEnabled(false)
	go func() { serveErr <- srv.Serve(ln) }()
	defer srv.Close()
	address := p.origin + "/#" + in.Fragment()
	access := "Read only"
	if control {
		access = "Read and control"
	}
	fmt.Fprintf(out, "Sign in as %s in %s/%s · %s\nMatch %s in the browser on this computer.\n%s\n", p.User, p.Tenant, p.Space, access, in.Match(p.origin), address)
	if err = open(address); err != nil {
		fmt.Fprintln(out, "Open the address above in your browser on this computer.")
	}
	select {
	case <-ctx.Done():
		return in, "", ctx.Err()
	case <-serveErr:
		return in, "", errors.New("loopback callback stopped")
	case code := <-received:
		finish, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(finish)
		return in, code, nil
	}
}

func (p terminalProfile) signIn(ctx context.Context, control bool, out io.Writer, open func(string) error) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	if _, err := keyring.Get(terminalService, p.key()); err == nil {
		return errors.New("this profile has a saved credential. Run ensemble logout before replacing it")
	} else if !errors.Is(err, keyring.ErrNotFound) {
		return errors.New("the system credential store is unavailable. Unlock it and retry")
	}
	in, code, err := p.browser(ctx, control, out, open)
	if err != nil {
		return err
	}
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", p.origin+"/auth/terminal/exchange", bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+code)
	req.Header.Set("Content-Type", "application/json")
	// Never echo a remote error body or forward the ticket on a redirect.
	client := http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return errors.New("could not reach the terminal exchange. Review the terminal list in Workspace")
	}
	defer res.Body.Close()
	var grant terminal.Session
	if res.StatusCode != 200 || strictjson.Decode(res.Body, &grant, 2048) != nil {
		return errors.New("terminal approval expired or rejected. Retry from this computer")
	}
	actor, enabled, ok := terminal.ParseToken(grant.Access)
	if !ok || actor != p.Principal || enabled != control || grant.Expires.IsZero() {
		return errors.New("invalid terminal receipt")
	}
	if keyring.Set(terminalService, p.key(), grant.Access) != nil {
		_ = p.revoke(ctx, grant.Access)
		return errors.New("credential store failed. Verify revocation in Workspace")
	}
	fmt.Fprintf(out, "Signed in until %s at the latest. Browser sign-out or identity renewal ends access earlier.\n", grant.Expires.Local().Format(time.RFC1123))
	return nil
}
func (p terminalProfile) revoke(ctx context.Context, token string) error {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", p.origin+"/auth/terminal/logout", strings.NewReader("{}"))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return errors.New("remote revocation failed")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 && res.StatusCode != 401 {
		return errors.New("remote revocation failed")
	}
	return nil
}
func (p terminalProfile) signedOut(ctx context.Context) error {
	token, err := p.read()
	if err != nil {
		return err
	}
	remote := p.revoke(ctx, token)
	if err = keyring.Delete(terminalService, p.key()); err != nil {
		return errors.New("could not remove the saved terminal credential")
	}
	if remote != nil {
		return errors.New("local credential removed. Remote revocation was not confirmed. Revoke the session in Workspace")
	}
	return nil
}
func terminalCommand(ctx context.Context, args []string) error {
	p, err := profile()
	if err != nil {
		return err
	}
	switch args[0] {
	case "login":
		if len(args) == 1 || len(args) == 2 && args[1] == "--control" {
			return p.signIn(ctx, len(args) == 2, os.Stdout, openPage)
		}
	case "logout":
		if len(args) == 1 {
			return p.signedOut(ctx)
		}
	}
	return errors.New("use ensemble login [--control] or ensemble logout")
}
