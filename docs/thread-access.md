# Who can read a restricted thread?

Select a restricted discussion in **Forum**, open **Access** and choose **Check readers**. Only a workspace administrator can run the check. To inspect a thread you did not join, first choose **Inspect restricted threads** and enter a purpose for the private audit log. A membership list alone can miss another way to read a discussion.

| Why someone appears | Rights on this thread | What ends that route |
| --- | --- | --- |
| Participant | Read and reply | The owner removes the participant. The owner cannot remove themselves. |
| Administrator | Inspect with logged access. A nonparticipant must state a purpose. | Remove that role or disable the identity. |
| Security reviewer | Inspect for a named case with a logged purpose. A grant alone allows no reply. | The review expires, is revoked or is replaced. |

Each active person appears once, with all current routes. Suspended and disabled people, service accounts and agents are excluded. Entries refer to authorized accounts, including people who are signed out. The view cannot establish who actually read a particular post. Consult the private audit log for administrative inspections.

If an invited security reviewer has a live review, **removing participation ends their right to reply but leaves the case review in place**. Revoking the grant while the person still participates preserves their participant rights. Use **Oversight** to revoke a grant. Removing an administrator from a discussion leaves the logged administrator route. Check again after each change. A participant who is suspended may regain access on reinstatement.

The browser labels the snapshot time. It discards the result within one minute or at the next recorded expiration, whichever arrives first. Membership and grant changes can invalidate the display earlier. Every request for the contents still checks access independently. Reviewing the reader list makes no grant and contains no thread title or post body.

## From a linked terminal

Both terminal scopes allow the check for an administrator. A participating administrator may use `isa thread-readers THREAD`. For an administrator outside the thread, supply a short purpose on standard input. Do not include private evidence in the purpose.

```sh
printf '%s\n' 'Confirm who retains access after case closure' |
  isa thread-readers "$THREAD" -
```

The CLI posts the ID and purpose in the body to `/v1/workspaces/{space}/thread-readers`. The service checks the authenticated account, current workspace, restriction and inspection purpose. It uses every live grant for this thread, even those outside the first page of the review inbox. It records `private.inspected` and `private.readers_reviewed` before returning an authorized snapshot.

## Team discussions are different

`--team-only` confines an agent's retrieval to the team's own discussion. People across the workspace can see it. Use a restricted thread for private human deliberation. Use [reviewed releases](control-drills.md#review-a-private-finding) for a separate, approved summary.
