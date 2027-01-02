package httpapi

import (
	"net/http"

	"github.com/eoisa/ensemble/internal/core"
)

func (s *Server) workflow(w http.ResponseWriter, r *http.Request) {
	v, ok := s.principal(w, r)
	if !ok {
		return
	}
	if v.application == "" {
		fail(w, core.ErrDenied)
		return
	}
	id := r.PathValue("id")
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		s.read(w, r, v, s.Store.View, func(t *core.Tx, _ *http.Request) (any, error) {
			if id == "" {
				return t.Workflows(v.application, r.URL.Query().Get("after"))
			}
			return t.Workflow(v.application, id)
		})
		return
	}
	var plan core.WorkflowPlan
	var cmd core.WorkflowCommand
	var body any = &cmd
	if id == "" {
		body = &plan
	}
	if !decode(w, r, body) {
		return
	}
	var out core.Receipt
	err := s.Store.Write(r.Context(), v.p, func(t *core.Tx) error {
		if err := v.check(t, false); err != nil {
			return err
		}
		var err error
		out, err = t.Command(r.Header.Get("Idempotency-Key"), v.application+":"+r.URL.Path, body, func() (core.Receipt, error) {
			if id == "" {
				return t.CreateWorkflow(v.application, plan)
			}
			return t.CommandWorkflow(v.application, id, cmd)
		})
		return err
	})
	if err != nil {
		fail(w, err)
		return
	}
	send(w, 200, out)
}
