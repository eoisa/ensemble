package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFleetCheck(t *testing.T) {
	for _, tc := range []struct {
		name             string
		tail             string
		warning, invalid bool
	}{
		{"no work", `,"demand":{"cap":100,"running":0,"publishing":0,"taskGap":false,"publisherGap":false}`, false, false},
		{"tasks quiet", `,"demand":{"cap":100,"running":2,"publishing":0,"taskGap":true,"publisherGap":false}`, true, false},
		{"publisher quiet", `,"recent":1,"exclusiveSlots":2,"separatePublisher":true,"demand":{"cap":100,"running":12,"publishing":1,"taskGap":false,"publisherGap":true}`, true, false},
		{"combined", `,"recent":1,"sharedSlots":3,"demand":{"cap":100,"running":3,"publishing":1,"taskGap":false,"publisherGap":false}`, false, false},
		{"no mission counts", "", false, true},
		{"missing running count", `,"demand":{"cap":100,"publishing":0}`, false, true},
		{"null publishing count", `,"demand":{"cap":100,"running":0,"publishing":null}`, false, true},
		{"contradictory status", `,"demand":{"cap":100,"running":2,"publishing":1,"taskGap":false,"publisherGap":false}`, false, true},
		{"impossible count", `,"demand":{"cap":100,"running":101,"publishing":0,"taskGap":true,"publisherGap":false}`, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.URL.RequestURI() != "/v1/fleet" || r.Header.Get("Authorization") != "Bearer test" {
					t.Error("wrong request")
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"at":"2026-12-31T12:06:00Z","windowSeconds":30,"items":[{"executor":"internal"}]` + tc.tail + `}`))
			}))
			defer s.Close()
			var out bytes.Buffer
			err := (apiClient{origin: s.URL, token: "test"}).checkFleet(t.Context(), &out)
			if (err != nil) != (tc.warning || tc.invalid) || (out.Len() == 0) != tc.invalid || bytes.Contains(out.Bytes(), []byte("internal")) {
				t.Fatal(out.String(), err)
			}
		})
	}
}
