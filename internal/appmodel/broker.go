// Package appmodel connects a desktop worker to its authenticated native
// application. Only a live, already authorized attempt can offer a prompt.
// Prompt bytes and replies are never queued for replay after a restart.
package appmodel

import (
	"context"
	"sync"
	"time"

	"github.com/eoisa/ensemble/internal/core"
)

type ClaimApplicationTurn struct {
	Grant      string `json:"grant"`
	Revision   int    `json:"revision"`
	Generation int    `json:"generation"`
}

type ApplicationTurn struct {
	ID        string `json:"id"`
	Role      string `json:"role"`
	System    string `json:"system"`
	Input     string `json:"input"`
	MaxTokens int    `json:"maxTokens"`
}

type ApplicationPoll struct {
	State      string           `json:"state"`
	Revision   int              `json:"revision"`
	Generation int              `json:"generation"`
	Turn       *ApplicationTurn `json:"turn,omitempty"`
}

type ApplicationResult struct {
	Grant  string `json:"grant"`
	Turn   string `json:"turn"`
	Text   string `json:"text,omitempty"`
	Failed bool   `json:"failed,omitempty"`
}

type binding struct {
	core.Scope
	owner, mission, grant string
	revision, generation  int
}

func bind(s core.Scope, m core.Mission) binding {
	return binding{s, m.Owner, m.ID, m.ApplicationModel.Grant, m.Revision, m.Generation}
}

type pending struct {
	key     binding
	turn    ApplicationTurn
	ctx     context.Context
	claimed bool
	reply   chan ApplicationResult
}

type Broker struct {
	mu    sync.Mutex
	turns map[string]*pending
}

func (b *Broker) Invoke(ctx context.Context, s core.Scope, m core.Mission, turn ApplicationTurn) (ApplicationResult, error) {
	p := &pending{key: bind(s, m), turn: turn, ctx: ctx, reply: make(chan ApplicationResult, 1)}
	b.mu.Lock()
	if b.turns == nil {
		b.turns = make(map[string]*pending)
	}
	if b.turns[turn.ID] != nil {
		b.mu.Unlock()
		return ApplicationResult{}, core.ErrConflict
	}
	b.turns[turn.ID] = p
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		delete(b.turns, turn.ID)
		b.mu.Unlock()
	}()
	// Don't tie up workers for the full execution deadline when the owner
	// has disconnected. Once claimed, never offer the same call twice.
	timer := time.NewTimer(15 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return ApplicationResult{}, ctx.Err()
		case <-timer.C:
			b.mu.Lock()
			if !p.claimed {
				delete(b.turns, turn.ID)
				b.mu.Unlock()
				return ApplicationResult{}, core.ErrIdle
			}
			b.mu.Unlock()
		case result := <-p.reply:
			return result, nil
		}
	}
}

func (b *Broker) Claim(s core.Scope, m core.Mission, claim ClaimApplicationTurn) ApplicationPoll {
	poll := ApplicationPoll{State: m.State, Revision: m.Revision, Generation: m.Generation}
	if m.State != "running" || m.Revision != claim.Revision || m.Generation != claim.Generation || claim.Grant != m.ApplicationModel.Grant {
		return poll
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, p := range b.turns {
		if !p.claimed && p.key == bind(s, m) && p.ctx.Err() == nil {
			p.claimed = true
			poll.Turn = &p.turn
			break
		}
	}
	return poll
}

func (b *Broker) Complete(s core.Scope, m core.Mission, result ApplicationResult) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	p := b.turns[result.Turn]
	if m.State != "running" || p == nil || !p.claimed || p.key != bind(s, m) || result.Grant != p.key.grant || p.ctx.Err() != nil {
		return core.ErrStale
	}
	if result.Failed != (result.Text == "") || len(result.Text) > 128<<10 {
		return core.ErrInvalid
	}
	delete(b.turns, result.Turn)
	p.reply <- result
	return nil
}
