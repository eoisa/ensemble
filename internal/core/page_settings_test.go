package core

import (
	"errors"
	"slices"
	"testing"

	"github.com/eoisa/isa-harness/internal/capacity"
)

// The pool reuses connections across callers. A page may be empty, fail
// its marker check, stop streaming early or run within another lookup.
func TestPageSettings(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id := makeMission(t, s, p, Micro, false)
	job := take(t, s, p, 0)
	if err := s.View(t.Context(), p, func(tx *Tx) error {
		m, err := tx.Mission(id)
		if err != nil {
			return err
		}
		for mask := range 16 {
			settings := []string{"on", "on", "on", "on"}
			for i := range settings {
				if mask&(1<<i) != 0 {
					settings[i] = "off"
				}
			}
			tx.exec(`SELECT set_config('enable_seqscan',$1,true),set_config('enable_bitmapscan',$2,true),set_config('enable_sort',$3,true),set_config('jit',$4,true)`, settings[0], settings[1], settings[2], settings[3])
			assert := func(expect []string) {
				t.Helper()
				var got []string
				if !tx.read(`SELECT ARRAY[current_setting('enable_seqscan'),current_setting('enable_bitmapscan'),current_setting('enable_sort'),current_setting('jit')]`, &got) || !slices.Equal(got, expect) {
					t.Fatal("page settings changed", expect, got, tx.failure)
				}
			}
			assert(settings)
			noScans := []string{"off", "off", "off", "off"}
			restore := tx.preferRange()
			assert(noScans)
			if _, err := tx.History(HistoryQuery{After: id}); err != nil {
				return err
			}
			assert(noScans)
			if _, err := tx.Detail(id); err != nil {
				return err
			}
			assert(noScans)
			restore()
			assert(settings)
			if _, err := tx.Detail(id); err != nil {
				return err
			}
			assert(settings)
			if _, err := tx.Tasks(m, job.Task.ID, "running"); err != nil {
				return err
			}
			assert(settings)
			if _, err := tx.Expenses(m, job.Task.Attempt); err != nil {
				return err
			}
			assert(settings)
			if _, err := tx.Tasks(m, "absent", ""); !errors.Is(err, ErrMissing) {
				t.Fatal("missing task marker", err)
			}
			assert(settings)
			if _, err := tx.Expenses(m, "absent"); !errors.Is(err, ErrMissing) {
				t.Fatal("missing expense marker", err)
			}
			assert(settings)
			if _, err := tx.History(HistoryQuery{After: "absent"}); !errors.Is(err, ErrMissing) {
				t.Fatal("missing history marker", err)
			}
			assert(settings)
			end := errors.New("stop reading")
			err = tx.eachAssignment(m, capacity.Window{}, "", 1, func(capacity.Assignment) error { return end })
			if !errors.Is(err, end) {
				t.Fatal("page callback", err)
			}
			assert(settings)
		}
		return tx.failure
	}); err != nil {
		t.Fatal(err)
	}
}
