function setupStatus(completed, required) {
  if (required <= 0) return "invalid";
  if (completed < 0 || completed > required) return "invalid";
  if (completed <= required) return "continue";
  return "ready";
}
