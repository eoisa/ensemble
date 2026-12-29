// The destination is derived from a verified invitation, never a redirect URL.
function enterWorkspace(user, invite, returnedFromSignIn) {
  if (!invite) return user.defaultWorkspace;
  if (invite.state !== "valid" || invite.email !== user.email ||
      !user.memberships.includes(invite.workspace)) return "denied";
  if (returnedFromSignIn) return user.defaultWorkspace;
  return invite.workspace;
}
