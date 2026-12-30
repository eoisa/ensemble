package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"testing"
	"testing/synctest"
	"time"

	"github.com/eoisa/isa-harness/internal/observed"
)

func TestReplayProgress(t *testing.T) {
	for _, fail := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			var out bytes.Buffer
			p := startReplayProgress(&out, 3, 3000)
			a := p.begin(t.Context(), 2)
			b := p.begin(t.Context(), 1)
			observed.PageComplete(a, 500)
			observed.PageComplete(b, 800)
			p.match(1, 1000)
			c := p.begin(t.Context(), 3)
			observed.PageComplete(c, 200)
			synctest.Wait()
			time.Sleep(31 * time.Second)
			synctest.Wait()
			final := replayUpdate{"compared", 3, 3000, 3, 3000, map[int]int{}}
			p.match(3, 1000)
			if fail {
				observed.PageComplete(a, 600)
				p.finish(errors.New("sensitive content"))
				final = replayUpdate{"failed", 3, 3000, 2, 2000, map[int]int{2: 600}}
			} else {
				p.match(2, 1000)
				p.finish(nil)
			}
			time.Sleep(time.Minute)
			if bytes.Contains(out.Bytes(), []byte("sensitive")) {
				t.Fatal("diagnostics exposed input")
			}
			d := json.NewDecoder(&out)
			d.DisallowUnknownFields()
			for _, want := range []replayUpdate{{"started", 3, 3000, 0, 0, map[int]int{}}, {"running", 3, 3000, 1, 1000, map[int]int{2: 500, 3: 200}}, final} {
				var got replayUpdate
				if err := d.Decode(&got); err != nil || !reflect.DeepEqual(got, want) {
					t.Fatalf("got %+v, want %+v (%v)", got, want, err)
				}
			}
			if err := d.Decode(new(replayUpdate)); err != io.EOF {
				t.Fatal("late progress")
			}
		})
	}
	var silent *replayProgress
	ctx := context.Background()
	if silent.begin(ctx, 1) != ctx {
		t.Fatal("tracking without opt-in")
	}
	silent.match(1, 10)
	silent.finish(nil)
}
