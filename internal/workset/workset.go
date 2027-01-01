// Package workset commits a complete, disjoint collection of protected
// JavaScript input/output jobs before a worker can receive any of them.
package workset

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"strings"

	"github.com/eoisa/ensemble/internal/project"
	"github.com/eoisa/ensemble/internal/strictjson"
)

const (
	MaxJobs  = 35_000
	MaxCases = 1_000_000
	MaxBytes = 32 << 20
	maxLine  = 96 << 10
)

// Definition is line one of the source. Declared totals catch a truncated
// upload even when the last visible job ends at a valid line boundary.
type Definition struct {
	project.Snapshot
	ObjectFields project.ObjectFields     `json:"objectFields,omitempty"`
	Helpers      []project.FunctionTarget `json:"helpers,omitempty"`
	Matrix       *Matrix                  `json:"matrix,omitempty"`
	Path         string                   `json:"path"`
	Function     string                   `json:"function"`
	Provenance   string                   `json:"provenance"`
	Authorized   bool                     `json:"authorized"`
	Jobs         int                      `json:"jobs"`
	Cases        int                      `json:"cases"`
}
type Group struct {
	Cases []project.FunctionCase `json:"cases"`
}

// Manifest is safe to show the workspace. Its digest commits the complete
// definition (including the use grant) and every expected answer in order.
type Manifest struct {
	ObjectInput bool   `json:"objectInput,omitempty"`
	HelperCount int    `json:"helperCount,omitempty"`
	Engine      string `json:"engine,omitempty"`
	Retries     int    `json:"retries,omitempty"`
	Matrix      string `json:"matrix,omitempty"`
	JobSeconds  int    `json:"jobSeconds,omitempty"`
	Digest      string `json:"digest"`
	Program     string `json:"program"`
	Path        string `json:"path"`
	Function    string `json:"function"`
	Provenance  string `json:"provenance"`
	Jobs        int    `json:"jobs"`
	Cases       int    `json:"cases"`
}
type Entry struct {
	Number int    `json:"number"`
	Digest string `json:"digest"`
	Count  int    `json:"count"`
}

type pack struct {
	Entry
	Data json.RawMessage `json:"data"`
}

// Prepared owns canonical bytes. Callers can't change inputs between
// validation, the idempotency lookup and the final transaction.
type Prepared struct {
	matrix   json.RawMessage
	manifest Manifest
	source   project.Snapshot
	packs    []pack
}

func (p *Prepared) Manifest() Manifest { return p.manifest }
func (p *Prepared) Source() project.Snapshot {
	s := p.source
	s.Files = maps.Clone(p.source.Files)
	return s
}
func (p *Prepared) Entry(number int) (Entry, bool) {
	if number < 1 || number > len(p.packs) {
		return Entry{}, false
	}
	return p.packs[number-1].Entry, true
}

// Batches bounds each Postgres request. All batches belong to a single
// caller transaction, including the immutable definition and audit event.
func (p *Prepared) Batches(fn func(json.RawMessage) error) error {
	if p == nil || p.manifest.Jobs < 1 || len(p.packs) != p.manifest.Jobs {
		return errors.New("missing prepared jobs")
	}
	for start := 0; start < len(p.packs); {
		end, size := start, 0
		for end < len(p.packs) && end-start < 1024 && size < 1<<20 {
			size += len(p.packs[end].Data)
			end++
		}
		b, err := json.Marshal(p.packs[start:end])
		if err != nil {
			return err
		}
		if err = fn(b); err != nil {
			return err
		}
		start = end
	}
	return nil
}

// Parse accepts a single matrix definition or a definition followed by one
// protected group per line. Bound each record before decoding its arrays.
func Parse(r io.Reader) (*Prepared, error) {
	stream := &io.LimitedReader{R: r, N: MaxBytes + 1}
	reader := bufio.NewReaderSize(stream, maxLine)
	line := func(dst any) error {
		raw, err := reader.ReadSlice('\n')
		if stream.N == 0 {
			return errors.New("corpus exceeds 32 MiB")
		}
		if err != nil && err != io.EOF {
			return errors.New("cannot read record within 96 KiB")
		}
		if len(raw) == 0 {
			return io.EOF
		}
		return strictjson.Decode(bytes.NewReader(raw), dst, maxLine)
	}
	var d Definition
	if err := line(&d); err != nil {
		return nil, errors.New("expected a corpus definition on the first line")
	}
	if !d.Authorized || !project.SafeText(d.Provenance, 512) || strings.TrimSpace(d.Provenance) == "" {
		return nil, errors.New("state the source and confirm permission to run these examples")
	}
	// Inspect validates distinct declared paths and names in every job. Require
	// an exact file count here to reject unreferenced material before storage.
	if d.ID != "" || len(d.Helpers) > 3 || len(d.Files) != 1+len(d.Helpers) || d.Matrix != nil && len(d.Helpers) != 0 || d.Validate() != nil || len(d.Brief) > 4096 {
		return nil, errors.New("supply one entry file, only its declared JavaScript helpers (up to three for explicit cases), a name and a brief of at most 4 KiB without a stored ID")
	}
	if d.Matrix != nil {
		if d.ObjectFields != nil {
			return nil, errors.New("use matrix.objectInput with axis names for an object argument")
		}
		if _, err := reader.ReadByte(); err != io.EOF || stream.N == 0 {
			return nil, errors.New("a matrix is defined in one record, with no trailing groups")
		}
		return prepareMatrix(d)
	}
	if d.Jobs < 1 || d.Jobs > MaxJobs || d.Cases < 2*d.Jobs || d.Cases > 96*d.Jobs || d.Cases > MaxCases {
		return nil, errors.New("declare 1 to 35,000 jobs, with 2 to 96 cases per job and at most 1,000,000 cases")
	}
	p := &Prepared{source: d.Snapshot, manifest: Manifest{ObjectInput: d.ObjectFields != nil, HelperCount: len(d.Helpers), Program: d.Hash(), Path: d.Path, Function: d.Function, Provenance: d.Provenance, Jobs: d.Jobs, Cases: d.Cases}}
	h := sha256.New()
	enc := json.NewEncoder(h)
	// This v1 digest tag is part of the archived evidence format.
	if err := enc.Encode([]any{"isa.function-corpus.v1", d}); err != nil {
		return nil, err
	}
	seen := make(map[[32]byte]bool)
	for n := 1; n <= d.Jobs; n++ {
		var group Group
		if err := line(&group); err != nil {
			return nil, fmt.Errorf("expected a complete check group for job %d", n)
		}
		checks := project.FunctionChecks{ObjectFields: d.ObjectFields, Helpers: d.Helpers, Path: d.Path, Function: d.Function, Cases: group.Cases}
		info, err := checks.Inspect(d.Snapshot)
		if err != nil {
			return nil, fmt.Errorf("job %d: %w", n, err)
		}
		for _, c := range checks.Cases {
			// Scalar validates and normalizes numbers and escapes. An altered
			// expected value never turns an existing argument tuple into new work.
			args, err := json.Marshal(c.Args)
			if err != nil {
				return nil, err
			}
			key := sha256.Sum256(args)
			if seen[key] {
				return nil, fmt.Errorf("job %d repeats an earlier input", n)
			}
			seen[key] = true
			if len(seen) > d.Cases {
				return nil, errors.New("more cases than declared")
			}
		}
		entry := Entry{Number: n, Digest: info.Digest, Count: info.Count}
		if err = enc.Encode(entry); err != nil {
			return nil, err
		}
		data, err := json.Marshal(checks)
		if err != nil {
			return nil, err
		}
		p.packs = append(p.packs, pack{Entry: entry, Data: data})
	}
	if _, err := reader.ReadByte(); err != io.EOF || stream.N == 0 || len(seen) != d.Cases {
		return nil, errors.New("corpus length or case count differs from the declaration")
	}
	p.manifest.Digest = hex.EncodeToString(h.Sum(nil))
	return p, nil
}

// Checks returns a fresh copy for local re-evaluation after registration.
func (p *Prepared) Checks(number int) (*project.FunctionChecks, error) {
	if p.manifest.Matrix != "" {
		return nil, errors.New("matrix checks must be expanded one page at a time")
	}
	if _, ok := p.Entry(number); !ok {
		return nil, errors.New("job outside the corpus")
	}
	var c project.FunctionChecks
	if err := json.Unmarshal(p.packs[number-1].Data, &c); err != nil {
		return nil, err
	}
	return &c, nil
}
