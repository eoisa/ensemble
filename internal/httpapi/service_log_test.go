package httpapi

import (
	"bytes"
	"fmt"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestRequestServiceLog(t *testing.T) {
	var output bytes.Buffer
	saved := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&output, nil)))
	defer slog.SetDefault(saved)
	const private = "private-synthetic-post"
	w := httptest.NewRecorder()
	fail(w, fmt.Errorf("%s: %w", private, &pgconn.PgError{Code: "57014", Message: private, Detail: private}))
	if w.Code != 500 || !strings.Contains(w.Body.String(), "service error") || !strings.Contains(output.String(), `"cause":"query_canceled"`) || strings.Contains(w.Body.String()+output.String(), private) {
		t.Fatal("private detail in request failure or unexpected category")
	}
}
