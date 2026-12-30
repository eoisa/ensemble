function startWorkspace(verified, accepted, taken, limit) {
  if (!verified && !accepted) return "review";
  if (taken > limit) return "wait";
  return "start";
}
