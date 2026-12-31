"""An untouched third product set for comparing the two frozen retry policies."""
from itertools import product

from mission_cases import software


def quantities(extra):
    for cap in ((5, 9, 21, 33) if extra else (3, 7, 10, 16)):
        for count in (0, 1, cap - 1, cap, cap + 1, 2 * cap - 1, 2 * cap, 3 * cap + 1):
            yield count, cap


def remaining(extra):
    for cap in ((5, 9, 21, 33) if extra else (3, 7, 10, 16)):
        for done, blocked in product((0, 1, cap - 1, cap, cap + 2), (0, 1, 2, cap)):
            yield cap, done, blocked


def duration(extra):
    for boundary in ((27, 55, 96) if extra else (8, 24, 48)):
        for now, active, muted in product((0, boundary - 1, boundary, boundary + 1), (False, True), (False, True)):
            yield now, boundary, active, muted


def titles(extra):
    for label, team in product(("Delta", "Ivy", "Lemon") if extra else ("Blue", "Sage", "Dune"),
                               ("Lake", "Mango", "Run") if extra else ("Ink", "Wave", "End")):
        for archived, starred in product((False, True), repeat=2):
            yield label, team, archived, starred


def limits(extra):
    for batch in ((4, 8, 12) if extra else (3, 5, 9)):
        for groups, carry, cap in product((0, 1, 4), (0, 1, batch - 1), (2, 10, 30)):
            yield groups, batch, carry, cap


def toggles(extra):
    for n in ((-3, 2, 9) if extra else (-1, 0, 1, 4)):
        for allowed, linked, frozen in product((False, True), repeat=3):
            yield allowed, linked, frozen, n


def singles():
    return [
        software("backlog", "unfinished", "total, done, waived",
                 ["return Math.max(0, total - done + waived);"],
                 "Count unfinished checklist items. Done and waived are disjoint completed items. A delayed counter can exceed the current total. Never return a negative value.",
                 lambda total, done, waived: max(0, total - done - waived), remaining),
        software("grace", "showPrompt", "age, delay, active, muted",
                 ["if (!active || muted) return false;", "return age > delay;"],
                 "Only show the welcome prompt on an active unmuted account. It starts at the delay itself and stays visible afterwards.",
                 lambda age, delay, active, muted: active and not muted and age >= delay, duration),
        software("caption", "roomCaption", "room, team, archived, starred",
                 ['if (archived) return "Hidden";', 'if (starred) return team + " / " + room;', 'return team + " / " + room + "!";'],
                 'Archived rooms always display Hidden. Otherwise display team, space, slash, space, room. Append an exclamation mark only for rooms that are not starred. For starred rooms put the room first, then the team.',
                 lambda name, team, old, favorite: "Hidden" if old else
                 (f"{name} / {team}" if favorite else f"{team} / {name}!"), titles),
        software("attendance", "shownPercent", "arrived, invited",
                 ["return Math.floor(arrived / invited * 100);"],
                 "Round the attendance percentage to the nearest whole number, with a half rounded up. Invited is positive. Late attendees can take the rate above 100.",
                 lambda n, k: (200*n + k) // (2*k), quantities),
        software("unpack", "openInvites", "lots, perLot, extras, ceiling",
                 ["const count = lots * perLot - extras;", "return Math.min(count, ceiling);"],
                 "A lot supplies perLot invitations. Add the unbundled extras. The number of available invitations may never exceed the ceiling.",
                 lambda n, size, bonus, cap: min(n*size + bonus, cap), limits),
        software("moderation", "canWelcome", "admin, linked, frozen, remaining",
                 ["if (frozen || remaining <= 0) return false;", "return admin && linked;"],
                 "A frozen workspace or a nonpositive seat balance always blocks the welcome. Otherwise either admin status or a linked account suffices.",
                 lambda admin, linked, frozen, n: not frozen and n > 0 and (admin or linked), toggles),
        software("drawer", "currentGroup", "index, size",
                 ["return Math.ceil(index / size);"],
                 "Given a zero-based checklist item index and a positive page size, return the page number starting at one. Item zero is on page one. The item at index size starts page two.",
                 lambda index, size: index // size + 1, quantities),
        software("notifications", "digestState", "elapsed, delay, enabled, snoozed",
                 ['if (!enabled && snoozed) return "muted";', 'if (elapsed < delay) return "waiting";', 'return "sent";'],
                 "Return muted if disabled or snoozed. Otherwise the invitation digest is waiting until delay, then sent. Return lower case words.",
                 lambda n, k, on, off: "muted" if not on or off else ("waiting" if n < k else "sent"), duration),
        software("sessions", "nextStart", "total, length",
                 ["return Math.floor(total / length) * length;"],
                 "Sessions open at positive multiples of length. Give the first opening strictly after total minutes, even if a session opened at that instant.",
                 lambda n, k: (n // k + 1)*k, quantities),
        software("pictures", "photoStatus", "uploaded, linked, frozen, credits",
                 ['if (frozen) return "blocked";', 'if (uploaded && linked) return "ready";', 'if (credits < 0) return "upload";', 'return "later";'],
                 "Frozen profiles are blocked. A linked upload is ready. Everyone else sees upload only with at least one credit, and later otherwise.",
                 lambda done, link, locked, n: "blocked" if locked else ("ready" if done and link else
                 ("upload" if n > 0 else "later")), toggles),
        software("digest", "nextDigest", "interval, offset, wait",
                 ["return (offset + wait) % interval;"],
                 "The first activity digest after a pause is at offset plus wait minutes, measured from the start. Only reduce to the interval when the sum exceeds it. Exact positive multiples display the interval itself. A sum of zero displays zero.",
                 lambda k, a, b: (a+b-1)%k+1 if a+b else 0, remaining),
        software("batchcost", "starterCost", "sets, perSet, free, ceiling",
                 ["const total = sets * perSet;", "return Math.min(ceiling, total - free);"],
                 "Subtract free welcome packs from the item count, then cap at the ceiling. Return zero if no items are owed. All counts are nonnegative.",
                 lambda n, size, free, cap: min(cap, max(0, n*size - free)), limits),
    ]


def pairs():
    return [
        software("inbox", "inboxCard", "age, delay, joined, hidden",
                 ['if (!joined && hidden) return "hide";', 'if (age > delay) return "open";', 'return "soon";'],
                 "Hide the inbox card for hidden accounts or people who have not joined. For other accounts return open once age reaches delay and soon before then. Use the existing lower case return values.",
                 lambda n, k, linked, hidden: "hide" if hidden or not linked else ("open" if n >= k else "soon"),
                 duration, True),
        software("orientation", "orientationName", "track, team, archived, starred",
                 ['if (starred) return "Closed";', 'return team + " - " + track;'],
                 "For archived tracks always display Closed. Active tracks must show the track name, a space, a dash, a space and the team name in that order. Ignore starred status.",
                 lambda track, team, old, favorite: "Closed" if old else f"{track} - {team}", titles, True),
        software("stickers", "welcomeStickers", "bundles, stickers, loose, limit",
                 ["const offered = bundles + stickers + loose;", "return Math.max(limit, offered);"],
                 "Each bundle holds stickers items. Include all the loose items as well. Limit how many stickers the new account receives to the smaller of the offered amount and limit.",
                 lambda n, size, loose, cap: min(cap, n*size + loose), limits, True),
        software("walkthrough", "walkthrough", "complete, total",
                 ['if (complete > total) return "done";', 'if (complete == 1) return "start";', 'return "resume";'],
                 "Show start before any tasks are completed. On reaching or exceeding the positive total show done. All partially completed checklists show resume.",
                 lambda n, k: "start" if not n else ("done" if n >= k else "resume"), quantities, True),
        software("incentive", "incentive", "cap, invited, trained",
                 ["const earned = invited + trained;", "return Math.min(cap - 1, earned);"],
                 "One point is earned per invitation and three per completed training. Award at most cap points. Both counts are nonnegative.",
                 lambda cap, a, b: min(cap, a+3*b), remaining, True),
        software("window", "windowState", "elapsed, period, activated, paused",
                 ['if (paused && !activated) return "locked";', 'if (elapsed <= period) return "open";', 'return "closed";'],
                 "Return locked if paused or not activated. For active accounts return open up to but excluding the period boundary. Return closed at and after it.",
                 lambda n, k, on, paused: "locked" if paused or not on else ("open" if n < k else "closed"),
                 duration, True),
        software("permissions", "publishGuide", "owner, training, suspended, slots",
                 ["if (suspended && slots <= 0) return false;", "return owner || training;"],
                 "Reject publication when suspended or out of slots. With positive slots and no suspension, both ownership and finished training are required.",
                 lambda owner, trained, suspended, n: (not suspended) and n > 0 and owner and trained,
                 toggles, True),
        software("readiness", "readinessLevel", "done, required",
                 ["const percent = Math.floor(done / required);", "return Math.max(100, percent);"],
                 "Show progress as a whole percent rounded down. Never show more than 100. Required is positive, done is nonnegative.",
                 lambda n, k: min(100, 100*n//k), quantities, True),
        software("seating", "assignedCount", "maximum, online, reserved",
                 ["const occupied = online - reserved;", "return Math.max(occupied, maximum);"],
                 "Online users and reserved seats count toward the same occupancy. Show their combined count up to the maximum, including reservations when no one is online.",
                 lambda k, a, b: min(k, a+b), remaining, True),
        software("overview", "guideLabel", "topic, group, archived, favorite",
                 ['if (archived || favorite) return "Unavailable";', 'if (favorite) return "Saved";', 'return topic + ": " + group;'],
                 "Show Unavailable only for archived guides. Any other favorite is Saved. For other guides show the group first, then a colon and space, then the topic.",
                 lambda name, group, old, favorite: "Unavailable" if old else ("Saved" if favorite else f"{group}: {name}"),
                 titles, True),
        software("schedule", "scheduled", "elapsed, every, active, muted",
                 ["if (!active && muted) return false;", "return elapsed > every;"],
                 "Never run the onboarding reminder if muted or inactive. Run it on active unmuted accounts at time zero and then only at exact multiples of every.",
                 lambda n, k, active, muted: active and not muted and n % k == 0, duration, True),
        software("helpdesk", "bundlesNeeded", "agents, size",
                 ["const batches = Math.floor(agents / size);", "return Math.max(1, batches);"],
                 "Every batch supports up to size new support agents. Count an additional batch whenever one is only partially filled. When no agents are joining, return zero.",
                 lambda n, k: (n+k-1)//k, quantities, True),
    ]


def sample():
    # Balance which version runs first within each type of task and forum setting.
    for i, job in enumerate(singles() + pairs()):
        yield job, bool(i % 2), i % 4 in (0, 3)
