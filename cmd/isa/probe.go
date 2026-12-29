package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"time"

	"github.com/eoisa/isa-harness/internal/config"
)

// A scratch image has no shell or curl. Probe only the local API, through
// the same Host check as the public proxy and without any credentials.
func probe(ctx context.Context, cfg *config.Config, listen string) error {
	origin, err := url.Parse(cfg.Origin)
	if err != nil {
		return err
	}
	if cfg.Demo {
		listen = origin.Host
	}
	host, port, err := net.SplitHostPort(listen)
	number, parseErr := strconv.Atoi(port)
	if err != nil || parseErr != nil || number < 1 || number > 65535 {
		return errors.New("invalid listener")
	}
	switch host {
	case "", "0.0.0.0", "localhost":
		host = "127.0.0.1"
	case "::":
		host = "::1"
	}
	if !net.ParseIP(host).IsLoopback() {
		return errors.New("probe requires a loopback or wildcard listener")
	}
	client := http.Client{Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	read := func(path string, limit int64) ([]byte, error) {
		req, err := http.NewRequestWithContext(ctx, "GET", "http://"+net.JoinHostPort(host, port)+path, nil)
		if err != nil {
			return nil, err
		}
		req.Host = origin.Host
		res, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("readiness check returned HTTP %d", res.StatusCode)
		}
		return io.ReadAll(io.LimitReader(res.Body, limit))
	}
	health, err := read("/readyz", 1024)
	if err != nil {
		return err
	}
	var v struct {
		OK bool `json:"ok"`
	}
	if json.Unmarshal(health, &v) != nil || !v.OK {
		return errors.New("API is not ready")
	}
	index, err := read("/", 64<<10)
	if err != nil {
		return err
	}
	matches := regexp.MustCompile(`src="(/assets/[A-Za-z0-9._-]+[.]js)"`).FindSubmatch(index)
	if len(matches) != 2 {
		return errors.New("compiled console is missing")
	}
	js, err := read(string(matches[1]), 1024)
	if err != nil {
		return err
	}
	if len(js) < 100 || js[0] == '<' {
		return errors.New("console asset is missing")
	}
	return nil
}
