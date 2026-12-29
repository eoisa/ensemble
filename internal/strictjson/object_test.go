package strictjson

import (
	"strings"
	"testing"
)

func TestObject(t *testing.T) {
	for _, s := range []string{`{}`, `{"a":[1,2,null,true,{},{"x":3}],"b":-2.0}`, `{"x":{"x":2}}`} {
		if Object([]byte(s)) != nil {
			t.Errorf("rejected %s", s)
		}
	}
	for _, s := range []string{``, `null`, `[]`, `{} {}`, `{"command":"stop","Command":"resume"}`, `{"a":[{"x":3,"\u0078":4}]}`, `{"oops":}`, `{"x":` + strings.Repeat("[", 70) + strings.Repeat("]", 70) + "}", string([]byte{'{', '"', 0xff, '"', ':', '1', '}'})} {
		if Object([]byte(s)) == nil {
			t.Errorf("accepted %s", s)
		}
	}
}
