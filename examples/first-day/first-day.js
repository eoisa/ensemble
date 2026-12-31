// The build inserts the six exact, reviewed function bodies before this file.
// Only the two inputs below choose which fixed functions are called.
const get = (id) => document.getElementById(id);
const labels = {
  workspace: ["room", "Welcome to Polaris", "The invited workspace opened."],
  home: ["home", "Your home", "Choose a workspace to continue."],
  denied: ["stop", "Access denied", "Membership and consent are required."],
  invalid: [
    "stop",
    "Check your progress",
    "The recorded step counts are invalid.",
  ],
  continue: [
    "stepsIcon",
    "Continue setup",
    "The setup checklist is still open.",
  ],
  ready: ["room", "Workspace ready", "The setup checklist is complete."],
};
const visits = {
  expiry: [30, true, true, true],
  valid: [14, true, true, true],
  consent: [10, true, true, false],
  membership: [10, true, false, true],
  none: [0, false, true, true],
};
const progress = { done: [3, 3], short: [2, 3], over: [4, 3], zero: [0, 0] };
let invitation = true;

function paint(id, value, expected) {
  const panel = get(id);
  const [icon, title, description] = labels[value];
  panel.querySelector("use").setAttribute("href", "#" + icon);
  panel.querySelector("h3").textContent = title;
  panel.querySelector("p").textContent = description;
  panel.dataset.result = value;
  panel.dataset.passes = String(value === expected);
  const verdict = panel.querySelector(".verdict");
  verdict.textContent =
    value === expected ? "✓  Matches the brief" : "×  Unexpected outcome";
}

function evaluateVisit() {
  const age = get("age").valueAsNumber;
  const invited = get("invited").checked,
    member = get("member").checked,
    consent = get("consent").checked;
  get("minutes").textContent = age + " min";
  get("age").setAttribute("aria-valuetext", age + " minutes");
  get("age").disabled = !invited;
  const args = [age, invited, member, consent];
  const expected =
    !member || !consent ? "denied" : invited && age < 30 ? "workspace" : "home";
  const rule =
    expected === "denied"
      ? "The visitor needs both membership and consent, even with a fresh invitation."
      : !invited
        ? "A member without an invitation goes home."
        : age === 30
          ? "An invitation expires exactly at 30 minutes. This member should go home."
          : age > 30
            ? "The invitation has expired. This member should go home."
            : "The member has consented and the invitation is still valid. Open the invited workspace.";
  return [
    original.destination(...args),
    proposed.destination(...args),
    expected,
    rule,
  ];
}

function evaluateSteps() {
  const completed = get("completed").valueAsNumber,
    required = get("required").valueAsNumber;
  get("completedCount").textContent = completed;
  get("requiredCount").textContent = required;
  const expected =
    required === 0 || completed > required
      ? "invalid"
      : completed === required
        ? "ready"
        : "continue";
  const rule =
    expected === "invalid"
      ? "The number required must be positive. Completed steps cannot exceed it."
      : expected === "ready"
        ? "The last required step is complete. The member should reach a ready workspace."
        : "There are steps left to finish. Keep the checklist open.";
  return [
    original.setupStatus(completed, required),
    proposed.setupStatus(completed, required),
    expected,
    rule,
  ];
}

function show() {
  const [a, b, expected, rule] = invitation ? evaluateVisit() : evaluateSteps();
  paint("original", a, expected);
  paint("proposed", b, expected);
  get("headline").textContent =
    a === b
      ? "Both versions agree"
      : b === expected
        ? "The fix changes this visit"
        : "The proposal misses this case";
  get("rule").textContent = rule;
  get("summary").textContent =
    "Original outcome is " +
    a +
    ". Proposed outcome is " +
    b +
    ". Expected " +
    expected +
    ".";
}

function preset() {
  if (invitation) {
    const [age, invited, member, consent] = visits[get("scenario").value];
    get("age").value = age;
    get("invited").checked = invited;
    get("member").checked = member;
    get("consent").checked = consent;
  } else {
    const [complete, required] = progress[get("preset").value];
    get("completed").value = complete;
    get("required").value = required;
  }
  show();
}
function select(isInvitation) {
  invitation = isInvitation;
  get("invitation").hidden = !invitation;
  get("setup").hidden = invitation;
  get("invites").setAttribute("aria-pressed", String(invitation));
  get("steps").setAttribute("aria-pressed", String(!invitation));
  get("commit").textContent =
    get("heads").dataset[invitation ? "invites" : "steps"];
  get("evidence").textContent = invitation
    ? "Original checks 23/48 → 48/48 · Additional checks 24/48 → 48/48 · Owner checks 10/18 → 18/18"
    : "Original checks 46/54 → 54/54 · Additional checks 36/48 → 48/48 · Owner checks 10/12 → 12/12";
  for (const [id, build] of [
    ["beforeCode", original],
    ["afterCode", proposed],
  ]) {
    const files = invitation
      ? [build.destination, build.currentInvitation]
      : [build.setupStatus];
    get(id).textContent = files.map((f) => f.toString()).join("\n\n");
  }
  show();
}
for (const key of ["scenario", "preset"])
  get(key).addEventListener("change", preset);
for (const key of [
  "invited",
  "member",
  "consent",
  "age",
  "completed",
  "required",
]) {
  get(key).addEventListener("input", () => {
    get(invitation ? "scenario" : "preset").value = "custom";
    show();
  });
}
get("reset").addEventListener("click", () => {
  get(invitation ? "scenario" : "preset").selectedIndex = 0;
  preset();
});
get("invites").addEventListener("click", () => select(true));
get("steps").addEventListener("click", () => select(false));
select(true);
