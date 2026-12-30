package providers

import (
	"github.com/eoisa/isa-harness/internal/core"
	"slices"
)

// Project administrator intent into the model's menu without the host
// path, program bytes, hashes or any authority to choose arguments.
type toolOption struct {
	Key     string   `json:"key"`
	Purpose string   `json:"purpose"`
	Counts  []string `json:"counts"`
}

func analysis(j core.Job, data map[string]any) []string {
	var keys []string
	var available []toolOption
	for _, s := range j.Mission.AvailableTools(j.Task) {
		keys = append(keys, s.Key)
		available = append(available, toolOption{s.Key, s.Purpose, s.Fields})
	}
	if len(keys) > 0 {
		data["tools"] = available
	}
	if facts := j.ToolFacts(); len(facts) > 0 {
		data["analysis"] = facts
		if c := j.Mission.CrossCheck; c != nil && c.Revision == j.Mission.Revision && j.Task.Role == "lead" {
			data["independentRun"] = map[string]string{"key": c.Key, "state": c.State}
		}
	}
	return keys
}

// A tool child is not an independent researcher or implementation owner.
func teamWithoutTools(j core.Job) core.Job {
	if len(j.Mission.Tools) == 0 {
		return j
	}
	j.Children = slices.DeleteFunc(slices.Clone(j.Children), func(x core.Task) bool { return x.Role == "tool" })
	return j
}
