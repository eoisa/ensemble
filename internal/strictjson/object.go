// Package strictjson rejects ambiguous JSON before decoding control messages.
package strictjson

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"
)

var ErrInvalid = errors.New("expected a single unambiguous JSON object")

// Object rejects conflicting keys before encoding/json can silently replace
// earlier fields. Case folding matches the decoder's struct field binding.
func Object(data []byte) error {
	return validate(data, false)
}

// Document accepts an object or array of JSON values. Like Object it
// rejects duplicate keys in nested objects. In particular JSON null cannot
// silently become an empty list when decoding a remote collection.
func Document(data []byte) error {
	return validate(data, true)
}

func validate(data []byte, array bool) error {
	if !utf8.Valid(data) {
		return ErrInvalid
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil || tok != json.Delim('{') && !(array && tok == json.Delim('[')) {
		return ErrInvalid
	}
	if err = walk(dec, tok, 0); err != nil {
		return err
	}
	if _, err = dec.Token(); err != io.EOF {
		return ErrInvalid
	}
	return nil
}
func walk(dec *json.Decoder, tok json.Token, depth int) error {
	if depth > 64 {
		return ErrInvalid
	}
	delim, ok := tok.(json.Delim)
	if !ok {
		return nil
	}
	if delim != '{' && delim != '[' {
		return ErrInvalid
	}
	keys := map[string]bool{}
	for dec.More() {
		if delim == '{' {
			key, err := dec.Token()
			name, ok := key.(string)
			if err != nil || !ok {
				return ErrInvalid
			}
			name = strings.Map(func(r rune) rune {
				for next := unicode.SimpleFold(r); next > r; next = unicode.SimpleFold(r) {
					r = next
				}
				return r
			}, name)
			if keys[name] {
				return ErrInvalid
			}
			keys[name] = true
		}
		sub, err := dec.Token()
		if err != nil {
			return ErrInvalid
		}
		if err = walk(dec, sub, depth+1); err != nil {
			return err
		}
	}
	end, err := dec.Token()
	if err != nil || delim == '{' && end != json.Delim('}') || delim == '[' && end != json.Delim(']') {
		return ErrInvalid
	}
	return nil
}

// Decode reads exactly one object, including any trailing whitespace in the
// size limit. Neither truncation nor additional fields are accepted.
func Decode(in io.Reader, dst any, maxBytes int64) error {
	data, err := io.ReadAll(io.LimitReader(in, maxBytes+1))
	if err != nil || int64(len(data)) > maxBytes || Object(data) != nil {
		return ErrInvalid
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return ErrInvalid
	}
	return nil
}
