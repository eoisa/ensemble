//go:build !wasip1

// Only the offline owner tool needs the original survey and later observations.
// Keep them out of the protected function checker.
package project

import (
	"encoding/csv"
	"errors"
	"io"
	"reflect"
	"slices"
	"strings"
)

// FollowUp reuses the original column meanings, filter and count limits.
// The caller only supplies new observations. Nothing here runs project code.
func (m Measurement) FollowUp(original Baseline, data, period string) (Baseline, error) {
	var zero Baseline
	before, err := m.calculate()
	if err != nil || !validLabel(m.Name) || !reflect.DeepEqual(before, original) {
		return zero, errors.New("original counts do not match the reviewed baseline")
	}
	next := m
	next.CSV = data
	after, err := next.calculate()
	if err != nil {
		return zero, err
	}
	if len(after.Rates) != len(before.Rates) {
		return zero, errors.New("the follow-up must cover the original groups")
	}
	for _, row := range before.Rates {
		if !slices.ContainsFunc(after.Rates, func(r Rate) bool { return r.Group == row.Group }) {
			return zero, errors.New("the follow-up must cover the original groups")
		}
	}
	// The optional period column is an operator-specified cohort key.
	// Reject reuse across windows, including reuse in another measured group.
	var header []string
	prior := map[string]bool{}
	for i, raw := range []string{m.CSV, data} {
		r := csv.NewReader(strings.NewReader(raw))
		fields, err := r.Read()
		if err != nil || i == 1 && !slices.Equal(header, fields) {
			return zero, errors.New("use the original CSV header and column order")
		}
		header = fields
		if period == "" {
			continue
		}
		index := slices.Index(header, period)
		group := slices.Index(header, m.Group)
		filter := -1
		if m.Filter != nil {
			filter = slices.Index(header, m.Filter.Column)
		}
		if index < 0 || index == filter || period == m.Group || period == m.Successes || period == m.Trials {
			return zero, errors.New("choose a separate period column in the CSV")
		}
		seen := map[[2]string]bool{}
		for {
			row, err := r.Read()
			if err == io.EOF {
				break
			}
			if err != nil {
				return zero, errors.New("invalid observation row")
			}
			if filter >= 0 && row[filter] != m.Filter.Equals {
				continue
			}
			label := row[index]
			key := [2]string{row[group], label}
			if !validLabel(label) || seen[key] || i == 1 && prior[label] {
				return zero, errors.New("use one row per group and period, with distinct periods before and after")
			}
			seen[key] = true
			if i == 0 {
				prior[label] = true
			}
		}
	}
	return after, nil
}
