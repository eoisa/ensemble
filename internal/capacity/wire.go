package capacity

import (
	"bytes"
	"encoding/json"
	"errors"
)

// Zero is a valid timestamp relative to the window. An omitted or null
// timestamp must never manufacture an interval starting at the origin.
func decodeWithTimes(data []byte, dst any, from, until string) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	for _, name := range []string{from, until} {
		if len(fields[name]) == 0 || string(fields[name]) == "null" {
			return errors.New("missing timing bound")
		}
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	return d.Decode(dst)
}
func (a *Attempt) UnmarshalJSON(data []byte) error {
	type raw Attempt
	return decodeWithTimes(data, (*raw)(a), "grantedNs", "untilNs")
}
func (s *Span) UnmarshalJSON(data []byte) error {
	type raw Span
	return decodeWithTimes(data, (*raw)(s), "startNs", "endNs")
}
