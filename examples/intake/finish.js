function canFinish(verified, completed, required) {
  if (!verified) return false;
  return completed > required;
}
