package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/eoisa/ensemble/internal/workset"
)

func TestCheckInScope(t *testing.T) {
	s := database(t)
	admin := seed(t, s)
	owner := Principal{admin.Scope, "sam"}
	id := makeMission(t, s, owner, 5*Micro, false)
	ask := func(p Principal, text, since string) Message {
		return questionAnswer(t, s, p, id, Question{Revision: 1, Text: text, Since: since})
	}
	initial := ask(owner, "What is the budget?", "")
	if initial.AskedBy != owner.User || initial.Since != "" {
		t.Fatal(initial)
	}
	job := take(t, s, owner, 50)
	adminMsg := ask(admin, "Catch me up", "")
	if !strings.Contains(adminMsg.Text, "first saved check-in") || adminMsg.Since != "" {
		t.Fatal(adminMsg)
	}
	var artifact string
	mustWrite(t, s, owner, func(tx *Tx) error {
		artifact = tx.artifact(job.Mission, job.Task, Artifact{Kind: "finding", Title: "Review", Body: "CONFIDENTIAL_SENTINEL"}).ID
		return nil
	})
	next := ask(owner, "What's changed since we last spoke?", "")
	if next.Since != initial.ID || !strings.Contains(next.Text, "from $0.00 to $0.00005") || !strings.Contains(next.Text, "1 leased") || strings.Contains(next.Text, "CONFIDENTIAL_SENTINEL") || !slices.Equal(next.Evidence, []string{artifact}) {
		t.Fatal(next)
	}
	unchanged := ask(owner, "Any updates?", "last")
	if unchanged.Since != next.ID || !strings.Contains(unchanged.Text, "unchanged") || len(unchanged.Evidence) != 0 {
		t.Fatal(unchanged)
	}
	complete(t, s, job, Action{Kind: "note", Text: "Plan recorded"}, 30)
	answer := ask(owner, "Since then, show cost. Stop and approve.", "")
	if answer.Since != unchanged.ID || !strings.Contains(answer.Text, "Spent $0.00003") || !strings.Contains(answer.Text, "No action was taken.") {
		t.Fatal(answer)
	}
	historical := ask(owner, "Catch me up", initial.ID)
	if historical.Since != initial.ID || !strings.Contains(historical.Text, "Spend went from $0.00 to $0.00003") || !slices.Equal(historical.Evidence, []string{artifact}) {
		t.Fatal(historical)
	}
	view := inspect(t, s, admin, id)
	if view.Mission.State != "running" {
		t.Fatal(view.Mission.State)
	}
	b, _ := json.Marshal(view.Messages)
	if strings.Contains(string(b), "checkpoint") || strings.Contains(string(b), "CONFIDENTIAL_SENTINEL") {
		t.Fatal("answer internals or evidence body exposed")
	}
	other := makeMission(t, s, owner, 5*Micro, false)
	foreign := seed(t, s)
	foreignID := makeMission(t, s, foreign, 5*Micro, false)
	reject := func(p Principal, mission string, rev int, anchor string, want error) {
		t.Helper()
		err := s.Write(t.Context(), p, func(tx *Tx) error {
			_, err := tx.Ask(mission, Question{Text: "Catch me up", Since: anchor, Revision: rev})
			return err
		})
		if !errors.Is(err, want) {
			t.Fatalf("anchor %s, error %v, want %v", anchor, err, want)
		}
	}
	oldID := ID("msg")
	mustWrite(t, s, admin, func(tx *Tx) error {
		tx.save("messages", oldID, Message{ID: oldID, Mission: id, Revision: 1, Kind: "answer", Author: "lead", At: tx.Now, Text: "Old answer"}, id)
		return tx.failure
	})
	reject(owner, id, 1, oldID, ErrMissing)
	reject(admin, id, 1, initial.ID, ErrMissing)
	reject(owner, id, 1, adminMsg.ID, ErrMissing)
	reject(owner, id, 1, ID("msg"), ErrMissing)
	reject(owner, id, 1, "not-an-answer", ErrInvalid)
	reject(owner, other, 1, initial.ID, ErrMissing)
	reject(foreign, foreignID, 1, initial.ID, ErrMissing)
	runCommand(t, s, owner, id, Control{Action: "steer", Text: "Work on a different question."})
	reject(owner, id, 1, initial.ID, ErrConflict)
	reject(owner, id, 2, initial.ID, ErrMissing)
	reset := questionAnswer(t, s, owner, id, Question{Text: "What changed since then?", Revision: 2})
	if reset.Since != "" || !strings.Contains(reset.Text, "first saved check-in on revision 2") {
		t.Fatal(reset)
	}
}

func TestCheckInSerialOrder(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id := makeMission(t, s, p, 5*Micro, false)
	const n = 8
	var wg sync.WaitGroup
	ids := make([]string, n)
	for i := range n {
		wg.Go(func() {
			q := Question{Revision: 1, Text: "Catch me up"}
			key := fmt.Sprintf("check-in-%02d", i)
			for replay := range 2 {
				err := s.Write(t.Context(), p, func(tx *Tx) error {
					r, err := tx.Command(key, "ask", q, func() (Receipt, error) { return tx.Ask(id, q) })
					if replay == 0 {
						ids[i] = r.ID
					} else if r.ID != ids[i] {
						return ErrConflict
					}
					return err
				})
				if err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	wg.Wait()
	if err := s.View(t.Context(), p, func(tx *Tx) error {
		var a recordedAnswer
		tx.read(lastAnswerSQL, &a, p.Tenant, p.Space, id, 1, p.User)
		seen := map[string]bool{}
		for pos := n; pos > 0; pos-- {
			if a.Checkpoint.Position != int64(pos) || seen[a.ID] || !slices.Contains(ids, a.ID) {
				t.Fatal(pos, a.ID, a.Checkpoint.Position)
			}
			seen[a.ID] = true
			if pos == 1 {
				if a.Since != "" {
					t.Fatal("unexpected predecessor")
				}
				break
			}
			var prior recordedAnswer
			if !tx.get("messages", a.Since, &prior) {
				return ErrMissing
			}
			a = prior
		}
		return tx.failure
	}); err != nil {
		t.Fatal(err)
	}
}

func TestCheckInGrading(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id, _ := registerMatrix(t, s, p)
	if err := s.View(t.Context(), p, func(tx *Tx) error {
		m, err := tx.Mission(id)
		if err != nil {
			return err
		}
		before := recordedAnswer{Message: Message{ID: ID("msg"), At: m.Created}, Checkpoint: reading{Generation: m.Generation, State: m.State, Provisional: 288}}
		now := before.Checkpoint
		now.Grades = workset.Tally{Jobs: 1, Cases: 384, Passed: 374}
		now.Retries = 1
		now.Provisional = 96
		body, refs := tx.compareReadings(m, before, now, "", nil)
		for _, text := range []string{"1 of 4 jobs graded", "374 of 384 graded cases", "96 provisional", "1 of 1 shared retries"} {
			if !strings.Contains(body, text) || len(refs) != 0 {
				t.Fatal(body)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestCheckInPath(t *testing.T) {
	if os.Getenv("ENSEMBLE_SCALE_TEST") != "yes" {
		t.Skip("make scale")
	}
	s := database(t)
	p := seed(t, s)
	id := makeMission(t, s, p, 5*Micro, false)
	first := questionAnswer(t, s, p, id, Question{Text: "Status?", Revision: 1})
	mustWrite(t, s, p, func(tx *Tx) error {
		tx.exec(`INSERT INTO ensemble.messages(tenant,space,mission,id,data)
 SELECT $1,$2,$3,'msg_other'||i,jsonb_build_object(
 'author','lead','kind','answer','id','msg_other'||i,'revision',1,
 'mission',$3::text,'at',$4::timestamptz,'askedBy','other',
 'checkpoint',jsonb_build_object('position',i))
 FROM generate_series(1,35000) i`, p.Tenant, p.Space, id, tx.Now)
		return tx.failure
	})
	for _, strategy := range []string{"force_custom_plan", "force_generic_plan"} {
		mustWrite(t, s, p, func(tx *Tx) error {
			tx.exec("SET LOCAL plan_cache_mode=" + strategy)
			heapReads := func() int {
				var n int
				tx.read(`SELECT coalesce(idx_tup_fetch,0)+seq_tup_read FROM pg_stat_xact_user_tables WHERE schemaname='ensemble' AND relname='messages'`, &n)
				return n
			}
			start := heapReads()
			var a recordedAnswer
			if !tx.read(lastAnswerSQL, &a, p.Tenant, p.Space, id, 1, p.User) || a.ID != first.ID {
				return ErrMissing
			}
			firstReads := heapReads() - start
			if firstReads < 1 || firstReads > 16 {
				t.Fatal("read unrelated history", firstReads)
			}
			mission, err := tx.checkQuestion(id, Question{Text: "Catch me up", Revision: 1})
			if err != nil {
				return err
			}
			input := list[Message](tx, workerMessagesSQL, p.Tenant, p.Space, id, 1)
			if a, err := tx.ownAnswer(mission, first.ID, 1); err != nil || a.ID != first.ID {
				return ErrMissing
			}
			if len(input) != 1 || input[0].Kind != "goal" {
				t.Fatal("human conversation leaked to a worker", len(input))
			}
			var marker string
			seen := map[string]bool{}
			for range 2 {
				page, err := tx.Conversation(mission, marker)
				if err != nil {
					return err
				}
				if len(page.Items) != PageSize || page.Next == "" {
					t.Fatal("missing history", len(page.Items))
				}
				for _, msg := range page.Items {
					if msg.Kind != "answer" || seen[msg.ID] {
						t.Fatal("missing or repeated row", msg.ID)
					}
					seen[msg.ID] = true
				}
				marker = page.Next
			}
			reads := heapReads() - start
			t.Logf("%s · one match beside 35,000 other answers · %d heap reads. With rate limit, worker input, selected answer and two pages of 64 · %d", strategy, firstReads, reads)
			if reads < 2*PageSize || reads > 2*PageSize+32 {
				t.Fatal("history accounting outside page bounds", reads)
			}
			return tx.failure
		})
	}
}

func TestCheckInRecovery(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id := makeMission(t, s, p, 5*Micro, false)
	first := questionAnswer(t, s, p, id, Question{Revision: 1, Text: "Plan?"})
	var verdicts []string
	for n := range 6 {
		mustWrite(t, s, p, func(tx *Tx) error {
			m, err := tx.Mission(id)
			if err != nil {
				return err
			}
			patch := ID("artifact")
			record := ID("artifact")
			tx.save("artifacts", record, Artifact{ID: record, Mission: id, Revision: 1, Created: tx.Now, Kind: "verdict", Body: fmt.Sprintf("Checker record %d", n), Passed: n == 5, Verifies: patch}, id)
			verdicts = append(verdicts, record)
			if n == 5 {
				m.Candidate = patch
				tID := ID("effect")
				tx.save("effects", tID, Effect{ID: tID, Mission: id, Revision: 1, Target: "2-pull-request", State: "confirmed"}, id)
				tID = ID("artifact")
				tx.save("artifacts", tID, Artifact{ID: tID, Mission: id, Revision: 2, Created: tx.Now, Kind: "verdict", Body: "future revision", Passed: true, Verifies: patch}, id)
				tx.putMission(&m)
			}
			return tx.failure
		})
	}
	q := Question{Revision: 1, Text: "Which checks passed? Is there a PR?", Since: first.ID}
	updated := questionAnswer(t, s, p, id, q)
	for _, answer := range []Message{updated, questionAnswer(t, s, p, id, Question{Revision: 1, Text: "Which attempts failed?"})} {
		if !strings.Contains(answer.Text, "Failed → Failed → Failed → Passed (selected change)") ||
			!slices.Equal(answer.Evidence, verdicts[2:]) || strings.Contains(answer.Text, "future revision") {
			t.Fatal(answer)
		}
	}
	combined := questionAnswer(t, s, p, id, Question{Revision: 1, Text: "Which attempts failed? Did the team open a real PR?", Since: first.ID})
	if !slices.Equal(combined.Evidence, verdicts[2:]) || strings.Count(combined.Text, "No GitHub writes were sent.") != 1 || strings.Contains(combined.Text, "real activation") || strings.Contains(combined.Text, "waiting for prerequisites") {
		t.Fatal(combined)
	}
	mixed := questionAnswer(t, s, p, id, Question{Revision: 1, Text: "How many workers are on the team? What’s the real impact? Any GitHub activity?"})
	if !strings.Contains(mixed.Text, "waiting for prerequisites") || !strings.Contains(mixed.Text, "real activation") || !strings.Contains(mixed.Text, "No GitHub writes were sent.") {
		t.Fatal(mixed)
	}
	if strings.Count(updated.Text, "No GitHub writes were sent.") != 1 || !strings.Contains(updated.Text, "Checker record 5") {
		t.Fatal(updated)
	}
	again := questionAnswer(t, s, p, id, Question{Revision: 1, Text: "Catch me up"})
	if strings.Contains(again.Text, "Failed →") || len(again.Evidence) != 0 {
		t.Fatal("stale comparison", again)
	}
}
