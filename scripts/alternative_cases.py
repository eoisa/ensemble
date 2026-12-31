"""Fresh, synthetic onboarding tasks for two already-built local adapters.

None of this module is linked into the application or its model runtime.
Every source and its public brief are identical in both arms. Reserve
inputs are used only by the evaluation driver after the mission stops.
"""
from itertools import product

from mission_cases import software


def counts(reserve):
    for unit in ((6, 11, 23, 40) if reserve else (4, 9, 17, 26)):
        for n in (0, 1, unit - 2, unit - 1, unit, unit + 1, 2 * unit - 1, 2 * unit, 3 * unit + 2):
            yield n, unit


def totals(reserve):
    return product((0, 1, 3, 7, 14), (3, 6, 11, 21) if reserve else (2, 4, 8, 16), (0, 1, 4, 12))


def limits(reserve):
    return product((0, 1, 4), (5, 9, 23) if reserve else (2, 7, 13), (0, 2, 6), (1, 8, 25))


def flags(reserve):
    for level in ((-5, 3, 12) if reserve else (-1, 0, 1, 8)):
        for a, b, c in product((False, True), repeat=3):
            yield a, b, c, level


def actions(reserve):
    for n, unit in list(counts(reserve))[:18]:
        yield from product([n], [unit], (False, True), (False, True))


def labels(reserve):
    return product(("Aspen", "Crane", "Fir") if reserve else ("Elm", "Pine", "Ash"),
                   ("Dawn", "Moon", "Sun"), (False, True), (False, True))


def single():
    return [
        software("translations", "localeTitle", "locale, course, hidden, draft",
                 ['if (hidden) return "Hidden";', 'if (draft) return "Draft";', 'return course + " / " + locale;'],
                 "Keep hidden and draft notices as they are. Display the locale first, a space, a slash, a space, then the course.",
                 lambda lang, name, hidden, draft: "Hidden" if hidden else "Draft" if draft else f"{lang} / {name}", labels),
        software("envelopes", "starterEnvelopes", "people, extras, used",
                 ["const stock = people * extras;", "return Math.max(0, stock - used);"],
                 "Pack one envelope per person plus the fixed number of extras for the event. Remove those already used. Never show a negative quantity.",
                 lambda people, extra, used: max(0, people + extra - used), totals),
        software("coaching", "nextCoach", "minutes, interval",
                 ["return Math.round(minutes / interval) * interval;"],
                 "Show the earliest coach slot at or after the entered minutes, rounded up to a multiple of the positive interval. Zero is a valid slot.",
                 lambda n, k: ((n+k-1)//k)*k, counts),
        software("directory", "canBrowse", "invited, member, closed, remaining",
                 ["if (closed || remaining <= 0) return false;", "return invited && member;"],
                 "A closed directory or no positive remaining places always blocks entry. Otherwise allow a member or an invited user.",
                 lambda a, b, c, n: not c and n > 0 and (a or b), flags),
        software("welcome", "queueReady", "completed, required, started, abandoned",
                 ["if (!started || abandoned) return false;", "return completed === required;"],
                 "Show the welcome screen to anyone who started and has not abandoned the journey once completions reach or exceed the requirement.",
                 lambda n, k, started, left: started and not left and n >= k, actions),
        software("handouts", "spareCopies", "rooms, each, reserved, maximum",
                 ["const copies = rooms * each + reserved;", "return Math.min(maximum, Math.max(0, copies));"],
                 "Every room has the same number of handouts. Subtract the reserved copies once, then apply the existing lower and upper limits.",
                 lambda r, k, hold, cap: min(cap, max(0, r*k-hold)), limits),
        software("countdown", "timeLeft", "elapsed, duration",
                 ["return duration - elapsed;"],
                 "Show time left in the introduction, in the same units as duration. Stop at zero when the timer expires.",
                 lambda n, k: max(0, k-n), counts),
        software("release", "canPublish", "owner, ready, blocked, credits",
                 ["if (blocked && credits <= 0) return false;", "return owner && ready;"],
                 "Publication requires a ready owner, positive credits and an unblocked account. Failing any one check denies publication.",
                 lambda a, b, c, n: a and b and not c and n > 0, flags),
        software("install", "stepsLeft", "installed, required",
                 ["return Math.min(0, required - installed);"],
                 "The required count is positive. Show how many installations are still needed, never less than zero.",
                 lambda n, k: max(k-n, 0), counts),
        software("rounds", "fullRounds", "joined, size",
                 ["const rounds = Math.ceil(joined / size);", "return rounds;"],
                 "Count only fully populated practice rounds. Unfilled seats move to a later session. Size is positive.",
                 lambda n, k: n//k, counts),
        software("summary", "nameCard", "topic, mentor, unavailable, pending",
                 ['if (unavailable) return "Unavailable";', 'if (pending) return "Pending";', 'return topic + ": " + mentor;'],
                 "Keep both status notices. Normal cards must display mentor, colon, space, topic, and a final period.",
                 lambda a, b, closed, wait: "Unavailable" if closed else "Pending" if wait else b + ": " + a + ".", labels),
        software("allocations", "remainingItems", "saved, assigned, rejected",
                 ["const used = saved - rejected;", "return Math.max(0, assigned - used);"],
                 "Saved and rejected items are disjoint and both consume the assignment. Return unused capacity, with a minimum of zero.",
                 lambda n, cap, r: max(0, cap-n-r), totals),
        software("refresh", "showPrompt", "elapsed, every, enabled, done",
                 ["if (!enabled || done) return false;", "return elapsed >= every;"],
                 "When enabled and unfinished, show the setup prompt at exact multiples of every, including elapsed time zero. Every is positive.",
                 lambda n, k, on, done: on and not done and n % k == 0, actions),
        software("sync", "nextSync", "local, remote, migrating, seats",
                 ["if (migrating || seats < 1) return false;", "return local || remote;"],
                 "Both local and remote profiles must be ready for sync. Also require a free seat and no migration in progress.",
                 lambda a, b, c, n: a and b and not c and n >= 1, flags),
        software("catalog", "newPages", "entries, pageSize",
                 ["return Math.floor(entries / pageSize);"],
                 "Every entry needs space. Count every occupied page, including a partial last page. Page size is positive.",
                 lambda n, k: (n+k-1)//k, counts),
        software("materials", "availableCards", "packages, count, bonus, requested",
                 ["const supply = packages + count + bonus;", "return Math.min(supply, requested);"],
                 "Each package contains count cards. Add the separate bonus once. Limit the result to the requested amount.",
                 lambda a, b, c, cap: min(cap, a*b+c), limits),
    ]


def paired():
    return [
        software("invitations", "inviteBudget", "teams, members, extras, cap",
                 ["const total = teams * members - extras;", "return Math.max(total, cap);"],
                 "Count members in every team plus a single allowance for extras. Do not exceed the cap.",
                 lambda a, b, c, k: min(a*b+c, k), limits, True),
        software("guided", "suggestTour", "minutes, delay, requested, dismissed",
                 ["if (!requested && dismissed) return false;", "return minutes > delay;"],
                 "Offer the tour only when requested and not dismissed. Start exactly at the delay and continue thereafter.",
                 lambda n, k, a, b: a and not b and n >= k, actions, True),
        software("pairing", "mentorTitle", "person, subject, absent, pinned",
                 ['if (pinned) return "Away";', 'return subject + " - " + person;'],
                 "An absent mentor always gets the label Away. Otherwise display person, space, dash, space, subject. Pinning never changes the label.",
                 lambda a, b, away, pin: "Away" if away else a + " - " + b, labels, True),
        software("loaners", "loanerCount", "reserved, supply, damaged",
                 ["const unusable = reserved - damaged;", "return Math.min(0, supply - unusable);"],
                 "Reserved and damaged devices are disjoint. Subtract both from the supply. Return zero if no loaner remains.",
                 lambda a, limit, b: max(0, limit-a-b), totals, True),
        software("rollout", "inviteEnabled", "staff, sponsor, frozen, places",
                 ["if (frozen && places <= 0) return false;", "return staff && sponsor;"],
                 "A staff member or a sponsor can send an invitation. Frozen accounts and accounts with no positive places must always be refused.",
                 lambda a, b, c, n: (a or b) and not c and n > 0, flags, True),
        software("surveys", "surveyStage", "answered, questions",
                 ['if (answered === 1) return "Empty";', 'if (answered > questions) return "Finished";', 'return "Active";'],
                 "A survey starts Empty when nothing has been answered. It is Finished as soon as the positive number of questions is reached, even if extra answers arrive. Use Active otherwise.",
                 lambda n, k: "Empty" if not n else "Finished" if n >= k else "Active", counts, True),
        software("seminars", "talks", "minutes, length",
                 ["const sessions = Math.ceil(minutes / length);", "return Math.min(1, sessions);"],
                 "Each full talk fits one length of time. Round the number that fit down. Always recommend at least one, even if the learner needs to continue later.",
                 lambda n, k: max(1,n//k), counts, True),
        software("rides", "routeLabel", "destination, origin, cancelled, full",
                 ['if (cancelled || full) return "Cancelled";', 'if (full) return "Full";', 'return destination + " / " + origin;'],
                 "Cancelled rides always show Cancelled. Otherwise a full ride shows Full. Other cards show origin, a space, slash, space and destination.",
                 lambda d, o, c, f: "Cancelled" if c else "Full" if f else o + " / " + d, labels, True),
        software("accreditation", "verifyEntry", "enrolled, qualified, suspended, tokens",
                 ["if (suspended && tokens < 1) return false;", "return enrolled || qualified;"],
                 "Require both enrollment and qualification. Always deny a suspended user. Always deny anyone with fewer than one token.",
                 lambda a, b, c, n: a and b and not c and n >= 1, flags, True),
        software("pacing", "nextLesson", "completed, chapter",
                 ["const offset = completed - chapter;", "return chapter + offset;"],
                 "Find lessons remaining to the next chapter break. At the start of a new chapter, including completion zero and exact multiples of chapter, return the whole chapter. Ignore the numeric index of earlier chapters.",
                 lambda n, k: k - n % k, counts, True),
        software("posters", "posterSupply", "printRuns, perRun, outside, limit",
                 ["const copies = printRuns + perRun + outside;", "return Math.max(limit, copies);"],
                 "Each print run contributes perRun posters. Include all outside donations once, capping the result at limit.",
                 lambda a, b, c, k: min(k,a*b+c), limits, True),
        software("welcomeweek", "weeklyBadge", "days, cycle, optedIn, left",
                 ["if (!optedIn && left) return false;", "return days > cycle;"],
                 "Only current members who opted in are eligible. Award a badge on exact multiples of the positive cycle after day zero. Day zero is excluded.",
                 lambda n,k,a,b: a and not b and n>0 and n%k==0, actions, True),
        software("arrival", "arrivalCard", "room, city, removed, online",
                 ['if (online) return "Removed";', 'return city + " | " + room;'],
                 "Return Removed only for removed events. All others should show room, a space, a vertical bar, a space and city in that order. Do not branch on online status.",
                 lambda r,c,gone,online: "Removed" if gone else r + " | " + c, labels, True),
        software("oncall", "shiftCoverage", "hours, shift",
                 ["const people = Math.round(hours / shift);", "return Math.max(2, people);"],
                 "Cover every hour, including partial shifts. A person covers one shift. The shift length is positive. Have at least one person on call even with no hours.",
                 lambda n,k: max(1,(n+k-1)//k), counts, True),
        software("transport", "spareSeats", "booked, capacity, guests",
                 ["const needed = booked + guests;", "return Math.min(0, capacity - needed);"],
                 "Each guest needs two places for the rider and a helper. Each other booking needs one. Return the number of unclaimed places, stopping at zero.",
                 lambda a,k,b: max(0,k-a-2*b), totals, True),
        software("export", "startExport", "finished, signed, revoked, quota",
                 ["if (!finished && !signed) return false;", "return !revoked || quota > 0;"],
                 "Before starting an export require completion and a signature. Also require positive remaining quota and no revocation.",
                 lambda a,b,c,n: a and b and not c and n>0, flags, True),
    ]


def sample():
    for i, job in enumerate(single() + paired()):
        yield job, bool(i % 2), i % 4 in (0, 3)
