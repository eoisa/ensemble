package project

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// FunctionChecks defines input/output examples independently of product files.
// Only the protected checker receives these records. The test guest does not
// expose an expected value or any other test case to the JavaScript VM.
type FunctionChecks struct {
	ObjectFields   ObjectFields     `json:"objectFields,omitempty"`
	PairStatements bool             `json:"pairStatements,omitempty"`
	Helpers        []FunctionTarget `json:"helpers,omitempty"`
	Path           string           `json:"path"`
	Function       string           `json:"function"`
	Cases          []FunctionCase   `json:"cases"`
}

// ObjectFields distinguishes omission (positional arguments) from an
// explicitly malformed or empty field list.
type ObjectFields []string

func (f *ObjectFields) UnmarshalJSON(data []byte) error {
	var v []string
	if err := json.Unmarshal(data, &v); err != nil || len(v) < 1 || len(v) > 8 {
		return errors.New("expected an ordered list of 1 to 8 object fields")
	}
	*f = v
	return nil
}

type FunctionCase struct {
	Args   []Scalar `json:"args"`
	Expect Scalar   `json:"expect"`
}

// Scalar is limited to JavaScript primitives with exact representations.
// Reject missing/null values, objects, floats and lossy integer conversions.
type Scalar struct{ Value any }

func (s Scalar) valid() bool {
	switch x := s.Value.(type) {
	case string:
		return SafeText(x, 256)
	case int64:
		return x >= -9007199254740991 && x <= 9007199254740991
	case bool:
		return true
	}
	return false
}
func (s Scalar) MarshalJSON() ([]byte, error) {
	if !s.valid() {
		return nil, errScalar
	}
	return json.Marshal(s.Value)
}

var errScalar = errors.New("use a string, boolean or exact integer for each argument and expected output")

func (s *Scalar) UnmarshalJSON(b []byte) error {
	var value any
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	if err := dec.Decode(&value); err != nil {
		return errScalar
	}
	if n, ok := value.(json.Number); ok {
		i, err := strconv.ParseInt(string(n), 10, 64)
		if err != nil {
			return errScalar
		}
		value = i
	}
	*s = Scalar{Value: value}
	if !s.valid() {
		return errScalar
	}
	return nil
}

// CheckInfo is safe to show a worker. It fixes one editable target and the
// exact suite independently of the model, assignment, or proposed patch.
type CheckInfo struct {
	ObjectInput    bool   `json:"objectInput,omitempty"`
	PairStatements bool   `json:"pairStatements,omitempty"`
	Path           string `json:"path"`
	Function       string `json:"function"`
	Count          int    `json:"count"`
	Digest         string `json:"digest"`
}

var jsName = regexp.MustCompile("^[A-Za-z_$][A-Za-z0-9_$]{0,63}$")

func (checks *FunctionChecks) Inspect(s Snapshot) (CheckInfo, error) {
	var ret CheckInfo
	if checks == nil || !Modifiable(checks.Path) || !strings.HasSuffix(checks.Path, ".js") || !jsName.MatchString(checks.Function) {
		return ret, errors.New("choose one editable JavaScript file and a named function")
	}
	text, ok := s.Files[checks.Path]
	_, module := ModuleEntry(text, checks.Function)
	if module && len(checks.Helpers) != 0 {
		return ret, errors.New("check a standalone named export without helper files")
	}
	if !ok || len(text) > 3200 || strings.Count(text, "\n") > 100 || strings.TrimSpace(s.Brief) == "" || !module && !regexp.MustCompile("(?m)^[ \\t]*function[ \\t]+"+regexp.QuoteMeta(checks.Function)+"[ \\t]*\\(").MatchString(text) {
		return ret, errors.New("include a brief and a named function declaration in a source file of at most 3,200 bytes and 100 line breaks")
	}
	if checks.PairStatements && len(checks.Helpers) > 0 {
		return ret, errors.New("pairStatements needs exactly one target file with no helpers")
	}
	if err := checks.validateHelpers(s); err != nil {
		return ret, err
	}
	data, err := checks.exampleData()
	if err != nil {
		return ret, err
	}
	hash := sha256.Sum256(data)
	return CheckInfo{ObjectInput: checks.ObjectFields != nil, PairStatements: checks.PairStatements, Path: checks.Path, Function: checks.Function, Count: len(checks.Cases), Digest: hex.EncodeToString(hash[:])}, nil
}

// ValidateExamples checks the case format without a checkout. For
// execution, Inspect must also match the source, function and helpers.
func (checks *FunctionChecks) ValidateExamples() error {
	_, err := checks.exampleData()
	return err
}

// CheckObjectFields binds positional test values to one ordered set of
// property names. Every case is a complete, flat object or the entire
// suite uses the original positional calling convention.
func (checks *FunctionChecks) CheckObjectFields() error {
	if checks.ObjectFields == nil {
		return nil
	}
	if len(checks.ObjectFields) < 1 || len(checks.ObjectFields) > 8 {
		return errors.New("choose 1 to 8 fields for a single object argument")
	}
	seen := map[string]bool{}
	for _, key := range checks.ObjectFields {
		if !jsName.MatchString(key) || seen[key] || key == "__proto__" || key == "prototype" || key == "constructor" {
			return errors.New("choose distinct, ordinary JavaScript field names")
		}
		seen[key] = true
	}
	for _, c := range checks.Cases {
		if len(c.Args) != len(checks.ObjectFields) {
			return errors.New("supply one scalar value per object field in every example")
		}
	}
	return nil
}

func (checks *FunctionChecks) exampleData() ([]byte, error) {
	if checks == nil {
		return nil, errors.New("missing example suite")
	}
	if len(checks.Cases) < 2 || len(checks.Cases) > 96 {
		return nil, errors.New("supply 2 to 96 distinct function checks")
	}
	if err := checks.CheckObjectFields(); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	answers := map[string]bool{}
	for _, example := range checks.Cases {
		if len(example.Args) < 1 || len(example.Args) > 8 {
			return nil, errors.New("supply one to eight arguments per check")
		}
		inputs, err := json.Marshal(example.Args)
		if err != nil {
			return nil, errScalar
		}
		if seen[string(inputs)] {
			return nil, errors.New("repeated function inputs")
		}
		seen[string(inputs)] = true
		want, err := example.Expect.MarshalJSON()
		if err != nil {
			return nil, errScalar
		}
		answers[string(want)] = true
	}
	if len(answers) < 2 {
		return nil, errors.New("exercise at least two different expected outputs")
	}
	data, err := json.Marshal(checks)
	if err != nil || len(data) > 64<<10 {
		return nil, errors.New("keep protected checks within 64 KiB")
	}
	return data, nil
}

// LocalStatement limits a model repair to one displayed statement.
// Repeated lines cannot identify a unique replacement in a source file.
func LocalStatement(line string) bool {
	line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
	if strings.ContainsAny(line, "\r\n\u2028\u2029") {
		return false
	}
	s := strings.TrimSpace(line)
	if len(s) > 400 || !strings.HasSuffix(s, ";") || strings.Count(s, ";") != 1 {
		return false
	}
	for _, prefix := range []string{"if (", "if(", "return ", "const ", "let ", "var "} {
		if strings.HasPrefix(s, prefix) {
			return true
		}
	}
	return false
}

func (c CheckInfo) Allows(s Snapshot, edits []Edit) bool {
	if len(edits) != 1 || edits[0].Path != c.Path || !Modifiable(c.Path) {
		return false
	}
	edit := edits[0]
	if len(edit.After) > 512 || len(edit.Before) > 512 || strings.TrimSpace(edit.Before) == strings.TrimSpace(edit.After) {
		return false
	}
	if edit.After != "" && (strings.HasSuffix(edit.Before, "\n") != strings.HasSuffix(edit.After, "\n") || !LocalStatement(edit.After)) {
		return false
	}
	for _, line := range strings.SplitAfter(s.Files[c.Path], "\n") {
		if line == edit.Before && LocalStatement(line) {
			return true
		}
	}
	return false
}

// ReadPatch accepts only a byte-for-byte export of one permitted file change.
// No path in the diff is interpreted as a filesystem location. Re-rendering
// binds context, offsets, line endings and the unique target in one check.
func (c CheckInfo) ReadPatch(s Snapshot, diff string) (Edit, Snapshot, error) {
	invalid := errors.New("expected the exact exported function patch for this snapshot")
	if len(diff) > 128<<10 || !strings.HasPrefix(diff, "--- a/"+c.Path+"\n+++ b/"+c.Path+"\n@@ ") {
		return Edit{}, Snapshot{}, invalid
	}
	var removed, added []string
	lines := strings.SplitAfter(diff, "\n")
	for i, v := range lines {
		if i < 3 || v == "" || (v[0] != '+' && v[0] != '-') {
			continue
		}
		dest := &removed
		if v[0] == '+' {
			dest = &added
		}
		if len(*dest) == 2 {
			return Edit{}, Snapshot{}, invalid
		}
		value := v[1:]
		if i+1 < len(lines) && lines[i+1] == "\\ No newline at end of file\n" {
			value = strings.TrimSuffix(value, "\n")
		}
		*dest = append(*dest, value)
	}
	var edit Edit
	switch {
	case len(removed) == 1 && len(added) <= 1:
		edit = Edit{Path: c.Path, Before: removed[0]}
		if len(added) == 1 {
			edit.After = added[0]
		}
		if !c.Allows(s, []Edit{edit}) {
			return Edit{}, Snapshot{}, invalid
		}
	case len(removed) == 2 && len(added) == 2:
		var ok bool
		edit, ok = c.Pair(s, Edit{Path: c.Path, Before: removed[0], After: added[0]}, Edit{Path: c.Path, Before: removed[1], After: added[1]})
		if !ok {
			return Edit{}, Snapshot{}, invalid
		}
	default:
		return Edit{}, Snapshot{}, invalid
	}
	next, canonical, err := s.Apply([]Edit{edit})
	if err != nil || diff != canonical {
		return Edit{}, Snapshot{}, invalid
	}
	return edit, next, nil
}
