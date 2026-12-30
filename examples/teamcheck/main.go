// Build for GOOS=wasip1 GOARCH=wasm. The trusted checker owns both the
// routing semantics and the cases. Only the two policy files are inputs.
package main

import (
	"encoding/json"
	"os"
)

func read(name string, v any) {
	b, err := os.ReadFile("/" + name)
	if err != nil || json.Unmarshal(b, v) != nil {
		os.Exit(1)
	}
}

func main() {
	var entry struct{ RememberInvitation, CheckMembership bool }
	var resume struct{ ResumeInvitation, RequireConsent bool }
	read("entry.json", &entry)
	read("resume.json", &resume)
	passed := 0
	check := func(ok bool) {
		if ok {
			passed++
		}
	}
	// Two stage-specific observations distinguish partial improvements.
	check(entry.RememberInvitation)
	check(resume.ResumeInvitation)
	// Exercise the full path, including every denied and ordinary case.
	for _, invited := range []bool{false, true} {
		for _, member := range []bool{false, true} {
			for _, consent := range []bool{false, true} {
				allowed := (!entry.CheckMembership || member) && (!resume.RequireConsent || consent)
				remembered := invited && entry.RememberInvitation
				workspace := allowed && remembered && resume.ResumeInvitation
				check(allowed == (member && consent) && workspace == (member && consent && invited))
			}
		}
	}
	_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"checks": 10, "passed": passed, "summary": "Invitation capture and return, membership, consent and ordinary sign-in"})
}
