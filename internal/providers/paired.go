package providers

import (
	"github.com/eoisa/isa-harness/internal/core"
	"slices"
)

// Suggest one next step without silently accepting or dispatching it.
// All IDs and edits remain subject to normal checks at the scheduler.
func (f *frame) pairedStep(j core.Job, g core.Grant, steps []handoff, covered, inspectFirst bool) {
	m, x, data := j.Mission, j.Task, f.data
	if g.Plan && slices.Contains(g.Delegate, "builder") {
		var choices []core.Action
		for _, step := range steps {
			if step.action.Kind == "integrate" {
				a := step.action
				a.Text = step.Work
				choices = append(choices, a)
			}
		}
		if len(choices) > 0 {
			data["integrationChoices"] = choices
			f.system += "\nEach entry in integrationChoices is a legal action to test two independently checked changes together. Choose one now. Copy the full action including kind, text and the parts array with both exact patch IDs. An action without parts is invalid. The new candidate requires a fresh verdict. Only use block for a concrete hard limit."
		} else if len(passingIDs(j)) == 0 && len(steps) == 1 && steps[0].action.Kind == "fork" {
			next := steps[0].action
			next.Text = steps[0].Work
			data["assignmentAction"] = next
			f.system += "\nOne small function is in scope. Assign a single builder at a time to avoid overlapping edits. Use assignmentAction now to request one repair. The independent checker runs automatically. Review the grade before dispatching more work. No extra analyst, reviewer or coordinator is needed."
		}
	}
	if x.Role == "coordinator" && x.ID != "" {
		// A planner below the lead can test a combination but cannot
		// deliver. Return its own checked work up the delegation tree.
		ids := passingIDs(j)
		for _, a := range j.Artifacts {
			if a.Kind != "patch" || len(a.Parts) != 2 || a.Task != x.ID || a.Mission != m.ID || a.Revision != m.Revision || !slices.Contains(ids, a.ID) {
				continue
			}
			data["reportAction"] = core.Action{Kind: "report", Text: "The independent verifier passed combined candidate " + a.ID + ". Live product impact remains unmeasured."}
			f.system += "\nYour combined candidate passed its independent test. Report the result to your parent now using reportAction. Only the lead may select a candidate for delivery. No new edit or assignment is needed. Report any remaining concern."
			break
		}
	}
	if covered {
		data["reportAction"] = core.Action{Kind: "report", Text: "A candidate or compatible combination is already available for planner review. I made no further edits."}
		f.system += "\nOther builders already supplied the work for the next test or review. Avoid a duplicate edit. Return the assignment to the parent using reportAction now."
	} else if g.Edit && x.Failures > 0 && !inspectFirst {
		f.system += "\nThe earlier action was not accepted. JSON escapes already represent source characters. A replacement must change behavior. When statements lists a relevant untestedAlternative, use kind=try, the exact option number and a short reason in text. The checker will test it."
	} else if g.Edit {
		f.system += "\nPropose one change in the original file. A planner can combine complementary changes. The options can focus on untried conditions. Read the brief and use kind=try with the option number and text explaining why, if an untestedAlternative would fix a reported issue. Never change two lines or return an unchanged statement."
	}
}
