package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/eoisa/ensemble/internal/capacity"
	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/workset"
)

const help = `ensemble · mission control

  ensemble login [--control]                        Link a terminal to your browser session
  ensemble logout                                   Revoke and remove the saved terminal credential
  ensemble decisions MISSION                        List decisions and the protected review link
  ensemble open MISSION                             Open mission controls in your browser
  ensemble init | migrate | serve                   Set up or start the control service
  ensemble key-digest                               Read a model key from a pipe and print its digest
  ensemble stage-capacity CONFIG PLAN MATRIX TARGET LOST_REPLICAS
                                                    Check matrix slots and retries under worker loss
  ensemble stage-capacity CONFIG PLAN MATRIX TARGET --nodes N PODS
                                                    Check losing the busiest N nodes from a Pod list
  ensemble stage-review CONFIG PLAN ...             Compare two or more workspace deployments offline
  ensemble stage PLAN.json                          Render Kubernetes resources for one workspace
  ensemble validate [--worker|--publisher]          Check configuration locally without network access
  ensemble model-check TENANT/SPACE [--contact-models REVIEW_SHA256]
                                                    Review model routes or check provider metadata
  ensemble github-check TENANT/SPACE RECEIPT.json [--contact-github REVIEW_SHA256]
                                                    Preview GitHub reads, then verify the approved selection
  ensemble db-access show LOGIN                     Inspect a dedicated database login
  ensemble db-access allow|revoke LOGIN CASE        Bind or retire a dedicated login offline
  ensemble sync                                     Apply changed policies and pause affected workspaces
  ensemble retirement inventory TENANT SPACE        Inspect offline counts and blockers
  ensemble retirement plan REVIEW.json              Recheck the request and preview removal
  ensemble retirement apply REVIEW.json --approve DIGEST
                                                    Remove the approved workspace offline
  ensemble retirement verify TENANT SPACE --proof DIGEST
                                                    Test a database against a saved receipt
  ensemble recover CASE                             Quarantine a restored offline database
  ensemble clear-restore REVIEWS.json               Accept recovery evidence and keep work frozen
  ensemble worker                                   Start a worker pool without an API listener
  ensemble probe                                    Check local API readiness and embedded console
  ensemble run [--forum] "Make onboarding better."  Start a local mission
  ensemble run --wait-for-input GOAL                Require your answer before assigning a lead
  ensemble run --team-only GOAL                     Include the mission discussion only
  ensemble run --follow ID [--follow ID] GOAL       Also follow up to four public discussions
  ensemble tools example WASM                       Print sample activation tool policy
  ensemble tools                                    List workspace-approved analysis tools
  ensemble preview --device [--change] GOAL         Check local limits without starting
  ensemble run --device --preview-id DIGEST GOAL    Require a matching check on submission
  ensemble run --device --tool DIGEST GOAL          Allow one reviewed analysis tool
  ensemble run --device [--change] [--forum] GOAL   Use the optional on-device model
  ensemble run --offer-check ID@DIGEST[=SUMMARY] ... GOAL
                                                    Let a local lead choose one of 2–6 authorized checks
  ensemble run --corpus SOURCE [GOAL]               Evaluate every registered job without model calls
  ensemble run --corpus SOURCE --matrix-id ID       Run a reviewed decision matrix by manifest digest
  ensemble run --review-slots N [--review-large] GOAL
                                                    Ask for approval at each useful scale band
  ensemble run --measure N --after SEC --seconds SEC GOAL
                                                    Declare a clock window before starting
  ensemble history [--mine] [--running] [--source ID] [--after ID] [SEARCH]
                                                    Find older missions by ID, goal, mode or state
  ensemble status [MISSION]                         Inspect workspace or a single mission
  ensemble patch MISSION > change.patch             Export the selected verified change
  ensemble snapshot split [--pair-statements] --out NEW_DIR PROTECTED.json
  ensemble snapshot prepare [--portfolio] [--repo DIR] [--commit FULL_ID] [--out NEW] PLAN.json
                                                    Preview or write selected committed files
  ensemble snapshot check [--portfolio] [--repo DIR] [--commit FULL_ID] PLAN.json SNAPSHOT.json
                                                    Rebuild and compare without any upload
  ensemble trial-replay [--check-files] --repo DIR --suite FILE.json --results DIR --report-sha256 DIGEST
  ensemble trial-compare --repo DIR --suite FILE.json [--after-suite FILE.json]
      --before DIR --before-sha256 DIGEST --after DIR --after-sha256 DIGEST
                                                    Recheck accepted changes offline
  ensemble trial --repo DIR --suite FILE.json --out PARENT [--approve DIGEST]
                                                    Test a set of goals with private examples locally
  ensemble solve --repo DIR (--plan PLAN.json | --portfolio FILE.json) --out NEW.bundle [--team-only] [--holdout FILE.json] [--fleet FILE.ndjson] [--approve DIGEST] GOAL
  ensemble review --repo DIR --snapshot SOURCE.json --sha256 DIGEST --out NEW.bundle [--holdout FILE.json] MISSION
                                                    Recheck a delivered function patch and build a private Git bundle
  ensemble evaluate [--compiled] [--holdout FILE.json] SOURCE.json CANDIDATE.patch
                                                    Recheck one patch offline
  ensemble evaluate --batch CASES.ndjson            Recheck a set of independent patches offline
  ensemble watch MISSION                            Follow status through delivery
  ensemble pilot-plan TENANT/SPACE DIR MAX_MICROS
  ensemble pilot-record MISSION                     Export delivery and billing together as an administrator
  ensemble pilot-review TENANT/SPACE DIR MISSION PLAN_SHA256 PILOT_SHA256 [--outcomes PORTFOLIO FOLLOWUP]
  ensemble github-record MISSION                    Export a delivered GitHub record as an administrator
  ensemble github-audit TENANT/SPACE RECORD.json [--contact-github REVIEW_SHA256]
                                                    Check a completed publication without writing to the repository
  ensemble usage MISSION [--statement FILE]         Compare account usage and spend as an administrator
  ensemble outcomes                                 Review your recent changes and cost per delivery
  ensemble outcomes compare --receipt-sha256 DIGEST RECEIPT BUNDLE PORTFOLIO FOLLOWUP
                                                    Compare later aggregate counts for a reviewed change offline
  ensemble workspace-outcomes [--window 5m|1h|24h|7d|30d] [--until UTC_TIME]
                                                    Review costs for all owners as an administrator
  ensemble model-response openai|anthropic -        Trace a response ID from stdin in this workspace
  ensemble delivery LINK|-                          Trace a recorded publication link inside this workspace
  ensemble attention [--paused] [AFTER]             Review your decisions, blockers and unsettled calls
  ensemble tasks|expenses|messages|artifacts MISSION [AFTER]
                                                    Read the next page of mission records
  ensemble fleet [AFTER]                            Read recent worker process check-ins
  ensemble fleet --check                            Flag active stages missing recent worker reports
  ensemble forum-traffic MISSION                    Count repeated and clipped forum excerpts by role
  ensemble analysis MISSION                         Trace approved requests with complete tool counts
  ensemble run --device --tool DIGEST --require-check GOAL
                                                    Require a documented request with a team report
  ensemble share-request MISSION POST REASON        Share a delivered count request as a demo admin
  ensemble run --device --tool DIGEST --repeat POST
                                                    Authorize a separate comparison
  ensemble recall MISSION [GENERATION [AFTER]]      Inspect a stop, local returns and outstanding liabilities
  ensemble recall MISSION GENERATION --all          Export one stop once every local worker has returned
  ensemble executors MISSION [AFTER]                Inspect process, pool, lease and settlement totals
  ensemble pace [--pools] MISSION                   Check unfinished matrix jobs against their time limits
  ensemble responsiveness sample MISSION            Time 1,000 serial reads of a delivered staging mission
  ensemble responsiveness compare QUIET BUSY        Check two saved latency samples offline
  ensemble forecast MISSION                         Inspect slot, account and spending headroom
  ensemble activity [--planned] [--timeline] MISSION
                                                    Count work and inspect each second
  ensemble intervals [--planned] MISSION > work.ndjson
                                                    Export a terminal mission for recount
  ensemble incidents [--closed] [AFTER]             List visible alerts without post text
  ensemble thread-readers THREAD [-]                Inspect restricted access as admin. Pipe a purpose with -
  ensemble thread-inspections THREAD [BEFORE] [-] List prior privileged reads. Pipe a purpose with -
  ensemble inspection-log [--viewers] [BEFORE] -    List workspace inspections or log readers. Pipe a purpose
  ensemble inspection-record RECORD -               Read one access record as admin. Pipe a purpose
  ensemble review-access [AFTER]                    List active reviewer grants in scope
  ensemble incident ID source                       Inspect the reported post (logged)
  ensemble incident ID affected [AFTER]             List missions held at withdrawal
  ensemble incident ID impact [AFTER]               Trace linked mission revisions
  ensemble incident ID deliveries MISSION REV [AFTER]
                                                    Show requests, output and charges for a revision
  ensemble inputs ATTEMPT                           Inspect sources for a single attempt
  ensemble mismatches MISSION [AFTER]               Inspect jobs with unexpected results
  ensemble ask MISSION "What passed?"               Ask about the current mission records
  ensemble ask MISSION --since last                 Compare with your last answer
  ensemble ask MISSION --since ANSWER "Cost?"       Compare with an earlier answer
  ensemble events                                   Stream change cursors
  ensemble pause|resume|stop MISSION                Control work
  ensemble steer MISSION "Updated goal"             Start a fresh revision
  ensemble investigate MISSION --device "Question"  Start a separate local report from the original source
  ensemble clarify MISSION --revision N --generation N "Missing detail"
                                                    Append an owner reply in a new revision
                                                    Use - to read the reply from standard input
  ensemble forum [--after THREAD] [SEARCH]          Search accessible threads
  ensemble forum --thread ID [--before POST]        Read a specific discussion
  ensemble claim [--open] [--before ID] POST        Read source citations and challenges
  ensemble challenge THREAD POST "Reason"           Cite a finding and record a disagreement
  ensemble thread "Subject"                         Open a workspace discussion
  ensemble reply [--audience ROUTE] [--snapshot ID] THREAD TEXT|-
                                                    Reply to people by default
      ROUTE is members, local, openai, anthropic, models or all (includes GitHub)
  ensemble corpus explain --matrix-id ID --job N [--receipt PAGE.json] POLICY.ndjson
                                                    Show examples of unexpected CEL decisions locally
  ensemble corpus policy-digest                     Print this build's built-in policy checker identity
  ensemble corpus example [--jobs N --cases K]      Generate a seat-availability corpus as NDJSON
  ensemble corpus check FILE.ndjson                 Verify protected jobs and print the manifest
  ensemble corpus import FILE.ndjson                Register distinct protected jobs in a workspace
  ensemble corpus replay [--progress] SOURCE TRACE  Recheck grades locally against original cases
  ensemble import [--sha256 DIGEST] SNAPSHOT.json   Import a reviewed source file
  ensemble audit                                    Show recent authorized audit records
  ensemble capacity plan [--config FILE] LOAD       Check model quotas and cost offline
  ensemble capacity simulate|recount                Measure distinct active workers offline

Use ENSEMBLE_PROFILE=northstar/alex for demo identities. For browser sign-in set
ENSEMBLE_ORIGIN, ENSEMBLE_SPACE and ENSEMBLE_PROFILE=tenant/user. For a service account set
ENSEMBLE_ORIGIN, ENSEMBLE_SPACE and ENSEMBLE_TOKEN. No tokens on the command line.
`

type apiClient struct {
	origin, space, token string
}

func (c apiClient) request(ctx context.Context, method, path string, payload any) (*http.Response, error) {
	if method == http.MethodGet && payload == nil {
		return c.send(ctx, method, path, "", nil)
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return c.send(ctx, method, path, "application/json", b)
}
func (c apiClient) send(ctx context.Context, method, path, contentType string, b []byte) (*http.Response, error) {
	var key string
	if method == http.MethodPost {
		key = env("ENSEMBLE_REQUEST_ID", core.ID("cli"))
	}
	return c.sendFor(ctx, method, path, contentType, b, key, "", "")
}

func (c apiClient) sendFor(ctx context.Context, method, path, contentType string, b []byte, key, view, device string) (*http.Response, error) {
	return c.sendDelivery(ctx, method, path, contentType, b, key, view, device, "")
}
func (c apiClient) sendDelivery(ctx context.Context, method, path, contentType string, b []byte, key, view, device, delivery string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.origin+path, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if method == "POST" {
		req.Header.Set("Content-Type", contentType)
		req.Header.Set("Idempotency-Key", key)
		if view != "" {
			req.Header.Set("X-Ensemble-View", view)
		}
		if device != "" {
			req.Header.Set("X-Ensemble-Device", device)
		}
		if delivery != "" {
			req.Header.Set("X-Ensemble-Delivery", delivery)
		}
	}
	cl := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := cl.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode >= 300 {
		defer res.Body.Close()
		message, _ := io.ReadAll(io.LimitReader(res.Body, 800))
		return nil, fmt.Errorf("%s %s", res.Status, strings.TrimSpace(string(message)))
	}
	return res, nil
}
func (c apiClient) call(ctx context.Context, path string, payload, dst any) error {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	method := "GET"
	if payload != nil {
		method = "POST"
	}
	res, err := c.request(ctx, method, path, payload)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	return json.NewDecoder(res.Body).Decode(dst)
}
func client(ctx context.Context, file string, args []string) error {
	c := apiClient{os.Getenv("ENSEMBLE_ORIGIN"), os.Getenv("ENSEMBLE_SPACE"), os.Getenv("ENSEMBLE_TOKEN")}
	if c.token == "" && c.space != "" {
		p, err := profile()
		if err != nil {
			return err
		}
		c.token, err = p.read()
		if err != nil {
			return err
		}
	}
	if c.token == "" {
		cfg, err := config.Read(file)
		if err != nil {
			return err
		}
		if !cfg.Demo {
			return errors.New("use a service account token")
		}
		content, err := os.ReadFile(config.TokenPath(file))
		if err != nil {
			return err
		}
		keys := map[string]string{}
		if err = json.Unmarshal(content, &keys); err != nil {
			return err
		}
		c.token = keys[env("ENSEMBLE_PROFILE", "northstar/alex")]
		c.origin = cfg.Origin
		c.space = "product"
	}
	if !apiOrigin(c.origin) || !core.ValidID(c.space) || c.token == "" {
		return errors.New("invalid API configuration or profile")
	}
	path := "/v1/overview"
	var payload any
	ws := "/v1/workspaces/" + c.space
	planned, timeline, pools := false, false, false
	if args[0] == "pace" && len(args) == 3 && args[1] == "--pools" {
		pools = true
		args = []string{args[0], args[2]}
	}
	for (args[0] == "activity" || args[0] == "intervals") && len(args) > 1 && strings.HasPrefix(args[1], "--") {
		switch {
		case args[1] == "--planned" && !planned:
			planned = true
		case args[1] == "--timeline" && args[0] == "activity" && !timeline:
			timeline = true
		default:
			return errors.New("invalid or repeated measurement option")
		}
		args = append([]string{args[0]}, args[2:]...)
	}
	var id string
	if len(args) > 1 {
		id = args[1]
	}
	goal := strings.Join(args[1:], " ")
	switch args[0] {
	case "pilot-record":
		if len(args) != 2 || !core.ValidID(id) {
			return errors.New("use ensemble pilot-record MISSION")
		}
		return c.pilotRecord(ctx, id, os.Stdout)
	case "github-record":
		if len(args) != 2 || !core.ValidID(id) {
			return errors.New("use ensemble github-record MISSION")
		}
		return c.gitHubRecord(ctx, id, os.Stdout)
	case "usage":
		return c.accountUsage(ctx, args[1:], os.Stdout)
	case "trial":
		return c.trial(ctx, args[1:], os.Stdout, os.Stderr)
	case "solve":
		return c.solve(ctx, args[1:], os.Stdout, os.Stderr)
	case "responsiveness":
		return c.sampleResponsiveness(ctx, args[1:], os.Stdout)
	case "review":
		return c.review(ctx, args[1:], os.Stdout)
	case "status", "watch", "open", "decisions", "forecast", "pace", "activity", "intervals", "patch", "ask", "pause", "resume", "stop", "steer", "clarify":
		if args[0] == "status" && id == "" {
			break
		}
		if !core.ValidID(id) {
			return errors.New("provide a mission ID")
		}
		path = "/v1/missions/" + id
		switch args[0] {
		case "decisions", "open":
			if len(args) != 2 || !strings.HasPrefix(id, "mission_") {
				return errors.New("provide a single mission ID")
			}
			var details core.Detail
			if err := c.call(ctx, path, nil, &details); err != nil {
				return err
			}
			if details.Mission.ID != id {
				return errors.New("mission mismatch")
			}
			page := c.origin + "/#mission/" + id
			if args[0] == "open" {
				fmt.Println(page)
				return openPage(page)
			}
			return json.NewEncoder(os.Stdout).Encode(map[string]any{"mission": id, "review": page, "decisions": details.Decisions})
		case "forecast", "activity", "pace":
			if len(args) != 2 {
				return errors.New("provide a single mission ID")
			}
			path += "/" + args[0]
			query := url.Values{}
			if pools {
				query.Set("pools", "1")
			}
			if planned {
				query.Set("window", "planned")
			}
			if timeline {
				query.Set("trace", "seconds")
			}
			if len(query) > 0 {
				path += "?" + query.Encode()
			}
		case "intervals":
			if len(args) != 2 {
				return errors.New("provide a single mission ID")
			}
			return c.intervals(ctx, id, os.Stdout, planned)
		case "patch":
			if len(args) != 2 {
				return errors.New("provide a single mission ID")
			}
			var v core.PatchExport
			if err := c.call(ctx, path+"/patch", nil, &v); err != nil {
				return err
			}
			if v.Mission != id || v.Diff == "" || core.Digest([]byte(v.Diff)) != v.Digest {
				return errors.New("invalid patch receipt")
			}
			if info, err := os.Stdout.Stat(); err == nil && info.Mode()&os.ModeCharDevice != 0 {
				return errors.New("redirect the patch to a file with ensemble patch MISSION > change.patch")
			}
			_, err := io.WriteString(os.Stdout, v.Diff)
			return err
		case "ask":
			q, err := parseQuestion(args[2:])
			if err != nil {
				return err
			}
			var before, after core.Detail
			if err := c.call(ctx, path, nil, &before); err != nil {
				return err
			}
			var reply core.Receipt
			q.Revision = before.Mission.Revision
			if err := c.call(ctx, path+"/questions", q, &reply); err != nil {
				return err
			}
			if err := c.call(ctx, path, nil, &after); err != nil {
				return err
			}
			for _, msg := range after.Messages {
				if msg.ID == reply.ID && msg.Kind == "answer" {
					fmt.Println(msg.Text)
					fmt.Println("\nAnswer · " + msg.ID)
					if len(msg.Evidence) > 0 {
						fmt.Println("\nEvidence · " + strings.Join(msg.Evidence, ", "))
					}
					return nil
				}
			}
			return errors.New("the answer is no longer available")
		case "watch":
			for {
				var d core.Detail
				if err := c.call(ctx, path, nil, &d); err != nil {
					return err
				}
				line := fmt.Sprintf("%s · %d tasks · %d leased · %d accepted", d.Mission.State, d.Counts.Total, d.Counts.Leased, d.Counts.Accepted)
				if p := d.Mission.Partial; p != nil && d.Mission.State == "running" {
					line += fmt.Sprintf(" · %d ungraded cases reported across %d unfinished jobs at %s", p.Cases, p.Jobs, p.At.UTC().Format(time.RFC3339))
				}
				fmt.Println(line)
				if d.Mission.State != "running" && d.Mission.State != "publishing" {
					fmt.Println(d.Mission.Result)
					if d.Mission.State != "delivered" {
						return errors.New("mission did not reach delivery")
					}
					return nil
				}
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(750 * time.Millisecond):
				}
			}
		case "clarify":
			reply, err := parseClarification(args[2:], os.Stdin)
			if err != nil {
				return err
			}
			path += "/commands"
			payload = reply
		case "pause", "resume", "stop", "steer":
			var d core.Detail
			if args[0] == "resume" || args[0] == "steer" {
				if err := c.call(ctx, path, nil, &d); err != nil {
					return err
				}
			}
			path += "/commands"
			payload = core.Control{Action: args[0], Revision: d.Mission.Revision, Generation: d.Mission.Generation, Text: strings.Join(args[2:], " ")}
		}
	case "model-response":
		return c.modelResponse(ctx, args[1:], os.Stdin, os.Stdout)
	case "delivery":
		if len(args) != 2 {
			return errors.New("use ensemble delivery LINK or pipe the link to ensemble delivery -")
		}
		ref := args[1]
		if ref == "-" {
			b, err := io.ReadAll(io.LimitReader(os.Stdin, 515))
			if err != nil {
				return err
			}
			ref = strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r")
		}
		if len(ref) == 0 || len(ref) > 512 {
			return core.ErrInvalid
		}
		path = ws + "/delivery"
		payload = core.DeliveryQuery{Reference: ref}
	case "history":
		path = ws + "/history"
		f := flag.NewFlagSet("history", flag.ContinueOnError)
		var q core.HistoryQuery
		f.StringVar(&q.Source, "source", "", "exact product source ID")
		f.StringVar(&q.After, "after", "", "mission marker from next")
		f.BoolVar(&q.Mine, "mine", false, "only missions I own")
		f.BoolVar(&q.Running, "running", false, "only running or publishing missions")
		if err := f.Parse(args[1:]); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil
			}
			return err
		}
		q.Search = strings.Join(f.Args(), " ")
		if q.Search == "-" {
			b, err := io.ReadAll(io.LimitReader(os.Stdin, 242))
			if err != nil {
				return err
			}
			q.Search = strings.TrimSuffix(string(b), "\n")
		}
		if q.After != "" && !core.ValidID(q.After) || q.Source != "" && !core.ValidID(q.Source) || len(q.Search) > 240 {
			return core.ErrInvalid
		}
		payload = q
	case "tools":
		if len(args) != 1 {
			return errors.New("use ensemble tools")
		}
		path = "/v1/tools"
	case "fleet":
		if len(args) == 2 && args[1] == "--check" {
			return c.checkFleet(ctx, os.Stdout)
		}
		if len(args) > 2 {
			return errors.New("use ensemble fleet [AFTER] or ensemble fleet --check")
		}
		path = "/v1/fleet"
		if len(args) == 2 {
			path += "?after=" + url.QueryEscape(args[1])
		}
	case "workspace-outcomes":
		f := flag.NewFlagSet("workspace-outcomes", flag.ContinueOnError)
		values := url.Values{}
		for _, name := range []string{"window", "until"} {
			f.Func(name, "one time selection", func(v string) error {
				if v == "" || values.Has(name) {
					return core.ErrInvalid
				}
				values.Set(name, v)
				return nil
			})
		}
		if err := f.Parse(args[1:]); err != nil || len(f.Args()) > 0 {
			return errors.New("use ensemble workspace-outcomes [--window 5m|1h|24h|7d|30d] [--until UTC_TIME]")
		}
		if !values.Has("window") {
			values.Set("window", "7d")
		}
		path = "/v1/workspace-outcomes?" + values.Encode()
	case "outcomes":
		if len(args) != 1 {
			return errors.New("use ensemble outcomes")
		}
		path = "/v1/outcomes"
	case "attention":
		kind, markers := "required", args[1:]
		if len(markers) > 0 && markers[0] == "--paused" {
			kind, markers = "paused", markers[1:]
		}
		if len(markers) > 1 || len(markers) == 1 && !core.ValidID(markers[0]) {
			return errors.New("use ensemble attention [--paused] [AFTER]")
		}
		path = "/v1/attention?kind=" + kind
		if len(markers) > 0 {
			path += "&after=" + url.QueryEscape(markers[0])
		}
	case "share-request":
		if len(args) < 4 || !core.ValidID(id) || !core.ValidID(args[2]) || strings.TrimSpace(strings.Join(args[3:], " ")) == "" {
			return errors.New("use ensemble share-request MISSION POST REASON")
		}
		var detail core.Detail
		if err := c.call(ctx, "/v1/missions/"+id, nil, &detail); err != nil {
			return err
		}
		if !reviewableRequest(detail.Mission, id, args[2]) {
			return errors.New("select the unshared request from the delivered mission")
		}
		path = "/v1/posts/" + args[2] + "/promote"
		payload = map[string]string{"reason": strings.Join(args[3:], " ")}
	case "recall":
		if len(args) < 2 || len(args) > 4 || !core.ValidID(id) {
			return errors.New("use ensemble recall MISSION [GENERATION [AFTER | --all]]")
		}
		path = "/v1/missions/" + id + "/recall"
		if len(args) >= 3 {
			g, err := strconv.ParseInt(args[2], 10, 32)
			if err != nil || g < 1 || strconv.FormatInt(g, 10) != args[2] {
				return errors.New("provide a positive generation from a stop receipt")
			}
			if len(args) == 4 && args[3] == "--all" {
				return c.exportReturns(ctx, id, int(g), os.Stdout)
			}
			path += "?generation=" + args[2]
		}
		if len(args) == 4 {
			if !core.ValidID(args[3]) {
				return errors.New("provide a next marker from this stop receipt")
			}
			path += "&after=" + url.QueryEscape(args[3])
		}
	case "forum-traffic":
		if len(args) != 2 || !core.ValidID(id) {
			return errors.New("use ensemble forum-traffic MISSION")
		}
		path = "/v1/missions/" + id + "/forum-traffic"
	case "analysis":
		if len(args) != 2 || !core.ValidID(id) {
			return errors.New("use ensemble analysis MISSION")
		}
		path = "/v1/missions/" + id + "/analysis"
	case "tasks", "expenses", "messages", "artifacts", "mismatches", "executors":
		if !core.ValidID(id) || len(args) > 3 || len(args) == 3 && !core.ValidID(args[2]) {
			return errors.New("provide a mission ID and optional next marker")
		}
		path = "/v1/missions/" + id + "/" + args[0]
		if len(args) == 3 {
			path += "?after=" + url.QueryEscape(args[2])
		}
	case "incidents", "incident", "review-access":
		query, err := inspectionPath(args)
		if err != nil {
			return err
		}
		path = query
	case "inputs":
		if !core.ValidID(id) {
			return errors.New("provide an attempt ID")
		}
		path = "/v1/attempts/" + id + "/inputs"
	case "events":
		r, err := c.request(ctx, "GET", "/v1/events", nil)
		if err != nil {
			return err
		}
		defer r.Body.Close()
		scan := bufio.NewScanner(r.Body)
		for scan.Scan() {
			if strings.HasPrefix(scan.Text(), "data: ") {
				fmt.Println(scan.Text()[6:])
			}
		}
		return scan.Err()
	case "investigate":
		request, err := c.investigation(ctx, args[1:], os.Stdin)
		if err != nil {
			return err
		}
		path, payload = ws+"/missions", request
	case "run", "preview":
		path = ws + "/missions"
		in, err := missionRequest(args[1:])
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		if err != nil {
			return err
		}
		if args[0] == "preview" {
			if in.LocalModel != core.DeviceModel || in.PreviewID != "" {
				return errors.New("use ensemble preview --device with run options and no preview ID")
			}
			path = ws + "/mission-preview"
		}
		payload = in
	case "claim":
		path = ws + "/claim"
		var q core.ClaimQuery
		f := flag.NewFlagSet("claim", flag.ContinueOnError)
		f.BoolVar(&q.OpenOnly, "open", false, "only unresolved challenges")
		f.StringVar(&q.Before, "before", "", "older page marker")
		if err := f.Parse(args[1:]); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil
			}
			return err
		}
		if f.NArg() != 1 || !core.ValidID(f.Arg(0)) || q.Before != "" && !core.ValidID(q.Before) {
			return errors.New("use ensemble claim [--open] [--before ID] POST")
		}
		q.Post = f.Arg(0)
		payload = q
	case "challenge":
		if len(args) < 4 || !core.ValidID(id) || !core.ValidID(args[2]) {
			return errors.New("use ensemble challenge THREAD POST REASON")
		}
		path = "/v1/threads/" + id + "/posts"
		payload = core.NewPost{Intent: "challenge", Text: strings.Join(args[3:], " "), References: []string{args[2]}}

	case "inspection-record":
		q, err := parseInspectionRecord(args, os.Stdin)
		if err != nil {
			return err
		}
		path, payload = ws+"/inspection-record", q
	case "inspection-log":
		q, err := parseInspectionLog(args, os.Stdin)
		if err != nil {
			return err
		}
		path, payload = ws+"/inspection-log", q
	case "thread-readers", "thread-inspections":
		q, err := parseThreadAccess(args, os.Stdin)
		if err != nil {
			return err
		}
		if args[0] == "thread-inspections" {
			payload = q
		} else {
			payload = core.ReaderQuery{Thread: q.Thread, Purpose: q.Purpose}
		}
		path = ws + "/" + args[0]
	case "forum":
		path = ws + "/forum"
		f := flag.NewFlagSet("forum", flag.ContinueOnError)
		var q core.ForumQuery
		f.StringVar(&q.After, "after", "", "thread marker from next")
		f.StringVar(&q.Thread, "thread", "", "select an authorized thread")
		f.StringVar(&q.Before, "before", "", "post marker from older")
		if err := f.Parse(args[1:]); err != nil {
			if err == flag.ErrHelp {
				return nil
			}
			return err
		}
		q.Search = strings.Join(f.Args(), " ")
		if q.Search == "-" {
			data, err := io.ReadAll(io.LimitReader(os.Stdin, 144))
			if err != nil {
				return err
			}
			q.Search = strings.TrimSuffix(string(data), "\n")
			if len(q.Search) > 140 {
				return core.ErrInvalid
			}
		}
		payload = q
	case "audit":
		path = "/v1/audit?latest=true"
	case "thread":
		path = ws + "/threads"
		payload = core.NewThread{Title: goal}
	case "reply":
		thread, post, err := parseReply(args[1:], os.Stdin)
		if err != nil {
			return err
		}
		path = "/v1/threads/" + thread + "/posts"
		payload = post
	case "corpus":
		if len(args) != 3 || id != "import" {
			return errors.New("use ensemble corpus import FILE.ndjson")
		}
		return c.importCorpus(ctx, ws+"/corpora", args[2], os.Stdout)
	case "import":
		return c.importSnapshot(ctx, ws+"/snapshots", args[1:], os.Stdout)
	default:
		return errors.New("unknown command · see ensemble help")
	}
	var result any
	if err := c.call(ctx, path, payload, &result); err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(result)
}

// Only stable, authorized terminal revisions have an export. Preserve the
// manifest and empty assignments so a truncated file fails offline recount.
func (c apiClient) intervals(ctx context.Context, id string, dst io.Writer, planned bool) error {
	enc := json.NewEncoder(dst)
	after := ""
	var first capacity.Window
	var collector *capacity.Ledger
	revision := 0
	for {
		path := "/v1/missions/" + id + "/intervals"
		params := url.Values{}
		if planned {
			params.Set("window", "planned")
		}
		if after != "" {
			params.Set("after", after)
		}
		if len(params) > 0 {
			path += "?" + params.Encode()
		}
		var page core.Intervals
		if err := c.call(ctx, path, nil, &page); err != nil {
			return err
		}
		if collector == nil {
			first = page.Window
			revision = page.Revision
			if first.Mission != id || revision < 1 || (first.Plan.ID != "") != planned || planned && first.Plan.Revision != revision {
				return errors.New("invalid interval manifest")
			}
			var err error
			collector, err = capacity.New(first)
			if err != nil {
				return err
			}
			if err = enc.Encode(first); err != nil {
				return err
			}
		}
		if page.Window != first || page.Revision != revision || len(page.Items) == 0 {
			return errors.New("interval manifest changed")
		}
		for _, item := range page.Items {
			if err := collector.Add(item); err != nil {
				return err
			}
			if err := enc.Encode(item); err != nil {
				return err
			}
		}
		if page.Next == "" {
			break
		}
		if !core.ValidID(page.Next) || page.Next != page.Items[len(page.Items)-1].ID || page.Next == after {
			return errors.New("invalid interval marker")
		}
		after = page.Next
	}
	_, err := collector.Summarize(false)
	return err
}

func missionRequest(args []string) (core.NewMission, error) {
	in := core.NewMission{Snapshot: os.Getenv("ENSEMBLE_SNAPSHOT")}
	f := flag.NewFlagSet("run", flag.ContinueOnError)
	f.Func("preview-id", "submit the same --device settings checked with ensemble preview", func(v string) error {
		if in.PreviewID != "" || !workset.Fingerprint(v) {
			return errors.New("provide one complete preview digest")
		}
		in.PreviewID = v
		return nil
	})
	f.BoolVar(&in.WaitForOwner, "wait-for-input", false, "require an owner answer before dispatch")
	f.IntVar(&in.ReviewSlots, "review-slots", 0, "offer worker-limit decisions through this ceiling, without granting more slots")
	f.BoolVar(&in.ReviewLarge, "review-large", false, "allow requests above 1,000 slots with --review-slots")
	f.BoolVar(&in.RequireCheck, "require-check", false, "require an independent check request in a team-only report")
	f.StringVar(&in.RepeatPost, "repeat", "", "independently repeat one approved post with --device and --tool")
	f.BoolVar(&in.Forum, "forum", false, "open a team thread and include approved posts")
	f.BoolVar(&in.TeamOnly, "team-only", false, "open a team thread without other discussions")
	f.Func("follow", "follow a public topic, up to four distinct IDs", func(v string) error {
		in.Follow = append(in.Follow, v)
		return nil
	})
	f.StringVar(&in.MatrixID, "matrix-id", "", "approve the exact decision matrix manifest digest")
	corpus := f.String("corpus", "", "ID of a registered evaluation corpus")
	f.Func("offer-check", "authorize a source and exact manifest digest for a local lead", func(v string) error {
		id, spec, ok := strings.Cut(v, "@")
		digest, description, described := strings.Cut(spec, "=")
		offer := core.EvaluationOffer{Source: id, Digest: digest, Description: description}
		if !ok || !offer.Valid() || described && description == "" || len(in.EvaluationOffers) >= 6 || slices.ContainsFunc(in.EvaluationOffers, func(o core.EvaluationOffer) bool { return o.Source == id || o.Digest == digest }) {
			return errors.New("use --offer-check SOURCE@DIGEST[=SUMMARY] with distinct approved evaluation packages")
		}
		in.EvaluationOffers = append(in.EvaluationOffers, offer)
		return nil
	})
	f.Func("tool", "allow an analysis tool by full digest, up to four", func(id string) error {
		if !workset.Fingerprint(id) || slices.Contains(in.ToolIDs, id) || len(in.ToolIDs) >= core.MaxTools {
			return errors.New("choose up to four distinct tool digests from ensemble tools")
		}
		in.ToolIDs = append(in.ToolIDs, id)
		return nil
	})
	device := f.Bool("device", false, "use the optional on-device model")
	change := f.Bool("change", false, "require a verified change")
	report := f.Bool("report", false, "require a report without file edits")
	var r capacity.Request
	var evaluating bool
	f.IntVar(&r.Target, "measure", 0, "declare a target count of active workers without requesting slots")
	f.IntVar(&r.After, "after", 0, "start counting this many seconds after mission creation")
	f.IntVar(&r.Seconds, "seconds", 1800, "length of the planned window in seconds")
	if err := f.Parse(args); err != nil {
		return in, err
	}
	repeating := false
	f.Visit(func(v *flag.Flag) {
		if v.Name == "repeat" {
			repeating = true
		}
	})
	if in.RequireCheck {
		if repeating || !*device || *change || len(in.ToolIDs) != 1 || len(in.Follow) > 0 || (in.Forum && !in.TeamOnly) {
			return in, errors.New("use ensemble run --device --tool DIGEST --require-check GOAL")
		}
		in.TeamOnly = true
		*report = true
	}
	if repeating {
		if !core.ValidID(in.RepeatPost) || !*device || *change || in.TeamOnly || in.Forum || len(in.Follow) > 0 || len(in.ToolIDs) != 1 || len(f.Args()) != 0 {
			return in, errors.New("use ensemble run --device --tool DIGEST --repeat POST")
		}
		in.Forum = true
		*report = true
	}
	if in.TeamOnly || len(in.Follow) > 0 {
		in.Forum = true
	}
	if err := in.ValidateForum(); err != nil {
		return in, err
	}
	f.Visit(func(v *flag.Flag) {
		switch v.Name {
		case "corpus":
			evaluating = true
		case "measure", "after", "seconds":
			in.Measurement = &r
		}
	})
	if in.Measurement != nil {
		if repeating {
			return in, errors.New("a focused check uses one slot and does not accept a capacity target")
		}
		if err := r.Validate(); err != nil {
			return in, err
		}
	}
	if in.ReviewSlots != 0 && (*device || in.ReviewSlots <= 16 || in.ReviewSlots > 35000) || in.ReviewLarge != (in.ReviewSlots > 1000) {
		return in, errors.New("use --review-slots 17..35000 without --device and add --review-large only for limits over 1000")
	}
	if !*device && len(in.ToolIDs) > 0 {
		return in, errors.New("use --device with --tool")
	}
	if in.PreviewID != "" && !*device {
		return in, errors.New("use --preview-id with --device")
	}
	if *device {
		in.Mode = core.Local
		in.LocalModel = core.DeviceModel
	}
	if *change && *report {
		return in, errors.New("choose only one deliverable")
	}
	if *change {
		in.Deliverable = "change"
	}
	if *report {
		in.Deliverable = "report"
	}
	in.Goal = strings.Join(f.Args(), " ")
	if in.RepeatPost != "" {
		in.Goal = core.RepeatGoal
	}
	if in.MatrixID != "" && (!evaluating || !workset.Fingerprint(in.MatrixID)) {
		return in, errors.New("use --matrix-id with a reviewed corpus manifest digest and --corpus")
	}
	if len(in.EvaluationOffers) > 0 {
		if len(in.EvaluationOffers) < 2 || evaluating || in.Snapshot != "" || *device || *change || *report || in.Forum || in.WaitForOwner || in.MatrixID != "" {
			return in, errors.New("use two to six --offer-check SOURCE@DIGEST arguments and a goal without a fixed source or other mode")
		}
		in.Mode = core.Evaluation
	}
	if evaluating {
		if !core.ValidID(*corpus) || *device || *report || *change || in.Forum {
			return in, errors.New("use a corpus ID without a model, forum or deliverable")
		}
		in.Snapshot = *corpus
		in.Mode = core.Evaluation
		if in.Goal == "" {
			in.Goal = "Run all registered examples and report the mismatches."
		}
	}
	if strings.TrimSpace(in.Goal) == "" {
		return in, errors.New("provide a goal")
	}
	return in, nil
}

func parseQuestion(args []string) (core.Question, error) {
	var q core.Question
	if len(args) > 0 && args[0] == "--since" {
		if len(args) < 2 || (args[1] != "last" && (!strings.HasPrefix(args[1], "msg_") || !core.ValidID(args[1]))) {
			return q, errors.New("use --since last or supply a previous answer ID")
		}
		q.Since, args = args[1], args[2:]
		if len(args) == 0 {
			q.Text = "Catch me up"
			return q, nil
		}
	}
	q.Text = strings.TrimSpace(strings.Join(args, " "))
	if q.Text == "" {
		return q, errors.New("provide a question")
	}
	return q, nil
}

func parseThreadAccess(args []string, input io.Reader) (core.InspectionQuery, error) {
	var q core.InspectionQuery
	if len(args) == 0 || args[0] != "thread-readers" && args[0] != "thread-inspections" {
		return q, errors.New("expected a thread inspection command")
	}
	history := args[0] == "thread-inspections"
	usage := errors.New("use ensemble thread-readers THREAD [-]")
	if history {
		usage = errors.New("use ensemble thread-inspections THREAD [BEFORE] [-]")
	}
	if len(args) < 2 || !core.ValidID(args[1]) {
		return q, usage
	}
	q.Thread = args[1]
	pipe := len(args) > 2 && args[len(args)-1] == "-"
	if pipe {
		args = args[:len(args)-1]
	}
	if len(args) == 3 && history {
		n, err := strconv.ParseInt(args[2], 10, 64)
		if err != nil || n < 1 || strconv.FormatInt(n, 10) != args[2] {
			return q, usage
		}
		q.Before = args[2]
	} else if len(args) != 2 {
		return q, usage
	}
	if pipe {
		purpose, err := inspectionPurpose(input)
		if err != nil {
			return q, err
		}
		q.Purpose = purpose
	}
	return q, nil
}

func parseInspectionRecord(args []string, input io.Reader) (core.InspectionRecordQuery, error) {
	var q core.InspectionRecordQuery
	usage := errors.New("use ensemble inspection-record RECORD - and pipe a purpose")
	if len(args) != 3 || args[0] != "inspection-record" || args[2] != "-" {
		return q, usage
	}
	n, err := strconv.ParseInt(args[1], 10, 64)
	if err != nil || n < 1 || strconv.FormatInt(n, 10) != args[1] {
		return q, usage
	}
	purpose, err := inspectionPurpose(input)
	if err != nil {
		return q, err
	}
	q.Record, q.Purpose = args[1], purpose
	return q, nil
}

func parseInspectionLog(args []string, input io.Reader) (core.InspectionLogQuery, error) {
	var q core.InspectionLogQuery
	usage := errors.New("use ensemble inspection-log [--viewers] [BEFORE] - and pipe a purpose")
	if len(args) < 2 || args[0] != "inspection-log" || args[len(args)-1] != "-" {
		return q, usage
	}
	rest := args[1 : len(args)-1]
	if len(rest) > 0 && rest[0] == "--viewers" {
		q.Viewers = true
		rest = rest[1:]
	}
	if len(rest) > 1 {
		return q, usage
	}
	if len(rest) == 1 {
		n, err := strconv.ParseInt(rest[0], 10, 64)
		if err != nil || n < 1 || strconv.FormatInt(n, 10) != rest[0] {
			return q, usage
		}
		q.Before = rest[0]
	}
	purpose, err := inspectionPurpose(input)
	if err != nil {
		return q, err
	}
	q.Purpose = purpose
	return q, nil
}

func inspectionPurpose(input io.Reader) (string, error) {
	b, err := io.ReadAll(io.LimitReader(input, 183))
	purpose := strings.TrimSpace(string(b))
	if err != nil || len(b) > 182 || len(purpose) < 1 || len(purpose) > 180 {
		return "", errors.New("pipe a purpose of at most 180 bytes")
	}
	return purpose, nil
}

// Print the stage counts even when the command raises a warning. A
// successful exit only means no needed worker report was missing.
func (c apiClient) checkFleet(ctx context.Context, w io.Writer) error {
	// Missing or null counts must not be interpreted as an idle workspace.
	f := core.Fleet{Demand: &core.CheckinDemand{Running: -1, Publishing: -1}}
	if err := c.call(ctx, "/v1/fleet", nil, &f); err != nil {
		return err
	}
	if !f.CheckinSummaryValid() {
		return errors.New("no consistent mission counts and worker reports in this response")
	}
	err := json.NewEncoder(w).Encode(struct {
		At     time.Time           `json:"at"`
		Window int                 `json:"windowSeconds"`
		Split  bool                `json:"separatePublisher"`
		Demand *core.CheckinDemand `json:"demand"`
	}{f.At, f.WindowSeconds, f.SeparatePublisher, f.Demand})
	if err != nil {
		return err
	}
	if f.Demand.TaskGap || f.Demand.PublisherGap {
		return errors.New("an active mission stage lacks a recent worker report. Inspect worker startup, database access and the deployment version")
	}
	return nil
}
