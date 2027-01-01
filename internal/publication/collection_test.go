package publication

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/eoisa/ensemble/internal/core"
)

type alteredListing struct {
	*fake
	path   string
	after  int
	change func(*http.Response, string) string
	visits int
}

func (a *alteredListing) RoundTrip(req *http.Request) (*http.Response, error) {
	res, err := a.fake.RoundTrip(req)
	if err != nil || req.Method != http.MethodGet || req.URL.Path != "/repos/fiction/sample"+a.path {
		return res, err
	}
	a.visits++
	if a.visits <= a.after {
		return res, nil
	}
	raw, err := io.ReadAll(res.Body)
	res.Body.Close()
	if err != nil {
		a.t.Fatal(err)
	}
	if res.Header == nil {
		res.Header = make(http.Header)
	}
	res.Body = io.NopCloser(strings.NewReader(a.change(res, string(raw))))
	return res, nil
}

func beforeListing(t *testing.T, step string) (*Publisher, *fake, core.Dispatch) {
	t.Helper()
	p, f, d := fixtureBroker(t)
	for _, target := range []string{"1-branch", "2-pull-request", "3-checks", "4-issue"} {
		d.Effect = core.Effect{Target: target}
		if target == step {
			return p, f, d
		}
		r := p.Publish(t.Context(), d)
		if r.Reference == "" || r.Unknown || r.Failed || r.Pending || r.Head != afterID {
			t.Fatal(target, r)
		}
		d.Steps = append(d.Steps, core.Effect{Target: target, State: "confirmed", Reference: r.Reference, Head: r.Head})
	}
	t.Fatal(step)
	return nil, nil, d
}

func TestIncompleteListings(t *testing.T) {
	type edit func(*http.Response, string) string
	check := func(step, path, name string, change edit) {
		t.Run(step+"/"+name, func(t *testing.T) {
			p, f, d := beforeListing(t, step)
			broken := &alteredListing{fake: f, path: path, change: change}
			p.Transport = broken
			writes := f.posts
			for _, retry := range []bool{false, true} {
				d.Reconcile = retry
				r := p.Publish(t.Context(), d)
				if f.posts != writes || r.Failed == retry || r.Unknown != retry || r.Pending || r.Reference != "" || r.Head != "" || strings.Contains(r.Detail, "hidden detail") {
					t.Fatal("unreliable read", retry, r)
				}
			}
			if broken.visits != 2 {
				t.Fatal("did not inspect both replies", broken.visits)
			}
		})
	}
	replace := func(before, after string) edit {
		return func(_ *http.Response, body string) string { return strings.Replace(body, before, after, 1) }
	}
	fill := func(text string) edit { return func(_ *http.Response, _ string) string { return text } }
	status := func(code int) edit {
		return func(r *http.Response, body string) string { r.StatusCode = code; return body }
	}
	paged := func(r *http.Response, body string) string {
		r.Header.Add("Link", "")
		r.Header.Add("Link", `<https://example.invalid/page2>; rel="next"`)
		return body
	}
	for _, target := range []struct{ step, path string }{{"2-pull-request", "/pulls"}, {"4-issue", "/issues/7/comments"}} {
		check(target.step, target.path, "inaccessible", status(404))
		check(target.step, target.path, "partial", status(206))
		check(target.step, target.path, "pages", paged)
		check(target.step, target.path, "range", func(r *http.Response, body string) string { r.Header.Set("Content-Range", "items 0-9/30"); return body })
		check(target.step, target.path, "null", fill("null"))
		check(target.step, target.path, "null item", fill("[null]"))
	}
	check("1-branch", "/git/ref/heads/ensemble/mission_a", "misleading branch response", paged)
	check("1-branch", "/git/trees/"+baseTree, "missing completeness", replace(`"truncated"`, `"unknown"`))
	check("1-branch", "/git/trees/"+baseTree, "duplicate key", replace(`"truncated"`, `"Truncated":true,"truncated"`))
	for name, rows := range map[string]string{
		"missing actor":    `[{"id":1,"body":"hidden detail"}]`,
		"unidentified":     `[{"user":{"id":1},"body":"hidden detail"}]`,
		"missing text":     `[{"user":{"id":1},"id":2}]`,
		"blank text":       `[{"user":{"id":1},"id":2,"body":" "}]`,
		"repeated id":      `[{"user":{"id":5},"id":2,"body":"x"},{"user":{"id":1},"id":2,"body":"y"}]`,
		"ambiguous marker": `[{"user":{"id":42},"id":2,"body":"hidden detail","Body":"hello"}]`,
	} {
		check("4-issue", "/issues/7/comments", name, fill(rows))
	}
	for name, change := range map[string]edit{
		"missing count":   replace(`"total_count"`, `"unknown"`),
		"incomplete":      replace(`"total_count":1`, `"total_count":2`),
		"missing runs":    fill(`{"total_count":0}`),
		"null runs":       fill(`{"total_count":0,"check_runs":null}`),
		"empty run id":    replace(`"id":91`, `"id":0`),
		"blank name":      replace(`"name":"test"`, `"name":" "`),
		"ambiguous state": replace(`"conclusion"`, `"conclusion":"failure","conclusion"`),
		"wrong head":      replace(afterID, baseID),
		"repeated id": func(_ *http.Response, body string) string {
			body = strings.Replace(body, `"total_count":1`, `"total_count":2`, 1)
			return strings.Replace(body, "]", `,{"id":91,"name":"extra","head_sha":"`+afterID+`"}]`, 1)
		},
	} {
		check("3-checks", "/commits/"+afterID+"/check-runs", name, change)
	}
}

func TestLostListingAfterWrite(t *testing.T) {
	for _, target := range []struct{ step, path string }{{"2-pull-request", "/pulls"}, {"4-issue", "/issues/7/comments"}} {
		t.Run(target.step, func(t *testing.T) {
			p, f, d := beforeListing(t, target.step)
			broken := &alteredListing{fake: f, path: target.path, after: 1, change: func(r *http.Response, body string) string { r.StatusCode = 404; return body }}
			p.Transport = broken
			writes := f.posts
			for _, retry := range []bool{false, true} {
				d.Reconcile = retry
				r := p.Publish(t.Context(), d)
				if f.posts != writes+1 || !r.Unknown || r.Failed || r.Pending || r.Reference != "" {
					t.Fatal("ambiguous readback", retry, r)
				}
			}
			p.Transport = f
			r := p.Publish(t.Context(), d)
			if broken.visits != 3 || f.posts != writes+1 || r.Unknown || r.Failed || r.Pending || r.Reference == "" || r.Head != afterID {
				t.Fatal("failed to confirm original write", r)
			}
		})
	}
}
