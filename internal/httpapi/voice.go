package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/eoisa/isa-harness/internal/core"
)

// Only interactive, same-origin sessions may open a microphone stream. Retain
// just the session cookie for revalidation, never the HTTP body or offer.
func (s *Server) offer(w http.ResponseWriter, r *http.Request) {
	v, ok := s.principal(w, r)
	if !ok {
		return
	}
	cfg := s.Config.Workspace(v.p.Scope)
	cookie, err := r.Cookie("isa_session")
	if err != nil || r.Header.Get("Authorization") != "" || s.Voice == nil || cfg == nil || (!s.Config.Demo && !cfg.Voice) {
		fail(w, core.ErrDenied)
		return
	}
	var payload struct {
		ID  string `json:"id"`
		SDP string `json:"sdp"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 65536)
	if !decode(w, r, &payload) {
		return
	}
	if !core.ValidID(payload.ID) || len(payload.ID) < 20 {
		fail(w, core.ErrInvalid)
		return
	}
	key := v.p.Tenant + "/" + v.p.Space + "/" + v.p.User
	if r.URL.Path == "/v1/voice/end" {
		s.Voice.End(key, payload.ID)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	session := &http.Request{Header: make(http.Header)}
	session.AddCookie(cookie)
	authorized := func(ctx context.Context) bool {
		p, ok, _ := s.auth.authenticate(session)
		if !ok || p != v.p {
			return false
		}
		child, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		return s.Store.View(child, p, func(t *core.Tx) error {
			if t.Actor.Role == "service" {
				return core.ErrDenied
			}
			return nil
		}) == nil
	}
	if !authorized(r.Context()) {
		fail(w, core.ErrDenied)
		return
	}
	answer, err := s.Voice.Answer(key, payload.ID, payload.SDP, authorized)
	if err != nil {
		send(w, http.StatusUnprocessableEntity, map[string]string{"error": "Voice is unavailable. Close other recording sessions and retry."})
		return
	}
	if r.Context().Err() != nil {
		s.Voice.End(key, payload.ID)
		return
	}
	send(w, 200, map[string]string{"sdp": answer})
}
