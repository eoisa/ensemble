"""A reserved crossover on unfamiliar orientation programs. Nothing here scores prompts."""
from itertools import product

from mission_cases import software


def numbers(reserve):
    for k in ((8, 11, 17) if reserve else (4, 7, 13)):
        for n in (0, 1, 2, k - 1, k, k + 1, 2 * k - 1, 2 * k, 3 * k, 3 * k + 1):
            yield n, k


def bounded(reserve):
    for a, b in numbers(reserve):
        for c in (0, 2, 8):
            yield a, b, c


def rosters(reserve):
    return product((0, 1, 2, 4, 6, 8, 11, 22, 32, 63), (2, 3, 5, 10) if reserve else (1, 4, 6, 8))


def gates(reserve):
    values = (-1, 0, 1, 4, 8, 11) if reserve else (-2, 2, 3, 5, 7, 10)
    return product((False, True), (False, True), (False, True), values)


def words(reserve):
    names = ("Vela", "Atlas", "Reed") if reserve else ("Zenith", "Orion", "Lark")
    return product(names, ("A1", "Blue", "S"), (False, True), (False, True))


def badges(reserve):
    for number, step in list(numbers(reserve))[:20]:
        yield from product([number], [step], (True, False), (True, False))


def single():
    return [
        software("staffpass", "introBadge", "team, code, voided, hidden",
                 ['if (voided || hidden) return "Hidden";', 'return code + " # " + team;'],
                 "Return Hidden for a hidden or voided pass. Otherwise put the team first, then the code. Keep the spaces and hash sign.",
                 lambda t, c, v, h: "Hidden" if v or h else f"{t} # {c}", words),
        software("streak", "lessonAward", "finished, period, guest, suspended",
                 ["if (guest || suspended) return false;", "return finished === period;"],
                 "No award for guests or suspended accounts. Award at every positive multiple of period completed lessons, including the first cycle. No award at zero.",
                 lambda n, k, g, s: not g and not s and n > 0 and n % k == 0, badges),
        software("binders", "fullSets", "sheets, perSet",
                 ["return Math.round(sheets / perSet);"],
                 "Each full orientation set needs perSet sheets. Count only complete sets. No partial credit.",
                 lambda n, k: n // k, numbers),
        software("outsider", "mayVisit", "staff, sponsor, removed, passes",
                 ["if (removed) return false;", "return staff && sponsor;"],
                 "Deny removed visitors. All others need a sponsor or a staff flag. Leftover passes no longer matter.",
                 lambda staff, sponsor, gone, p: not gone and (staff or sponsor), gates),
        software("locker", "positionInCycle", "issued, length",
                 ["return issued - length;"],
                 "The next locker number starts at zero and wraps at the length of the row. Count the remainder after complete rows. Length is positive.",
                 lambda n, k: n % k, numbers),
        software("staffing", "availableTutors", "volunteers, lessons",
                 ["return Math.max(5, volunteers);"],
                 "Arrange at least two tutors even on days without lessons. Otherwise use all volunteers.",
                 lambda n, k: max(2, n), rosters),
        software("welcomecredit", "availableCredit", "units, held",
                 ["return Math.max(0, units + held);"],
                 "Subtract held credit from total units. Show zero if the difference is negative.",
                 lambda n, k: max(0, n - k), numbers),
        software("supplydraw", "extraSheets", "starter, mailed, retained",
                 ["return starter + mailed + retained;"],
                 "Subtract sheets already mailed from starter stock. Add all retained sheets. Preserve a negative total.",
                 lambda n, k, c: n - k + c, bounded),
        software("elevator", "liftGroups", "visitors, places",
                 ["return Math.floor(visitors / places);"],
                 "Plan enough trips for every visitor with at most places per trip. Schedule zero trips for no visitors.",
                 lambda n, k: (n + k - 1) // k, numbers),
        software("thumbnails", "firstPage", "icons, folders",
                 ["return Math.min(20, icons);"],
                 "The orientation page holds at most 9 icons across all folders. Return the number of icons shown.",
                 lambda count, folders: min(count, 9), rosters),
        software("checkoutdesk", "printDeskName", "room, desk, closed, missing",
                 ['if (closed || missing) return "Unavailable";', 'return desk + ", " + room;'],
                 "Unavailable if closed or missing. Otherwise show room, comma, space and desk in that order.",
                 lambda r, d, x, y: "Unavailable" if x or y else f"{r}, {d}", words),
        software("waitroom", "admitFamily", "adult, waiver, finished, places",
                 ["if (finished || places <= 0) return false;", "return adult || waiver;"],
                 "Admission needs both an adult and a waiver. Never admit after the session ends or with no remaining places.",
                 lambda a, w, f, n: a and w and not f and n > 0, gates),
        software("reset", "sendRecap", "week, cadence",
                 ["return week >= cadence;"],
                 "Send on week zero at signup and every cadence weeks after. Cadence is a positive interval. Skip all weeks in between.",
                 lambda n, k: n % k == 0, numbers),
        software("clay", "clayPerRoom", "tables, packs",
                 ["return tables + packs;"],
                 "Each table gets the same number of packs. Give the total packs needed for the room.",
                 lambda n, k: n * k, rosters),
        software("rescue", "readyForLaunch", "waiver, trained, absent, hours",
                 ["if (absent) return false;", "return waiver && hours > 5;"],
                 "The waiver and at least four hours are required. An absent person cannot launch. Training status is recorded separately.",
                 lambda w, t, a, n: not a and w and n >= 4, gates),
        software("pager", "rowWithinPage", "index, height",
                 ["return index - height;"],
                 "Pages use a positive height. Return the zero-based row within the current page. It wraps to zero every time a new page starts.",
                 lambda n, k: n % k, numbers),
    ]


def paired():
    return [
        software("ledgerroom", "lockerSign", "club, locker, repair, hidden",
                 ['if (hidden) return "Repair";', 'if (hidden) return "Hidden";', 'return locker + " & " + club;'],
                 "A locker in repair always shows Repair. Next, respect the hidden flag with Hidden. Otherwise show club, space, ampersand, space, locker.",
                 lambda c, l, r, h: "Repair" if r else "Hidden" if h else c + " & " + l, words, True),
        software("minibus", "vehicleCount", "riders, seats",
                 ["const vehicles = Math.floor(riders / seats);", "return Math.max(4, vehicles);"],
                 "Arrange enough vehicles for all riders with seats per vehicle. Assign at least one vehicle to the welcome desk even with no riders.",
                 lambda n, k: max(1, (n + k - 1) // k), numbers, True),
        software("scholarship", "grantTotal", "groups, rate, limit",
                 ["const requested = groups + rate;", "return Math.max(limit, requested);"],
                 "Multiply the number of groups by the rate per group. Pay the lesser of the requested amount and the grant limit.",
                 lambda n, k, v: min(n * k, v), bounded, True),
        software("tryagain", "mayReapply", "first, referred, banned, days",
                 ["if (banned && days < 0) return false;", "return first && referred;"],
                 "Never accept a banned person or a negative waiting time. Otherwise accept first applications and referrals. Either qualifies.",
                 lambda a, b, x, n: not x and n >= 0 and (a or b), gates, True),
        software("portion", "afterTray", "portions, capacity",
                 ["const left = portions - capacity;", "return capacity + left;"],
                 "How many spaces are still open on the current tray? A full tray starts a new one with all spaces open. Capacity is positive. Use the remainder after complete trays.",
                 lambda n, k: k - n % k, numbers, True),
        software("stamping", "issueStamp", "visits, span, frozen, guest",
                 ["if (frozen && guest) return false;", "return visits > span;"],
                 "No stamp for frozen cards or guests. Otherwise award at each positive multiple of span visits, never at zero.",
                 lambda n, k, x, y: not (x or y) and n > 0 and n % k == 0, badges, True),
        software("dues", "duesBalance", "earned, spent, forgiven",
                 ["const left = earned + spent;", "return left - forgiven;"],
                 "Take spent credits from earnings. Add forgiven charges back once, keeping a negative balance.",
                 lambda n, k, c: n - k + c, bounded, True),
        software("prioritydesk", "accessTag", "active, waived, reviewed, quota",
                 ['if (active || waived) return "Blocked";', 'if (quota > 5) return "Ready";', 'return "Wait";'],
                 "A visitor with both the active and waived flags is Blocked in this legacy check. Remaining visitors with three or more quota units are Ready. Everyone else should Wait. Ignore reviewed.",
                 lambda a, w, r, n: "Blocked" if a and w else "Ready" if n >= 3 else "Wait", gates, True),
        software("petitions", "boxesToKeep", "petitions, perBox",
                 ["const complete = Math.ceil(petitions / perBox);", "return Math.min(7, complete);"],
                 "Only keep complete boxes. Each holds perBox petitions. The intake desk accepts at most two boxes.",
                 lambda n, k: min(2, n // k), numbers, True),
        software("tagprint", "printCode", "event, member, closed, missing",
                 ['if (closed && missing) return "Unavailable";', 'return member + " @ " + event;'],
                 "Show Unavailable if the event closed or the member is missing. Valid cards display event, a space, the at sign, another space, then member.",
                 lambda e, m, c, u: "Unavailable" if c or u else e + " @ " + m, words, True),
        software("trophies", "parcelCount", "finalists, capacity, extra",
                 ["const boxes = Math.round(finalists / capacity);", "return boxes - extra;"],
                 "Pack all finalists' trophies, one trophy per finalist. Use positive capacity per box and include a partially filled box. Add the separate extra boxes once.",
                 lambda n, k, c: (n + k - 1) // k + c, bounded, True),
        software("staffrole", "canHost", "invited, hired, resigned, score",
                 ["if (resigned && score <= 2) return false;", "return invited || hired;"],
                 "Host orientation only if invited and hired. Reject a resigned worker or a score of two or less.",
                 lambda i, h, x, s: not x and s > 2 and (i and h), gates, True),
        software("weekpins", "showWeekPin", "weeks, spacing, email, sms",
                 ["if (!email || !sms) return false;", "return weeks >= spacing;"],
                 "Suppress the pin if neither email nor sms is enabled. Show it after every full interval of spacing weeks, starting at spacing. No pin at zero weeks.",
                 lambda n, k, x, y: (x or y) and n > 0 and n % k == 0, badges, True),
        software("frame", "fillFrame", "images, width",
                 ["const used = images - width;", "return used - 1;"],
                 "The slots wrap after width images. Show the next one-based slot in the frame. Start at one on an empty frame and return to one at each cycle. Width is positive.",
                 lambda n, k: n % k + 1, numbers, True),
        software("sandwich", "mealsCovered", "lunches, donated, applicants",
                 ["const meals = lunches - donated;", "return Math.max(applicants, meals);"],
                 "Each person gets one lunch. Combine purchased lunches with donations, then report how many applicants get fed up to the number applying.",
                 lambda n, k, a: min(n + k, a), bounded, True),
        software("voicefee", "speechFee", "words, pace, rate",
                 ["const speaking = Math.floor(words / pace);", "return speaking + rate;"],
                 "Cover every word with whole minutes at the given positive pace in words per minute. Charge the same rate per minute and return the total fee.",
                 lambda n, k, b: ((n + k - 1) // k) * b, bounded, True),
    ]


def sample():
    for i, job in enumerate(single() + paired()):
        yield job, bool(i % 2), i % 4 in (0, 3)
