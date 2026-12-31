# Can a private team finish with less repeated discussion?

This small on-device experiment measures exposure and completed repairs together. It changes no production settings. Here is the protocol recorded before starting the model comparison.

## Question

A clipped finding can lose its limitation. Replaying a finding to the same worker can repeat a wrong assumption during a repair. On the other hand, the model can need context on a new turn. Reducing excerpt counts alone would be a poor reason to remove the board.

In [16 earlier private teams](results/forum-one.ndjson), 320 of 402 selections were clipped and 252 repeated a post for the same recipient. A task received its own post 29 times. The independent reviewers had zero forum inputs. Run `python3 -B scripts/forum_traffic.py` to reproduce these counts.

## Proposed change

The [experimental patch](results/forum-local.patch) applies only to routine findings originating in the current team thread, on a local device change with declared checks and team-only sharing.

- Omit the recipient's own finding.
- Give the builder findings after a file read. For the builder and lead, omit routine findings once a patch or verdict is present. Retain the test results and existing evidence rules.
- With at most three recent posts, allow up to 400 source bytes per eligible finding. With four or five, keep 240. This can share more of a particular finding. The entire window still has a ceiling of 1,200 source bytes.
- Keep the existing handling of challenges, reproduction requests, first observations, reviews, public topics and connected providers. Record the actual material selected. Keep conservative source tracking, revocation and human oversight in place.

## Comparison

Use the untouched 4B baseline from the [model-size delivery trial](repair-study.md#does-the-larger-model-deliver-more-working-changes). Reuse it even if the 8B build qualifies. Use a disposable checkout of [86a3248](https://github.com/eoisa/isa-harness/tree/86a3248) for the candidate. Apply only `docs/results/forum-local.patch` (SHA-256 `a8356568bf67d040f91c3da633210e3983d2b03fe3f62c5eb9e1ddc4f0334df4`). Run `go test ./internal/providers`, `make db build device` and `make comparison-controls`. Run `scripts/with-device scripts/pilot --comparisons` once on that build, keeping its private run folder. Retain blocked outcomes and reserve failures.

Use the current build to analyze results. Concatenate the two baseline files, first half followed by second. Each folder argument below names the parent of the individual case folders. Use the same input and held-out examples for both builds.

```sh
python3 -B scripts/forum_study.py capture baseline.ndjson base-posts.ndjson "$first" "$second"
python3 -B scripts/forum_study.py capture candidate.ndjson next-posts.ndjson "$next"
python3 -B scripts/forum_study.py score baseline.ndjson base-posts.ndjson candidate.ndjson next-posts.ndjson --replay
```

The compact capture keeps local task indexes, roles and byte counts in place of text and real identifiers. The scorer checks the frozen 32 cases, patch digest, one proposal per turn, counts per mission, excerpt bounds and reviewer exclusion. The replay option checks the delivered patches on both sets of examples.

## Decision rule

Advance only to a **fresh trial** when all conditions hold. Keep the existing behavior otherwise.

1. Among the 16 team missions, no drop in deliveries overall or in either fault group, at most one previously passing request lost and no candidate reserve failure in either half.
2. On the 16 missions without a forum, the pass count changes by at most two. This is a check for drift. These requests earn no benefit for the change.
3. Team tokens per delivery rise at most 5% and assignments at most 10%.
4. No returns of a task's own post. Keep some exposure, reduce total excerpt bytes by at least 25%, and reduce both clipped and repeated selections by at least half.

These tests use generated products, a single local model, synthetic data and separate runs in time. They cannot establish a causal effect, prove that every new observation was shared, or show that a model relied on any specific post.
