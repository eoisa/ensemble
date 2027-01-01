package providers

import (
	"strings"
	"testing"
)

const localStream = `data: {"choices":[{"index":0,"delta":{"role":"assistant","content":null}}],"id":"receipt_1","model":"ensemble-qwen3-4b","object":"chat.completion.chunk"}

data: {"choices":[{"index":0,"delta":{"content":"{\"kind\":\"read\","}}],"id":"receipt_1","model":"ensemble-qwen3-4b","object":"chat.completion.chunk"}

data: {"choices":[{"index":0,"delta":{"content":"\"path\":\"src/invite.js\"}"}}],"id":"receipt_1","model":"ensemble-qwen3-4b","object":"chat.completion.chunk"}

data: {"choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"id":"receipt_1","model":"ensemble-qwen3-4b","object":"chat.completion.chunk"}

data: {"choices":[],"id":"receipt_1","model":"ensemble-qwen3-4b","object":"chat.completion.chunk","usage":{"prompt_tokens":250,"completion_tokens":12,"total_tokens":262}}

data: [DONE]

`

func TestStreamParser(t *testing.T) {
	raw := ": heartbeat\r\n\r\nevent: update\r\ndata: first\r\ndata: second\r\n\r\n"
	n := 0
	if err := events(strings.NewReader(raw), func(e frameEvent) error {
		n++
		if e.name != "update" || string(e.data) != "first\nsecond" || e.at.IsZero() {
			t.Fatal("incorrect frame")
		}
		return nil
	}); err != nil || n != 1 {
		t.Fatal(err, n)
	}
	for _, s := range []string{"", ": no data\n\n", "event: x\nevent: y\ndata: {}\n\n", "data: invalid\xff\n\n", "data: x\n", "data: " + strings.Repeat("x", 4<<20+1) + "\n\n", "data: a\n\n" + strings.Repeat(": ping\n", 2400000)} {
		if err := events(strings.NewReader(s), func(frameEvent) error { return nil }); err == nil {
			t.Fatal("invalid framing accepted", len(s))
		}
	}
}

func TestLocalStreamIdentityAndTerminalReceipt(t *testing.T) {
	var result deviceReply
	if err := deviceStream(strings.NewReader(localStream), &result); err != nil || result.progress.Empty() || result.ID != "receipt_1" || result.Usage.Output != 12 || len(result.Choices) != 1 || result.Choices[0].Message.Content != `{"kind":"read","path":"src/invite.js"}` {
		t.Fatal(err, result)
	}
	for _, bad := range []string{
		strings.Replace(localStream, "receipt_1", "receipt_2", 1),
		strings.Replace(localStream, `"index":0`, `"index":1`, 1),
		strings.Replace(localStream, "ensemble-qwen3-4b", "unapproved", 1),
		strings.Replace(localStream, `"content":null`, `"tool_calls":[]`, 1),
		strings.Replace(localStream, `"content":null`, `"content":"a","content":null`, 1),
		strings.Replace(localStream, "262", "253", 1),
		strings.Replace(localStream, `"finish_reason":"stop"`, `"finish_reason":null`, 1),
		strings.Split(localStream, "data: [DONE]")[0], localStream + localStream,
	} {
		if deviceStream(strings.NewReader(bad), &deviceReply{}) == nil {
			t.Fatal("invalid stream accepted")
		}
	}
}
