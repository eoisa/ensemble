# Ensemble

Give a lead agent a goal like **“Make onboarding better.”** The lead can ask other agents to investigate, assign a team to each change and send the result to an independent checker. You can follow the conversation, inspect decisions and stop the work.

**Experimental.** You can run a complete local mission today. A hosted customer rollout still needs live provider, GitHub, isolation and capacity trials. [See the evidence and open requirements](docs/status.md) or [plan a first customer pilot](docs/first-pilot.md).

[Guided alpha](docs/alpha.md) · [Run locally](#run-locally) · [Application SDK](#use-ensemble-in-an-application) · [Use a local model](#use-a-local-model) · [Operator guide](docs/guide.md) · [Architecture](docs/design/architecture.md) · [Security](SECURITY.md)

![Ensemble’s mission dashboard with a goal field, team choices and a completed on-device mission](docs/screenshots/ensemble.png)

In this [completed mission](docs/screenshots/mission.png), a [local model](docs/on-device.md) traced a dropped invitation to a redirect after sign-in. The patch took the sample product from 78 to 84 passing checks out of 84. The pull request and issue update were simulated. The exercise did not measure customer activation.

## Run locally

**Hosting a tester?** Follow the [supervised alpha walkthrough](docs/alpha.md). After setup, `make alpha` creates a fresh local session for one participant. Use `make alpha-device` for an optional on-device model. Both print a private browser address and discard that session’s database on normal exit. Use sample information only.

Use macOS or Linux with Git, PostgreSQL 17 or newer including server binaries on your PATH, Node 22.12 or newer, npm, Make and Python 3.12 or newer. The bootstrap script uses Go 1.26+ or fetches a verified SDK into the checkout. Run as a regular user.

```sh
git clone https://github.com/eoisa/ensemble.git
cd ensemble
make dev
```

1. Open [127.0.0.1:7310](http://127.0.0.1:7310). Choose **Continue**, then **Make onboarding better**. Check for **Practice run** and **Scripted team · No model calls** before sending.
2. Follow the team. Ask **What assumption guided the plan?** The lead reads the current record without changing the mission.
3. After delivery, open **Plan and outcome** to compare the proposal with the result. Inspect the patch under **Evidence**.

This first exercise uses deterministic agents, real PostgreSQL transactions, a small JavaScript application and simulated publication. It needs no model account. The launcher creates a socket-only cluster under `.local/ensemble/`. Use only synthetic inputs. Keep the demo on loopback with no public tunnel or proxy. Stop the foreground server with Ctrl+C, run `make stop` to stop its database and use `make start` to return after setup.

**Updating an existing checkout?** The CLI is now `ensemble` and settings use the `ENSEMBLE_` prefix. Stop the previous demo before starting Ensemble on port 7310. The new demo starts with a separate database and credentials. [See the upgrade notes](docs/guide.md#updating-an-existing-checkout).

## Use Ensemble in an application

The [TypeScript SDK](sdk/typescript/README.md) exposes the [OpenAPI 3.1 contract](api/openapi.json) and can run application-defined missions with local tools, independent review and approved writes. [Owlfred](https://github.com/eoisa/owlfred) is the first native client. The [application guide](docs/applications.md) explains how to connect to a hosted workspace, share a local service, or bundle a private runtime.

Use [general-purpose tasks](sdk/typescript/README.md#general-purpose-tasks) to turn instructions into a reviewable plan, a written answer, an email draft or a code patch. The application chooses which readers are available and approves each external action separately.

After bootstrap, run both examples without a provider account on macOS or Linux.

```sh
make desktop sdk
node sdk/typescript/examples/meeting-brief.mjs .local/desktop
node sdk/typescript/examples/task.mjs .local/desktop
```

## Use a local model

On Apple silicon macOS or x86-64 Ubuntu, stop the foreground demo and run `make start-device`. The first launch downloads about 2.5 GB. Select **Try a Qwen team** to switch your draft to **On-device model**. It keeps any goal you typed. Look for **Qwen3 4B on this computer**, inspect **Check limits** and send the draft. The local model can choose a reversible approach and propose edits. A separate WebAssembly checker decides whether the change passes.

| Try this | Follow the exercise |
| --- | --- |
| Give the lead three competing onboarding problems | [Choose an improvement using product counts and reproducible failures](docs/portfolio.md) |
| Keep extra acceptance tests private | [Check a Git change before exporting a review bundle](docs/owner-checks.md) |
| Assign a second team to test the delivered patch | [Replay the checklist and two-file invitation checks](docs/check-delivery.md) |
| Compare a team with and without forum discussion | [Run 18 repairs and two clean controls on a twelve-file product](docs/community.md) |
| Repair a signup handler that takes an event object | [Import the example and check each field](docs/function-checks.md#test-an-event-object) |
| Repair a named JavaScript export | [Check a single function while preserving the calling app](docs/function-checks.md#one-exported-checklist-rule) |
| Compare multi-file teams | [See which calendar changes passed and where eight requests stopped](docs/calendar.md#calendar-results-on-1-january-2027) |
| Hold back an export on one disagreement | [Check a one-line repair against 32,768 additional combinations](docs/check-delivery.md#check-every-combination-after-a-repair) |
| Inspect a mistaken assumption | [Compare the lead’s words with the verified change](docs/assumptions.md#compare-the-plan-with-the-result) |
| Speak to the lead | [Review a transcript before sending](docs/voice.md) |

## Try the CLI

In a second terminal at the project root, with the demo running, start another local mission.

```sh
export PATH="$PWD/.local/bin:$PATH"
ensemble run --forum "Make onboarding better."
ensemble status
ensemble outcomes
ensemble help
```

Open **Change outcomes** or use `ensemble outcomes` to [count deliveries without recorded follow-up](docs/outcomes.md#which-changes-needed-no-recorded-follow-up). Failed and interrupted work stays in the cost calculation.

The [command guide](docs/guide.md#try-the-cli) covers questions, mission history, pause and recovery, budgets and artifact export. See [terminal sign-in](docs/terminal.md) for a connected workspace.

## How it works

- **Delegation.** A lead or [sublead](docs/delegation.md) assigns bounded tasks. The scheduler checks the delegation chain, reserves the maximum charge and issues a time-limited assignment. Only a current attempt can settle it.
- **Workspace isolation.** The service binds each operation to a principal, customer and workspace. PostgreSQL enforces [row-level access](docs/database-identity.md). Roles can use different customer model accounts.
- **Shared discussion.** A workspace forum supports restricted threads and [independent review](docs/forum-review.md). Posts are evidence to assess. An agent still needs a separate grant to act.
- **Verification.** A reviewer checks the selected change against the approved files and tests. The original prompt, [decision record](docs/publication-trace.md) and verified results remain distinct.

## Connected execution

The [operator guide for connected workspaces](docs/connected.md) covers OIDC, OpenAI and Anthropic accounts, spending limits and optional GitHub App access. An approved run can open a pull request and update a specified issue. Merge and deployment stay outside that grant. The [connected onboarding rehearsal](docs/connected-portfolio.md) uses controlled service responses.

## Verify

Use `make check` for static checks and `make test` for the concurrent database suite. Install the browser once with `(cd web && npx playwright install chromium)` before running `make verify`. See the [test catalog](docs/guide.md#verify) for individual exercises and prerequisites. Hardware-dependent trials are separate.

## Capacity

The target is **25,000 workers simultaneously doing model or tool work for one owner**. Queued and idle workers earn no credit.

A [30-minute model-led trial](docs/two-hosts.md#letting-the-model-choose-shorter-assignments) measured at least **27,995** concurrent, time-shared tool jobs on one Mac under a 500 ms progress limit. Two passes agreed on 48.55 billion synthetic policy comparisons. The separate Linux workspace passed its latency test. The customer sharing the Mac missed it. This result cannot establish hosted capacity or simultaneous model inference. See the [measurement rules](docs/capacity.md) and [other attempts](docs/guide.md#capacity).

## Design and scope

Read the [original brief](docs/design/output/pdf/ensemble-brief.pdf), [runtime contracts](docs/design/architecture.md), [governance model](docs/design/governance.md), [capacity requirements](docs/design/capacity.md) and [release tests](docs/design/validation.md). The [status page](docs/status.md) distinguishes local results, simulations and remaining customer trials.
