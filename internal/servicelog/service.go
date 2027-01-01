// Package servicelog keeps shared API and worker logs independent of
// request data, account details and private database values.
package servicelog

import (
	"context"
	"errors"
	"io/fs"
	"log"
	"log/slog"
	"net"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/jackc/pgx/v5/pgconn"
)

// DatabaseError reports whether the driver can carry private values such
// as a connection string or an offending row into an operator command.
func DatabaseError(err error) bool {
	var db *pgconn.PgError
	var conn *pgconn.ConnectError
	var parse *pgconn.ParseConfigError
	return errors.As(err, &db) || errors.As(err, &conn) || errors.As(err, &parse)
}

// Cause emits a closed set of labels. Do not copy even parts of Error(),
// connection strings, SQL, driver fields or a provider response here.
func Cause(err error) string {
	switch {
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline"
	case errors.Is(err, core.ErrConfiguration):
		return "configuration_changed"
	case errors.Is(err, core.ErrPoolLogin):
		return "pool_login"
	case errors.Is(err, core.ErrDenied):
		return "permission"
	case errors.Is(err, core.ErrLimit):
		return "limit"
	case errors.Is(err, core.ErrStale):
		return "grant_expired"
	case errors.Is(err, core.ErrConflict):
		return "conflict"
	case errors.Is(err, core.ErrInvalid):
		return "invalid"
	case errors.Is(err, fs.ErrPermission):
		return "file_permission"
	case errors.Is(err, fs.ErrNotExist):
		return "file_missing"
	}
	var db *pgconn.PgError
	if errors.As(err, &db) && db != nil {
		switch db.Code {
		case "40001":
			return "serialization"
		case "40P01":
			return "deadlock"
		case "57014":
			return "query_canceled"
		case "23505":
			return "duplicate"
		case "42501":
			return "database_permission"
		case "53300":
			return "connection_limit"
		case "28P01", "28000":
			return "database_login"
		default:
			return "database"
		}
	}
	var conn *pgconn.ConnectError
	var parse *pgconn.ParseConfigError
	if errors.As(err, &conn) || errors.As(err, &parse) {
		return "database_connection"
	}
	var transport *net.OpError
	if errors.As(err, &transport) {
		return "network"
	}
	return "internal"
}

// HTTPErrorLog replaces net/http's free-form fallback, including handler
// panic text and URLs. Keep one indication per write, independent of size.
func HTTPErrorLog() *log.Logger { return log.New(httpEvents{}, "", 0) }

type httpEvents struct{}

func (httpEvents) Write(b []byte) (int, error) {
	slog.Error("HTTP server reported an error", "cause", "http")
	return len(b), nil
}
