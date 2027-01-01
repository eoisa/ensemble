# Sign in from a terminal

Use one browser session and its linked CLI on the same computer. A terminal starts with read access. Its lifetime is at most an hour. It has no refresh token.

## Connect

Run the CLI as your own user. Use a trusted checkout and the trusted origin of your deployment. Review the tenant, workspace and account under **Workspace → Your terminals → Connection settings**. The account ID is the member ID used by Ensemble. Set the values in your terminal, substituting your settings.

```sh
export PATH="$PWD/.local/bin:$PATH"
unset ENSEMBLE_TOKEN
export ENSEMBLE_ORIGIN='https://ensemble.example.org'
export ENSEMBLE_SPACE='product'
export ENSEMBLE_PROFILE='customer/alex'
ensemble login
```

1. The CLI starts a callback listener on a randomly assigned IPv4 loopback port and opens your system browser. If it cannot launch the browser, open the printed address on the same machine. The CLI waits five minutes.
2. Sign in if prompted and review the account and requested rights. Enter the eight characters from the terminal you just started. Never use a pairing request or code sent by someone else. The comparison string helps identify the login. It grants no access by itself.
3. Choose **Allow terminal access**. If the browser requires a fresh identity, confirm and then submit the request again. Check the terminal for the expiry time before assuming sign-in succeeded.
4. Try `ensemble status`, `ensemble watch MISSION_ID` and `ensemble decisions MISSION_ID`. Use `ensemble open MISSION_ID` to review decisions in the protected console. The browser independently checks its signed-in account.

Use `ensemble logout` to revoke the connection and remove the saved credential. If the server cannot be reached, logout removes the local credential and warns that remote revocation is unconfirmed. Always check **Workspace → Your terminals** after a lost response or unexpected request. The **Revoke terminal** control ends a pending or active connection. Signing out of the approving browser session, confirming a new identity for that session, suspending the account or changing the workspace deployment terminates linked access too. Closing a tab alone keeps a session alive.

To request more access, log out and run `ensemble login --control`. Review the expanded rights in the new browser confirmation. After any expiry or revocation, use `ensemble logout` to clear the old credential before signing in again. Service accounts continue to use an independently configured `ENSEMBLE_TOKEN`. Local demo identities in `.local` remain available without this workflow when `ENSEMBLE_SPACE` is unset. Anyone who can reach the demo can choose a synthetic identity.

## Authority

A terminal operates under the member's current account and workflow permissions. The server applies these additional restrictions to requests made with a terminal credential, including hand-written clients.

| Connection | Actions |
| --- | --- |
| Read only | Read accessible missions, decisions, activity, forum pages, audit records, task inputs and exports. Admins and security reviewers can [inspect authorized incident records](incident-trace.md#inspect-a-case-from-the-terminal). Access to restricted conversations still requires the appropriate membership or audited oversight procedure. |
| Read and control | Also ask questions, open discussions, post messages for people, pause or stop authorized missions, and start, revise or resume deterministic local work. An owner may [supply a missing detail](questions.md#supply-a-missing-detail) on such a mission. |
| Browser required | Start a connected mission or protected evaluation, authorize publication, steer or resume paid work, change limits, grant access, upload sources, promote posts, approve releases, resolve incidents, reconcile charges and approve further clients. |

Administrators can [inspect a restricted thread’s readers](thread-access.md#from-a-linked-terminal) and [review earlier privileged access](thread-access.md#who-used-elevated-access) from either terminal scope. The service records the review in the private audit log.

Workspace administrators can [inspect model accounts and compare a local statement](statements.md) using either terminal scope. The statement remains local.

Terminal credentials cannot authorize new model exposure for a forum post or sign into the browser. Review the [server allowlist](../internal/httpapi/terminal.go) and [command checks](../internal/httpapi/server.go). Identity, access scope, reservation and freshness checks still run inside the business transaction.

For an owner choice before dispatch, use `ensemble run --wait-for-input "Review one path. Ask me which one."`. Read the current revision and generation with `ensemble status` and [supply a missing detail](questions.md#supply-a-missing-detail) from an authorized session. The switch leaves terminal grants unchanged.

For a separate report from a completed on-device mission, use [`ensemble investigate MISSION --device "Question"`](questions.md#ask-for-a-new-investigation) from an authorized local CLI. For a lookup that makes no new model calls, use `ensemble ask`.

## Trust boundaries and testing

* The console uses its ordinary [OpenID Connect sign-in](connected.md#browser-sign-in). When sign-in is required, the callback state binds the public terminal request to the original workspace and member. The identity provider receives its own challenge. No terminal verifier or credential goes to the identity provider.
* The separate terminal pairing is an application-specific exchange inspired by the [native application loopback guidance](https://www.rfc-editor.org/rfc/rfc8252.html#section-7.3), [S256 proof key method](https://www.rfc-editor.org/rfc/rfc7636.html#section-4.2) and [OAuth security best practices](https://www.rfc-editor.org/rfc/rfc9700.html#section-2.1). It does not expose a general OAuth authorization server. The CLI generates a verifier and state. The browser gets the challenge and public comparison context. Approval fixes the service origin, tenant, workspace, user, access level, state, port and challenge.
* A fresh browser can issue a single-use code for 60 seconds. At most eight pending or active terminals may be associated with an account in the workspace. The approval redirects only to `http://127.0.0.1:PORT/ensemble/return`. The listener checks the literal host, path, state and unique query fields and then closes. The code can appear in browser history. The code alone cannot complete an exchange. The terminal must present the original verifier directly to the configured API. No redirect is followed during exchange.
* Only digests of the request, code and terminal credential reach the [database](../internal/core/migrations/021_terminal.sql). They are scoped to a single workspace. Each request also requires an active issuing session. The audit records approval, redemption and revocation without including those digests. Keep request bodies, authorization headers and cookies out of infrastructure logs. Rate-limit authentication endpoints at the deployment boundary.
* The CLI uses [go-keyring](https://pkg.go.dev/github.com/zalando/go-keyring) for operating-system storage. macOS Keychain and Linux Secret Service are supported by the launcher. Store access is indexed separately by origin, tenant, workspace and member. A locked or unavailable service prevents sign-in. There is no plaintext fallback. Use a trusted desktop. A bearer credential can be reused by an attacker who can read the user's private store before expiry or revocation.
* `make test` runs the real database and a signed test identity provider across service instances. It includes a 16-way exchange race, wrong user and verifier, changed privileges, exact expiration, stale session, cross-customer isolation and revocation. `make e2e` pairs the CLI with a real browser on loopback and checks both forms of logout. The test binary uses an in-memory credential store. OS prompts and a customer's actual identity provider still need deployment validation.
