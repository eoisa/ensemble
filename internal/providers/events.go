package providers

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"mime"
	"net/http"
	"time"
	"unicode/utf8"
)

var errStream = errors.New("incomplete or inconsistent provider stream")

type frameEvent struct {
	name string
	data []byte
	at   time.Time
}

func isStream(h http.Header) bool {
	mt, _, err := mime.ParseMediaType(h.Get("Content-Type"))
	return err == nil && mt == "text/event-stream"
}

// Read one bounded SSE response, never reconnect. Keepalive comments and
// empty frames are not progress. Timestamp a complete frame before decoding
// its JSON. An unterminated event is not a usable receipt.
func events(r io.Reader, visit func(frameEvent) error) error {
	const maxBody = 16 << 20
	const maxEvent = 4 << 20
	l := &io.LimitedReader{R: r, N: maxBody + 1}
	scan := bufio.NewScanner(l)
	scan.Buffer(make([]byte, 4096), maxEvent+32)
	var data bytes.Buffer
	var name string
	frames := 0
	for scan.Scan() {
		line := scan.Bytes()
		if !utf8.Valid(line) {
			return errStream
		}
		if len(line) == 0 {
			if data.Len() > 0 {
				frames++
				if frames > 131072 {
					return errStream
				}
				if err := visit(frameEvent{name, data.Bytes()[:data.Len()-1], time.Now()}); err != nil {
					return err
				}
			}
			data.Reset()
			name = ""
			continue
		}
		if line[0] == ':' {
			continue
		}
		field, value, _ := bytes.Cut(line, []byte(":"))
		value = bytes.TrimPrefix(value, []byte(" "))
		switch string(field) {
		case "event":
			if name != "" || len(value) > 150 {
				return errStream
			}
			name = string(value)
		case "data":
			if data.Len()+len(value) > maxEvent {
				return errStream
			}
			data.Write(value)
			data.WriteByte('\n')
		}
	}
	if scan.Err() != nil || l.N == 0 || frames == 0 || data.Len() != 0 || name != "" {
		return errStream
	}
	return nil
}
