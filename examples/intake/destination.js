function destination(ageMinutes, invited, member, consent) {
  if (!member && !consent) return "denied";
  if (currentInvitation(ageMinutes, invited)) return "workspace";
  return "home";
}
