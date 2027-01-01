package httpapi

import (
	"fmt"
	"net/http"
	"strings"
	"sync"

	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/workset"
)

// Bound the cost of large uploads independently of normal commands. Do
// all parsing outside database transactions. Authority is required before
// reading any bytes and rechecked with the same session at insertion.
func (s *Server) corpusImporter() http.HandlerFunc {
	var lock sync.Mutex
	busy := map[string]bool{}
	return func(w http.ResponseWriter, r *http.Request) {
		v, ok := s.principal(w, r)
		if !ok {
			return
		}
		if s.Evaluators[v.p.Scope] == "" || v.role != "admin" {
			fail(w, core.ErrDenied)
			return
		}
		if strings.TrimSpace(strings.Split(r.Header.Get("Content-Type"), ";")[0]) != "application/x-ndjson" || !core.ValidID(r.Header.Get("Idempotency-Key")) || r.ContentLength > workset.MaxBytes {
			fail(w, core.ErrInvalid)
			return
		}
		id := r.PathValue("id")
		checksum := s.Evaluators[v.p.Scope]
		var selection core.TrialSource
		var pin, manifest, template string
		if id != "" {
			// Pin the original reviewer identity, local guest and candidate
			// before reading any examples. Each digest only narrows authority.
			var ok bool
			pin, manifest, ok = strings.Cut(r.Header.Get("X-Ensemble-Delivery"), "/")
			// A matrix additionally requires the original, approved manifest.
			// The second component still pins the post-change program.
			var matrix bool
			manifest, template, matrix = strings.Cut(manifest, "/")
			if !s.Config.Demo || v.terminal != "" || !ok || matrix && !workset.Fingerprint(template) || !workset.Fingerprint(pin) || !workset.Fingerprint(manifest) ||
				len(r.Header.Values("X-Ensemble-View")) != 1 || len(r.Header.Values("X-Ensemble-Delivery")) != 1 ||
				len(r.Header.Values("X-Ensemble-Device")) != 1 || s.DeviceBinding != core.DeviceBinding(checksum) ||
				r.Header.Get("X-Ensemble-Device") != s.DeviceBinding || s.Config.Workspace(v.p.Scope).EvaluationEngine() != "" {
				fail(w, core.ErrDenied)
				return
			}
		} else if len(r.Header.Values("X-Ensemble-Delivery")) != 0 {
			fail(w, core.ErrInvalid)
			return
		}
		check := func(t *core.Tx) error {
			if !t.Actor.Admin() || t.Workspace.Frozen {
				return core.ErrDenied
			}
			return v.check(t, true)
		}
		ctx := r.Context()
		if err := s.Store.View(ctx, v.p, func(t *core.Tx) error {
			if err := check(t); err != nil || id == "" {
				return err
			}
			var err error
			selection, err = t.TrialSource(id, pin, checksum)
			return err
		}); err != nil {
			fail(w, err)
			return
		}
		lock.Lock()
		if busy[v.p.Tenant] || len(busy) >= 2 {
			lock.Unlock()
			fail(w, core.ErrLimit)
			return
		}
		busy[v.p.Tenant] = true
		lock.Unlock()
		defer func() { lock.Lock(); delete(busy, v.p.Tenant); lock.Unlock() }()
		set, err := workset.Parse(http.MaxBytesReader(w, r.Body, workset.MaxBytes))
		if err != nil {
			fail(w, fmt.Errorf("%w: %s", core.ErrInvalid, err))
			return
		}
		if s.Config.Workspace(v.p.Scope).EvaluationEngine() != set.Manifest().Engine || !s.Config.MatrixLimits(v.p.Scope).Permits(set.Manifest()) {
			fail(w, core.ErrDenied)
			return
		}
		response := set.Manifest()
		var trial core.PreparedTrial
		if id != "" {
			if (set.Manifest().Matrix != "") != (template != "") || template != "" && set.Manifest().Digest != template {
				fail(w, core.ErrDenied)
				return
			}
			trial, err = selection.Prepare(set, manifest)
			if err != nil {
				fail(w, err)
				return
			}
			response = trial.Manifest()
		}
		var result core.Receipt
		err = s.Store.Write(ctx, v.p, func(t *core.Tx) error {
			if err := check(t); err != nil {
				return err
			}
			if id != "" {
				settings, err := s.missionSettings(t, core.NewMission{Mode: core.Evaluation})
				if err != nil {
					return err
				}
				settings.MatrixID = template
				result, err = t.StartTrial(r.Header.Get("Idempotency-Key"), r.URL.Path, trial, settings)
				return err
			}
			var err error
			result, err = t.Command(r.Header.Get("Idempotency-Key"), r.URL.Path, set.Manifest(), func() (core.Receipt, error) { return t.ImportCorpus(set) })
			return err
		})
		if err != nil {
			fail(w, err)
			return
		}
		send(w, http.StatusOK, struct {
			core.Receipt
			Manifest workset.Manifest `json:"manifest"`
		}{result, response})
	}
}
