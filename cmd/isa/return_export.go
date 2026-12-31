package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"reflect"
	"time"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/strictjson"
)

var errReturnReceipt = errors.New("stop receipt changed or is incomplete. Check the generation and local returns before exporting again")

// Hold the bounded export until all pages for this generation agree.
// Each call checks current authority. Never emit a partial receipt when
// access ends or the record changes between requests.
func (c apiClient) exportReturns(ctx context.Context, id string, generation int, dst io.Writer) error {
	if !core.ValidID(id) || generation < 1 {
		return errReturnReceipt
	}
	root := fmt.Sprintf("/v1/missions/%s/recall?generation=%d&export=returns", id, generation)
	var summary core.Recall
	attempts, tasks := map[string]bool{}, map[string]bool{}
	rows := []core.RecalledWork{}
	var last, resolved time.Time
	maximum, unknown := 0, 0
	after := ""
	for {
		path := root
		if after != "" {
			path += "&after=" + url.QueryEscape(after)
		}
		var r core.Recall
		if err := c.returnPage(ctx, path, &r); err != nil {
			return err
		}
		page := r.Work
		r.Work = core.Page[core.RecalledWork]{}
		if r.Mission != id || r.Generation != generation || r.Revision < 1 || page.Revision != r.Revision ||
			r.Assigned < 0 || r.Assigned > 35000 || r.Returned != r.Assigned ||
			r.Actor == "" || r.State == "" || r.Previous < 0 || r.Previous >= r.Generation ||
			r.EarlierMissing < 0 || r.AtRisk < 0 || r.UnknownEffects < 0 ||
			r.StartedAt.IsZero() || r.LockedAt.Before(r.StartedAt) || r.FencedAt.Before(r.LockedAt) ||
			len(page.Items) != min(r.Assigned-len(rows), core.ReturnPageSize) {
			return errReturnReceipt
		}
		if after == "" {
			summary = r
		} else if !reflect.DeepEqual(summary, r) {
			return errReturnReceipt
		}
		for _, w := range page.Items {
			if !core.ValidID(w.Attempt) || !core.ValidID(w.Task) || attempts[w.Attempt] || tasks[w.Task] || w.ReturnedAt == nil || w.ReturnedAt.Before(r.FencedAt) {
				return errReturnReceipt
			}
			switch w.Bill {
			case "unknown":
				unknown++
			case "settled":
			default:
				return errReturnReceipt
			}
			if w.ResolvedAt != nil {
				if w.Bill != "settled" || w.ResolvedAt.Before(r.FencedAt) {
					return errReturnReceipt
				}
				switch w.Resolution {
				case "maximum":
					maximum++
				case "worker":
				default:
					return errReturnReceipt
				}
				if w.ResolvedAt.After(resolved) {
					resolved = *w.ResolvedAt
				}
			} else if w.Resolution != "" {
				return errReturnReceipt
			}
			if w.ReturnedAt.After(last) {
				last = *w.ReturnedAt
			}
			attempts[w.Attempt], tasks[w.Task] = true, true
			rows = append(rows, w)
		}
		if len(rows) == r.Assigned {
			// Unknown bills are mission-wide. They can include other stops.
			if page.Next != "" || maximum != r.Maximum || unknown > r.UnknownBills ||
				!sameLatest(r.LastReturn, last) || !sameLatest(r.LastResolution, resolved) {
				return errReturnReceipt
			}
			break
		}
		if len(page.Items) == 0 || page.Next != rows[len(rows)-1].Attempt {
			return errReturnReceipt
		}
		after = page.Next
	}
	summary.Work = core.Page[core.RecalledWork]{Revision: summary.Revision, Items: rows}
	return json.NewEncoder(dst).Encode(summary)
}

func sameLatest(summary *time.Time, observed time.Time) bool {
	if summary == nil {
		return observed.IsZero()
	}
	return !observed.IsZero() && observed.Equal(*summary)
}

func (c apiClient) returnPage(ctx context.Context, path string, page *core.Recall) error {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	res, err := c.request(ctx, "GET", path, nil)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if err := strictjson.Decode(res.Body, page, 1<<20); err != nil {
		return errReturnReceipt
	}
	return nil
}
