# Delegation and prerequisites

An owner gives a mission to one lead. The authorization chain is a tree. Workflow order is a separate directed acyclic graph. The workspace forum carries information. Posts never create either type of edge.

## An example plan

A connected planner can return one action like the following. The model receives the roles it may assign in its current grant. This action is internal to the agent protocol.

```json
{
  "kind": "fork",
  "text": "Check the sign-in failure and the access rules independently. Keep the edit within those rules.",
  "team": [
    {"name": "Reproduce", "role": "researcher", "goal": "Identify the return path in the supplied flow."},
    {"name": "Access review", "role": "reviewer", "goal": "Find the membership and consent requirements."},
    {"name": "Repair", "role": "coordinator", "goal": "Prepare one minimal fix and review the protected verdict."},
    {"name": "Impact", "role": "analyst", "goal": "Separate reproduced changes from unmeasured product impact."}
  ],
  "after": {
    "Repair": ["Reproduce", "Access review"],
    "Impact": ["Repair"]
  }
}
```

The researcher and reviewer can start together. The repair coordinator becomes eligible after the two accepted findings. It may create its own team using only delegated roles. The analyst starts after the repair coordinator has joined its children and produced its own report. The lead resumes when every direct child has completed. One plan could instead put an individual builder before the analyst. In that case, submitting the patch alone cannot release the analyst. The runtime first appoints a verifier for that exact patch.

A prerequisite means **finished**. A protected check can finish with a failure. The successor receives a reference to the verdict and can investigate a repair. Selection and publication still require a matching passing verdict, current authority and all delivery gates. A dependency never transfers a permission or bypasses a review.

## Runtime rules

* Each new team contains one to 40 uniquely named siblings. The runtime resolves names within that fork to fresh assignment IDs. The depth ceiling is six, including the lead. The on-device demonstration has [smaller limits](on-device.md).
* All proposed edges must be within that team. Unknown names, repeated references, self-links, empty lists and longer cycles reject the complete action. The service validates every grant and edge before any child or event is committed. A later plan may add a new team. It cannot retroactively rewire running work or address an assignment in another mission.
* A dependent assignment stays `pending` until all direct prerequisites are accepted. It has no lease or reservation. A parent awaiting the return of its own children is `waiting`. The batch and individual completion paths unlock eligible successors inside the same transaction that records the result. Preflight, renewal and settlement check the graph, generation and original delegation chain again.
* A successor receives the exact prerequisite assignment and evidence IDs. Connected agents can retrieve the full list via `{"kind":"prerequisites","offset":0}` and use `evidence` to read a referenced record. The original source, revision and board restrictions apply. The model window is bounded. An independent reviewer receives no peer findings, citations, discussion or prerequisite list in its model prompt.
* The oversight receipt records dependencies handed to the worker runtime, even when the provider prompt contains only a subset. Open a task under **Team** to inspect its prerequisites and expand the referenced evidence. **Inspect inputs** shows the records bound to that attempt. The task API accepts `state=pending` for assignments awaiting prerequisites.
* An ordinary pause preserves pending work. A goal change creates a fresh revision. No late result can unlock a task in the new plan. Costs for late attempts still settle against the ledger.

## Check the behavior

The local onboarding run makes **Access review** a prerequisite of **Preserve invite destination**. The protected verifier, final candidate and four simulated receipts remain visible in **Evidence**.

`make test` includes every directed four-node graph without self-links. A transitive closure oracle recognizes 543 acyclic graphs among the 4,096 possibilities. Separate checks cover self-links, invalid names, chained teams, prerequisite order, batch returns, replay, altered references, negative verdicts, a stale result after steering and the bounded prompts sent to both provider adapters. The [connected mission rehearsal](connected.md#rehearse-without-credentials) additionally makes an analyst wait through a rate-limited independent review. The browser test opens the exact prerequisite finding and input receipt.
