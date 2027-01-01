package servicelog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/jackc/pgx/v5/pgconn"
)

type unprintable struct{}

func (unprintable) Error() string { panic("tried to format private text") }

func TestServiceCauses(t *testing.T) {
	const private = "private-synthetic-customer-value"
	var examples = []struct {
		err  error
		want string
	}{
		{unprintable{}, "internal"},
		{fmt.Errorf("%s: %w", private, core.ErrConfiguration), "configuration_changed"},
		{errors.Join(errors.New(private), context.DeadlineExceeded), "deadline"},
		{fmt.Errorf("%s: %w", private, context.Canceled), "canceled"},
		{&net.OpError{Op: private, Err: errors.New(private)}, "network"},
		{&os.PathError{Path: private, Err: os.ErrPermission}, "file_permission"},
		{&os.PathError{Path: private, Err: os.ErrNotExist}, "file_missing"},
		{core.ErrPoolLogin, "pool_login"},
		{core.ErrGroupStale, "grant_expired"},
		{core.ErrInvalid, "invalid"},
		{core.ErrLimit, "limit"},
		{core.ErrConflict, "conflict"},
		{core.ErrDenied, "permission"},
		{&pgconn.ParseConfigError{ConnString: private}, "database_connection"},
	}
	for _, e := range examples {
		if got := Cause(e.err); got != e.want {
			t.Errorf("want %s, got %s", e.want, got)
		}
	}
	for code, want := range map[string]string{
		"23505": "duplicate", "42501": "database_permission", "57014": "query_canceled", "40P01": "deadlock",
		"40001": "serialization", "53300": "connection_limit", "28P01": "database_login", "28000": "database_login",
		"OTHER": "database", private: "database",
	} {
		driver := &pgconn.PgError{Code: code, Message: private, Detail: private, Hint: private}
		if got := Cause(fmt.Errorf("%s: %w", private, driver)); got != want {
			t.Errorf("want %s, got %s", want, got)
		}
	}
}

func TestHTTPServerErrorsStayPrivate(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	defer slog.SetDefault(old)
	const secret = "synthetic-review-comment"
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(secret) }))
	srv.Config.ErrorLog = HTTPErrorLog()
	srv.Start()
	defer srv.Close()
	resp, err := srv.Client().Get(srv.URL + "/private-test")
	if err == nil {
		resp.Body.Close()
		t.Fatal("unexpected response after handler stopped")
	}
	srv.Close()
	var event map[string]any
	if strings.Contains(buf.String(), secret) || strings.Contains(buf.String(), "private-test") || json.Unmarshal(buf.Bytes(), &event) != nil || event["cause"] != "http" || len(event) != 4 {
		t.Fatal("unbounded HTTP error output")
	}
}
