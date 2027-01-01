package core

import (
	"slices"
	"strings"
	"time"

	"github.com/eoisa/ensemble/internal/capacity"
	"github.com/eoisa/ensemble/internal/workset"
)

// Each option is individually authorized. The owner pins the entire
// manifest, including the program and expected answers, before inference.
type EvaluationOffer struct {
	Source      string `json:"source"`
	Digest      string `json:"digest"`
	Description string `json:"description,omitempty"`
}

type EvaluationOption struct {
	Source      string          `json:"source"`
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Profile     workset.Profile `json:"profile"`
}

// The only text an administrator adds to the catalog is an optional,
// single-line description approved for both readings.
func (o EvaluationOffer) Valid() bool {
	return ValidID(o.Source) && workset.Fingerprint(o.Digest) && (o.Description == "" ||
		validText(o.Description, 384) && strings.TrimSpace(o.Description) == o.Description && !strings.ContainsAny(o.Description, "\r\n\t"))
}

const NoEvaluation = "No matching evaluation"

type EvaluationReading struct {
	Attempt string    `json:"attempt"`
	Option  int       `json:"option"`
	Reason  string    `json:"reason"`
	At      time.Time `json:"at"`
}

type EvaluationChoice struct {
	Readers      []EvaluationReader `json:"readers,omitempty"`
	Allocated    int                `json:"allocated,omitempty"`
	First        *EvaluationReading `json:"first,omitempty"`
	Disagreement int                `json:"disagreement,omitempty"`
	Model        string             `json:"model"`
	Binding      string             `json:"binding"`
	Options      []EvaluationOption `json:"options"`
	Plans        []capacity.Plan    `json:"plans,omitempty"`
	Digest       string             `json:"digest"`
	Attempt      string             `json:"attempt,omitempty"`
	Decided      *time.Time         `json:"decided,omitempty"`
	Selected     int                `json:"selected,omitempty"`
	Reason       string             `json:"reason,omitempty"`
}

// Choosing never consumes the normal checker identity or discloses a
// program, example, private thread or protected outcome to the model.
func (m Mission) ChoosingEvaluation() bool {
	return m.Mode == Evaluation && m.EvaluationChoice != nil && m.EvaluationChoice.Attempt == ""
}
func (m Mission) choiceDigest() string {
	c := m.EvaluationChoice
	digest := fingerprint([]any{"evaluation-choice-v2", m.Owner, m.Goal, m.Binding, c.Model, c.Binding, c.Options})
	if c.Readers != nil {
		digest = fingerprint([]any{"evaluation-choice-account-v1", digest, m.PreviewID, m.Budget, c.Readers})
	}
	if len(c.Plans) > 0 {
		return fingerprint([]any{"evaluation-choice-planned-v1", digest, c.Plans})
	}
	return digest
}

func (t *Tx) prepareChoice(in NewMission, preview *LaunchPreview) (Mission, error) {
	if in.Mode != Evaluation || !t.Actor.Admin() || !t.Actor.human() || !workset.Fingerprint(in.ChoiceBinding) ||
		in.Snapshot != "" || in.MatrixID != "" || !in.AccountReadings && (in.PreviewID != "" || preview != nil) ||
		in.WaitForOwner || in.InvestigationOf != nil || in.LocalModel != "" || in.Forum || in.Publish || in.TeamOnly || in.Deliverable != "" ||
		len(in.ToolIDs)+len(in.Tools)+len(in.Follow) != 0 || in.RequireCheck || in.RepeatPost != "" {
		return Mission{}, ErrDenied
	}
	if len(in.EvaluationOffers) < 2 || len(in.EvaluationOffers) > 6 {
		return Mission{}, invalid("authorize two to six protected evaluations")
	}
	c := &EvaluationChoice{Model: DeviceModel, Binding: in.ChoiceBinding}
	if in.AccountReadings {
		if preview == nil && in.PreviewID == "" {
			return Mission{}, invalid("review both reader routes and submit a matching preview ID")
		}
		if err := t.offerReaders(in, c); err != nil {
			return Mission{}, err
		}
	}
	var first Mission
	sources := make([]storedSource, 0, len(in.EvaluationOffers))
	for i, o := range in.EvaluationOffers {
		if !o.Valid() {
			return Mission{}, ErrInvalid
		}
		source, err := t.sourceRecord(o.Source)
		if err != nil {
			return Mission{}, err
		}
		if source.DeliveryPin != "" || source.Corpus == nil || source.Corpus.Digest != o.Digest || source.ID != o.Source || !validText(source.Name, 160) ||
			strings.TrimSpace(source.Name) != source.Name || strings.ContainsAny(source.Name, "\r\n\t") || strings.EqualFold(source.Name, NoEvaluation) {
			return Mission{}, ErrDenied
		}
		if slices.ContainsFunc(c.Options, func(p EvaluationOption) bool {
			return p.Source == o.Source || p.Profile.Digest == o.Digest || strings.EqualFold(strings.TrimSpace(p.Name), strings.TrimSpace(source.Name))
		}) {
			return Mission{}, invalid("choose distinct evaluations with different names")
		}
		// Apply the same checker, binding, matrix and human scale limits to
		// every possible selection. No task exists until all of them pass.
		candidate := in
		candidate.EvaluationOffers = nil
		candidate.AccountReadings = false
		candidate.PreviewID = ""
		candidate.Measurement = nil // Declare all alternatives under the single mission identity below.
		candidate.ChoiceBinding = ""
		candidate.Snapshot = o.Source
		if source.Corpus.Matrix != "" {
			candidate.MatrixID = o.Digest
		}
		approved, err := t.prepareMission(candidate, nil)
		if err != nil {
			return Mission{}, err
		}
		if approved.Corpus == nil || approved.Corpus.Manifest != *source.Corpus {
			return Mission{}, ErrDenied
		}
		if i == 0 {
			first = approved
		}
		if in.Measurement != nil {
			sources = append(sources, source)
		}
		c.Options = append(c.Options, EvaluationOption{Source: o.Source, Name: source.Name, Description: o.Description, Profile: *approved.Corpus})
	}
	first.Snapshot = ""
	first.Corpus = nil
	first.EvaluationChoice = c
	if in.AccountReadings {
		if preview == nil && t.Workspace.Budget-t.Workspace.Held-t.Workspace.Spent < c.Readers[0].Price+c.Readers[1].Price {
			return Mission{}, invalid("the workspace budget cannot cover both reader reservations")
		}
		if err := t.checkLaunch(in, &first, storedSource{}, preview); err != nil {
			return Mission{}, err
		}
	}
	c.Digest = first.choiceDigest()
	if in.Measurement != nil {
		if err := t.declareAlternatives(&first, *in.Measurement, sources); err != nil {
			return Mission{}, err
		}
	}
	return first, nil
}

func (m Mission) validSelector(x Task) bool {
	if !m.ChoosingEvaluation() {
		return false
	}
	c := m.EvaluationChoice
	if r := c.First; r != nil && (!ValidID(r.Attempt) || r.Option < 1 || r.Option > len(c.Options) || !validText(r.Reason, 640) || r.At.IsZero()) {
		return false
	}
	return c.Disagreement == 0 && m.Snapshot == "" && m.Corpus == nil && m.Measurement == nil && m.LocalModel == "" && !m.Forum && !m.Publish &&
		x.Parent == "" && x.Role == "lead" && x.Depth == 1 && x.Partition == nil && x.Pack == nil && !x.Divided && x.Tally == nil &&
		x.Grant.Plan && !x.Grant.Read && !x.Grant.Verify && !x.Grant.Edit && !x.Grant.Forum &&
		m.validChoiceRoutes() && c.Decided == nil && c.Selected == 0 && c.Reason == "" && workset.Fingerprint(c.Binding) &&
		len(c.Options) >= 2 && len(c.Options) <= 6 && (len(c.Plans) == 0 || len(c.Plans) == len(c.Options)) && c.Digest == m.choiceDigest()
}

// Apply only the sealed lead attempt. The model supplies one name and
// a brief public explanation. All executable inputs come from the menu.
func (t *Tx) chooseEvaluation(m *Mission, x *Task, out Outcome) error {
	a := out.Action
	if !m.validSelector(*x) || !m.validReadingReceipt(*x, out) || !ValidID(out.Reference) ||
		out.Failure != "" || out.Uncertain || out.Throttle != nil ||
		out.Tool != nil || out.Observation != "" || out.Scores != nil || out.Grade != nil || out.Verified || out.Measure != "" ||
		!out.Tests[0].Empty() || !out.Tests[1].Empty() ||
		!validText(a.Text, 640) || fingerprint(a) != fingerprint(Action{Kind: "select_evaluation", Selection: a.Selection, Text: a.Text}) {
		return ErrDenied
	}
	var recorded bool
	if !t.read("SELECT EXISTS(SELECT 1 FROM ensemble.model_requests WHERE tenant=$1 AND space=$2 AND id=$3)", &recorded, t.Tenant, t.Space, x.Attempt) || !recorded {
		return ErrDenied
	}
	c := m.EvaluationChoice
	if !t.matchOffer(*m) {
		return ErrDenied
	}
	if c.First != nil {
		// Even a current lease cannot reuse a first-pass model request.
		var distinct bool
		if !t.read(`SELECT EXISTS (
        SELECT 1 FROM ensemble.model_requests first_call
        JOIN ensemble.model_requests second_call USING (tenant,space)
        WHERE first_call.tenant=$1 AND first_call.space=$2 AND first_call.id=$3 AND second_call.id=$4
          AND first_call.data->>'digest' <> second_call.data->>'digest')`, &distinct, t.Tenant, t.Space, c.First.Attempt, x.Attempt) || !distinct {
			return ErrDenied
		}
	}
	idx := slices.IndexFunc(c.Options, func(p EvaluationOption) bool { return p.Source == a.Selection })
	if idx < 0 && a.Selection != "none" {
		return ErrDenied
	}
	if a.Selection == "none" || c.First != nil && idx+1 != c.First.Option {
		c.Attempt = x.Attempt
		c.Decided = &t.Now
		c.Reason = a.Text
		x.State = "ready"
		t.putTask(x)
		message := "The lead declined the offered evaluations."
		if idx >= 0 {
			c.Disagreement = idx + 1
			message = "The two readings selected different evaluations."
		} else if c.First != nil {
			message = "The second reading declined to run the proposed evaluation."
		}
		t.Event(m.ID, "evaluation.declined", message)
		t.invalidate(m, "blocked", "None of the offered evaluations was selected. Start a new mission with different evidence.")
		if c.Disagreement != 0 {
			t.say(*m, "lead", "blocked", "The two readings selected different checks. I did not start either one.")
		} else {
			t.say(*m, "lead", "blocked", "I did not start an evaluation. "+c.Reason)
		}
		return t.failure
	}
	p := c.Options[idx]
	source, err := t.sourceRecord(p.Source)
	if err != nil || source.ID != p.Source || source.Name != p.Name || source.Corpus == nil || *source.Corpus != p.Profile.Manifest || source.Hash() != p.Profile.Program {
		return ErrDenied
	}
	if p.Profile.Matrix != "" {
		if source.Matrix == nil {
			return ErrDenied
		}
		if _, err := source.Matrix.Compile(p.Profile.Manifest); err != nil {
			return ErrDenied
		}
	} else if source.Matrix != nil {
		return ErrDenied
	}
	if c.First == nil {
		c.First = &EvaluationReading{Attempt: x.Attempt, Option: idx + 1, Reason: a.Text, At: t.Now}
		x.State = "ready"
		x.ReadyAt = t.Now
		t.putTask(x)
		t.Event(m.ID, "evaluation.proposed", p.Source)
		return t.failure
	}
	// A denied application can still persist its attempt failure. Do not
	// mutate the real menu or lead until the first ranges are valid.
	next, lead, decision := *m, *x, *c
	decision.Attempt = x.Attempt
	decision.Decided = &t.Now
	decision.Reason = a.Text
	decision.Selected = idx + 1
	next.EvaluationChoice = &decision
	next.Snapshot = p.Source
	next.Corpus = &p.Profile
	if len(c.Plans) > 0 {
		plan := c.Plans[idx]
		next.Measurement = &plan
	}
	lead.Partition = &workset.Range{First: 1, Last: p.Profile.Jobs}
	if err := t.partition(next, &lead); err != nil {
		if t.failure != nil {
			return t.failure
		}
		return ErrDenied
	}
	*m, *x = next, lead
	return nil
}
