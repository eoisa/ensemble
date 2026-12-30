package sandbox

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"

	"github.com/eoisa/isa-harness/internal/observed"
	"github.com/eoisa/isa-harness/internal/project"
	"github.com/eoisa/isa-harness/internal/strictjson"
	"github.com/eoisa/isa-harness/internal/workset"
)

// Independent, bounded duplex pipes. A fresh worker owns exactly one child
// and one already authenticated checker. Inputs never include the job,
// its lease, the customer ID, a path on the host or model credentials.
const pipeLimit = 512 << 10
const moduleLimit = 32 << 20

var errEngine = errors.New("protected checker process unavailable")

type matrixInput struct {
	Source   project.Snapshot
	Matrix   *workset.Matrix
	Manifest workset.Manifest
	Entry    workset.Entry
}
type engineStart struct {
	Engine string `json:",omitempty"`
	Digest string
	Slots  int
}
type engineCall struct {
	ID    uint64
	Input *matrixInput // nil cancels this invocation only
}
type engineEvent struct {
	ID     uint64
	Kind   string
	Count  int
	Timing *observed.Transit `json:",omitempty"`
}

const (
	pageDone     = "page"
	doneGrading  = "grade"
	badPage      = "failed"
	cancelledJob = "cancelled"
	expiredPage  = "expired"
	expiredJob   = "deadline"
)

func writeBlock(w io.Writer, data []byte, limit int) error {
	if len(data) == 0 || len(data) > limit {
		return errEngine
	}
	var size [4]byte
	binary.BigEndian.PutUint32(size[:], uint32(len(data)))
	if n, err := w.Write(size[:]); err != nil || n != len(size) {
		return errEngine
	}
	if n, err := w.Write(data); err != nil || n != len(data) {
		return errEngine
	}
	return nil
}
func readBlock(r io.Reader, limit int) ([]byte, error) {
	var size [4]byte
	if _, err := io.ReadFull(r, size[:]); err != nil {
		return nil, err
	}
	n := binary.BigEndian.Uint32(size[:])
	if n == 0 || n > uint32(limit) {
		return nil, errEngine
	}
	data := make([]byte, n)
	if _, err := io.ReadFull(r, data); err != nil {
		return nil, err
	}
	return data, nil
}
func sendFrame(w io.Writer, msg any) error {
	data, err := json.Marshal(msg)
	if err != nil {
		return errEngine
	}
	return writeBlock(w, data, pipeLimit)
}
func readFrame(r io.Reader, msg any) error {
	raw, err := readBlock(r, pipeLimit)
	if err != nil {
		return err
	}
	return strictjson.Decode(bytes.NewReader(raw), msg, pipeLimit)
}
