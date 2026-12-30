function currentInvitation(ageMinutes, invited) {
  if (!invited) return false;
  return ageMinutes <= 30;
}
