# Let an agent choose a read-only analysis

A lead can ask a separate worker to calculate something on the original project. For example, an onboarding team can compare how many people in two cohorts missed their first project within 24 hours. An administrator chooses the exact program, roles, input files and output fields. The mission owner enables specific grants before launch. The model chooses a key from that menu. It cannot provide a URL, script, command line, credential or file name.

This capability is for bounded numerical measurements. A returning agent still needs a builder and an independent checker for a change. The analysis cannot attest to a patch, grant membership, approve more spending or publish anything.

## Try it

Run from the root after the [local setup](../README.md). The first check uses real PostgreSQL and a real isolated WASI program. A local transport supplies four scripted model responses. No model or GitHub account is required.

```sh
make analysis
```

The exercise delegates from an OpenAI lead to an Anthropic analyst, executes the program, checks that the analyst and lead each receive the complete result and cites it in the final report. Other tests change the file contents, program, output, role and dispatch identity, pause a running worker, replace it, exhaust the three-attempt allowance and verify separation between customers.

On a [supported Mac](on-device.md), try two real Qwen3 missions in a temporary environment with synthetic data.

```sh
make pilot-analysis
```

The script registers the tool for one of two disposable workspaces. It checks the other workspace cannot select the same grant, and attempts a changed digest. Both must fail before model work. The first mission says “Make onboarding better.” The next asks for a cohort comparison before delegation. Each gets the same tool menu. Only the second requires the tool. A missing call in the broad mission is recorded.

| Local observation | Model calls | Tool calls | Approved model requests with the complete result | Protected checks |
| --- | ---: | ---: | ---: | --- |
| Broad goal | 16 | 0 | 0 | 78/84 → 84/84 |
| Explicit comparison | 15 | 1 | 8 | 78/84 → 84/84 |
| Same comparison launched from the browser in another workspace | 12 | 1 | 7 | 78/84 → 84/84 |

In the browser run the lead made the tool request. Three approved follow-up requests for the lead, three for a builder and one for an analyst included the exact returned counts. These are individual runs, with no conclusion about comparative performance. They used the synthetic Orbit source. Changes and GitHub effects stayed local. No uplift was measured.

A lead with a complete receipt can also [ask another team to repeat a calculation](independent-checks.md). Use `make pilot-repeat` for an on-device trial.

## Register a tool

The [example program](../examples/activation/main.go) reads only `events.csv`. Build it on a trusted machine and print the entry.

```sh
make .local/inference/activation.wasm
ensemble tools example .local/inference/activation.wasm
```

Review the code and independently confirm the SHA-256 of the deployed bytes. This command prints a policy object. It neither installs the program nor edits a configuration. Put the object in the intended workspace's `tools` array. For Kubernetes, use the worker mount path under `/run/ensemble/checks/` and a read-only `checkersClaim`. The API validates the policy and requires no access to the WASI file. Workers check the bytes at startup and again before every run.

A tool entry has two fields. `program` is an absolute worker-local path. `spec` contains the following public details.

| Field | Contract |
| --- | --- |
| `key` | Unique within the workspace. A lowercase letter followed by up to 31 lowercase letters, digits or underscores. |
| `purpose` | A single plain-text line of up to 160 UTF-8 bytes describing what is measured and its units. |
| `snapshot` and `source` | Exact source ID and SHA-256 of its full original files map as returned by `project.Snapshot.Hash()`. A changed file outside the selected subset also invalidates the grant. |
| `sha256` | SHA-256 of the approved WASI executable. Use the actual build's digest. |
| `roles` | One or more distinct callers from `lead`, `coordinator`, `analyst` and `researcher`. |
| `files` | One through eight distinct allowed paths in the source. |
| `fields` | One through sixteen distinct count names in program output order. Same naming rules as the key. |

Programs must be reviewed and supplied by the deployment operator. Workspace members, uploaded product code and model responses cannot install them. Treat output as potentially sensitive workspace evidence. A program approved for one role can produce evidence read by **other roles and configured providers**. Restrict its inputs and statistics accordingly. Model roles can also have normal read access to the original source. This capability limits what enters the guest. It does not redact the source for agents or turn sensitive input into anonymous data.

Use the [deployment change procedure](connected.md#change-an-existing-deployment). A catalog change updates the workspace policy digest. Never reuse an earlier approval for a different version. The complete configuration can list up to 32 entries per workspace. Keep enough model input space for the menu, results, objective and required evidence. Oversized mandatory context blocks dispatch.

## Choose a grant and inspect use

In the browser select **On-device model** or **Connected**. Pick a source, open **Analysis tools**, inspect the files and permissions and select up to four entries. Changing the source or execution mode clears the selection. Starting a connected mission requires a fresh administrator session, a budget and the configured model routes. The on-device option is for loopback demos. Service terminals have no authority to enable a tool.

For the local example with the tool already installed, set `ENSEMBLE_PROFILE` to an administrator of the workspace. Review the catalog before selecting the exact ID.

```sh
ensemble tools
ensemble run --device --team-only --change --tool "$REVIEWED_GRANT_ID" \
  "Use the activation tool to compare the onboarding cohorts before delegating. Improve the invitation flow and confirm behavior."
ensemble analysis "$MISSION"
ensemble ask "$MISSION" "Which models received the activation tool counts?"
```

* `GET /v1/tools` returns the administrator's catalog and grant IDs without executable paths.
* A mission submission can include `"tools":["<reviewed grant ID>"]`. Missing or empty means no grants. The ID commits to the complete public definition, interface version, memory, time and attempt limits. Deployment configuration separately binds the filesystem path. A post or agent cannot add a grant.
* A model may request `{"kind":"invoke","tool":"activation"}`. It must have an eligible role, read permission, sufficient depth remaining and an approved grant for this exact revision. A first independent forum observation must finish before these tools enter the model's menu. A second request on the same revision cannot create another child.
* The runtime appoints a distinct child, parks the requesting agent and issues a fresh lease. The child receives no delegation, forum, edit, model, verification or publication privileges. Revoking the grant chain, pausing or superseding the mission invalidates outstanding work. Local attempts reserve zero money and do not consume a model turn. Each attempt uses a worker slot. No active-worker credit is awarded for this tool.
* **Evidence → Tool permissions** shows which tools were used. The result links to the requesting attempt and the actual worker. **Inspect model requests** and `GET /v1/missions/{id}/analysis` show the current revision's approved requests grouped by model and role. Administrator and security access is required. Withheld revisions cannot be retrieved. Use `ensemble inputs ATTEMPT` for a single request.

A request counts only when the trusted adapter finds the complete structured result in the final request bytes. The dispatch transaction checks that the artifact, byte length and digest match the issued evidence. A failed transfer can still have an approved receipt. This is a lower bound on data repeated in other forms. A quote in a message, part of a finding or a copy in free text does not enter this count. The control plane makes no inference about the model's reasoning.

Migration 048 builds a workspace-scoped index of result IDs and attempt IDs from the existing immutable receipts. The lookup checks each matching record against the original evidence again. `make scale` exercises 35,000 synthetic dispatch records, including seven exact copies, one shortened copy and 34,992 unrelated records. The setup uses the same primary-key preference and groups of at most 32 approvals as worker starts. It checks read cost at 4,096 and 35,000 approvals. Both planner modes must then count seven exact copies with at most 128 additional table rows across the lookup and receipt tables. This bound excludes index entries and applies to this test distribution.

## Implement a different measurement

Use the `ensemble.counts.v1` contract.

1. Supply a reviewed WASI Preview 1 command, at most 32 MiB. The service uses a fresh wazero interpreter instance per attempt with a 64 MiB linear-memory limit and six-second context deadline. No host files, environment, arguments, sockets or model accounts are mounted into the guest.
2. Read one JSON object from standard input. Each property maps an approved path to the exact original UTF-8 file contents. The service uses Go's `encoding/json.Marshal` on the file map. The input digest covers those bytes, with no trailing newline. There is no brief, patch, message board, test key or chat transcript on stdin.
3. Return a JSON array on standard output and exit successfully. Use one integer from 0 to 1,000,000,000 per named field, in order, within 1,024 bytes. Overflow, strings, nulls, missing fields, extra data or a failed program reject the result. Guest errors do not become model instructions. The host supplies the names and renders the counts.
4. Test the program independently on representative and boundary inputs. A receipt authenticates the selected program and the input within the trusted-worker model. It does not prove that the calculation or the business interpretation is correct.

The activation example returns `[600,210,6500,400,260,3500]`. Of 600 direct signups, 210 missed a first project and 65% activated. Of 400 signups by invitation, 260 missed it and 35% activated. The 30 percentage point difference warrants investigation. The software change still needs a separate behavioral test and a live experiment before making a claim about activation.
