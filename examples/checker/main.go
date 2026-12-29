// Build for GOOS=wasip1 GOARCH=wasm. This trusted fixture never reads secrets.
// It validates a declarative invitation policy in the mounted snapshot.
package main

import (
	"encoding/json"
	"os"
)

func main() {
	b, err := os.ReadFile("/welcome.json")
	if err != nil {
		os.Exit(1)
	}
	var rule struct {
		Keep    bool `json:"restoreInvitation"`
		Verify  bool `json:"checkMembership"`
		Consent bool `json:"requireConsent"`
	}
	if json.Unmarshal(b, &rule) != nil {
		os.Exit(1)
	}
	passed := 0
	for _, valid := range []bool{rule.Keep, rule.Verify, rule.Consent} {
		if valid {
			passed++
		}
	}
	_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"checks": 3, "passed": passed, "summary": "Checked destination, membership and consent"})
}
