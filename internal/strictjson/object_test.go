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

func TestDocument(t *testing.T) {
	for _, data := range []string{`{}`, `[]`, `[{"x":1},{"x":2},1,[false]]`} {
		if Document([]byte(data)) != nil {
			t.Fatal(data)
		}
		if data[0] == '[' && Object([]byte(data)) == nil {
			t.Fatal("array accepted as object", data)
		}
	}
	for _, data := range []string{`null`, `"x"`, `false`, `[{"a":{"ID":3,"id":2}}]`, `[{"a":1,"\u0061":1}]`, `[]{}`, `[1,`, `[{]`} {
		if Document([]byte(data)) == nil {
			t.Fatal(data)
		}
	}
}
