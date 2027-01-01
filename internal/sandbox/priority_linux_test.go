package sandbox

import (
	"bytes"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"syscall"
	"testing"
)

func TestCheckerPriority(t *testing.T) {
	if value := os.Getenv("ENSEMBLE_TEST_CHECKER_NICE"); value != "" {
		want, err := strconv.Atoi(value)
		if err != nil {
			t.Fatal(err)
		}
		// Hold multiple threads at once. Checking only the thread that
		// entered main would miss normal-priority evaluator threads.
		const threads = 6
		got := make(chan int, threads)
		release := make(chan struct{})
		defer close(release)
		for range threads {
			go func() {
				runtime.LockOSThread()
				defer runtime.UnlockOSThread()
				raw, err := syscall.Getpriority(syscall.PRIO_PROCESS, 0)
				if err != nil {
					t.Errorf("query nice: %v", err)
				}
				got <- 20 - raw
				<-release
			}()
		}
		for range threads {
			if actual := <-got; actual != want {
				t.Errorf("nice %d, want %d", actual, want)
			}
		}
		return
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	before, err := syscall.Getpriority(syscall.PRIO_PROCESS, 0)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		cmd := exec.Command(os.Args[0], "-test.run=^TestCheckerPriority$")
		cmd.Env = []string{"ENSEMBLE_TEST_CHECKER_NICE=" + strconv.Itoa(max(10, 20-before)), "GOMAXPROCS=4"}
		var log bytes.Buffer
		cmd.Stdout, cmd.Stderr = &log, &log
		if err := startCheckerProcess(cmd); err != nil {
			t.Fatal(err)
		}
		if err := cmd.Wait(); err != nil {
			t.Fatalf("checker failed: %v %s", err, log.String())
		}
		if after, err := syscall.Getpriority(syscall.PRIO_PROCESS, 0); err != nil || after != before {
			t.Fatalf("worker priority changed from %d to %d: %v", before, after, err)
		}
	}
}
