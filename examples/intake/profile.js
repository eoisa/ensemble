function profileReady(verified, title, age) {
  if (!verified || !title) return false;
  return age >= 18;
}
