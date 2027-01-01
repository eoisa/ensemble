package sandbox

import (
	"os"
	"os/exec"
	"syscall"
	"testing"
)

// Changing priority is a process-wide operation here. Only the disposable
// child may exercise it so the rest of the worker and test runner are untouched.
func TestInheritedCheckerPriority(t *testing.T) {
	if os.Getenv("ENSEMBLE_TEST_LOW_PRIORITY") == "child" {
		nice := func() int {
			t.Helper()
			n, err := syscall.Getpriority(syscall.PRIO_PROCESS, 0)
			if err != nil {
				t.Fatal(err)
			}
			return n
		}
		original := nice()
		if err := lowerCheckerPriority(); err != nil {
			t.Fatal(err)
		}
		if got := nice(); got != max(original, 10) {
			t.Fatalf("first setting: got %d from %d", got, original)
		}
		// A service may deliberately run at an even lower priority.
		low := max(16, original)
		if err := syscall.Setpriority(syscall.PRIO_PROCESS, 0, low); err != nil {
			t.Fatal(err)
		}
		if err := lowerCheckerPriority(); err != nil {
			t.Fatalf("inherited nice %d: %v", low, err)
		}
		if got := nice(); got != low {
			t.Fatalf("increased priority from %d to %d", low, got)
		}
		return
	}
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestInheritedCheckerPriority$")
	cmd.Env = []string{"ENSEMBLE_TEST_LOW_PRIORITY=child"}
	if log, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("checker failed: %v %s", err, log)
	}
}
