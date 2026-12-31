package core

import (
	"strings"

	"github.com/eoisa/isa-harness/internal/workset"
)

// EvaluationReader discloses a role, provider/model, input plus output
// allowance and a single-call ceiling. Bind account and rate constraints
// without copying the quota identifier into mission or browser records.
type EvaluationReader struct {
	Role     string `json:"role"`
	Provider string `json:"provider"`
	Price    int64  `json:"price"`
	Tokens   int    `json:"tokens"`
	Seal     string `json:"seal"`
}

func readerFor(role string, q Quote) EvaluationReader {
	return EvaluationReader{role, q.Provider, q.MaxCost, q.Tokens, fingerprint([]any{"evaluation-reader-v1", role, q})}
}

func (r EvaluationReader) valid() bool {
	provider, model, _ := strings.Cut(r.Provider, "/")
	return (provider == "anthropic" || provider == "openai") && validText(model, 140) &&
		r.Price > 0 && r.Tokens > 0 && workset.Fingerprint(r.Seal)
}

// A named role controls the route. It does not delegate any other
// authority normally associated with a lead or a reviewer.
func (m Mission) ChoosingOnAccount() bool {
	return m.ChoosingEvaluation() && m.EvaluationChoice.Readers != nil
}

func (m Mission) validChoiceRoutes() bool {
	c := m.EvaluationChoice
	if c == nil {
		return false
	}
	if c.Readers == nil {
		return c.Model == DeviceModel && c.Allocated == 0
	}
	return len(c.Readers) == 2 && c.Readers[0].Role == "lead" && c.Readers[1].Role == "reviewer" &&
		c.Readers[0].valid() && c.Readers[1].valid() && c.Model == c.Readers[0].Provider &&
		c.Binding == m.Binding && workset.Fingerprint(m.PreviewID) && c.Allocated >= 0 && c.Allocated <= 2 &&
		c.Readers[0].Price <= m.Budget && c.Readers[1].Price <= m.Budget-c.Readers[0].Price
}

func (c *EvaluationChoice) reading() int {
	if c.First != nil {
		return 1
	}
	return 0
}

func (m Mission) AccountReader(x Task) (EvaluationReader, bool) {
	if !m.ChoosingOnAccount() || !m.validSelector(x) {
		return EvaluationReader{}, false
	}
	c := m.EvaluationChoice
	return c.Readers[c.reading()], true
}

func (m Mission) AcceptReaderQuote(x Task, q Quote) bool {
	r, ok := m.AccountReader(x)
	return ok && q.Account != "" && readerFor(r.Role, q) == r
}

func (t *Tx) offerReaders(in NewMission, c *EvaluationChoice) error {
	if in.Budget <= 0 || t.binding == "" || t.binding != in.ChoiceBinding || t.binding != in.Binding {
		return ErrDenied
	}
	remaining := in.Budget
	for _, role := range []string{"lead", "reviewer"} {
		q := t.prices[role]
		reader := readerFor(role, q)
		if q.Account == "" || !reader.valid() {
			return ErrDenied
		}
		if q.MaxCost > remaining {
			return invalid("the mission budget must cover one call for each of the two readers")
		}
		remaining -= q.MaxCost
		c.Readers = append(c.Readers, reader)
	}
	c.Model = c.Readers[0].Provider
	return nil
}

func (m Mission) validReadingReceipt(x Task, out Outcome) bool {
	if out.Input <= 0 || out.Output <= 0 {
		return false
	}
	if !m.ChoosingOnAccount() {
		return x.Provider == DeviceQuote().Provider && out.Charge == 0 && out.Output <= 1024 && out.Input <= 16384-out.Output
	}
	c := m.EvaluationChoice
	r, ok := m.AccountReader(x)
	return ok && c.Allocated == c.reading()+1 && x.Provider == r.Provider &&
		out.Charge > 0 && out.Charge <= r.Price && out.Output <= r.Tokens && out.Input <= r.Tokens-out.Output
}

// ReadingLabel is the complete per-option projection shared by the
// operator preview and both model requests. Provenance, files, answers,
// internal identifiers and runner configuration stay out of this type.
type ReadingLabel struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Function    string `json:"function"`
	Jobs        int    `json:"jobs"`
	Examples    int    `json:"examples"`
}

func (c *EvaluationChoice) Labels() []ReadingLabel {
	rows := make([]ReadingLabel, len(c.Options))
	for i, p := range c.Options {
		rows[i] = ReadingLabel{p.Name, p.Description, p.Profile.Function, p.Profile.Jobs, p.Profile.Cases}
	}
	return rows
}
