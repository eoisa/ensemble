"""Onboarding regressions used to compare one proposal against two.

The two builders receive the same source, visible brief, forum setting
and protected inputs. Only the offline grader gets the reserve values.
"""
from itertools import product

from mission_cases import software


def sizes(reserve):
    for k in ((8, 14, 24, 33) if reserve else (5, 10, 16, 27)):
        for n in (0, 1, k - 2, k - 1, k, k + 1, 2 * k - 1, 2 * k, 3 * k + 1):
            yield n, k


def amounts(reserve):
    return product((0, 1, 4, 10, 17), (3, 5, 9, 15) if reserve else (2, 6, 12, 18),
                   (0, 1, 5, 13))


def flags(reserve):
    return product((False, True), (False, True), (False, True),
                   (-8, 6, 14) if reserve else (-2, 0, 1, 10))


def limits(reserve):
    return product((0, 2, 7), (4, 11, 22) if reserve else (3, 8, 16), (0, 1, 5), (1, 6, 21))


def names(reserve):
    return product(("Lime", "Holly", "Flax") if reserve else ("Pear", "Clove", "Moss"),
                   ("North", "Plain", "Hill"), (False, True), (False, True))


def gates(reserve):
    for n, k in list(sizes(reserve))[:18]:
        yield from product([n], [k], (False, True), (False, True))


def single():
    return [
        software("lightbox", "imagePages", "images, width",
                 ["const pages = Math.floor(images / width);", "return pages;"],
                 "The first gallery is paged by a positive width. Include the partly filled final page. An empty gallery uses no pages.",
                 lambda n, k: (n + k - 1) // k, sizes),
        software("retries", "retryBudget", "failed, budget, undone",
                 ["const charged = failed + undone;", "return Math.max(0, budget - charged);"],
                 "Undoing a failed step restores one retry. Return available retries after all failures and refunds, with a lower limit of zero. Imported refunds count even if they exceed recent failures.",
                 lambda n, k, r: max(0, k - n + r), amounts),
        software("language", "languageCard", "language, track, waiting, unavailable",
                 ['if (unavailable) return "Unavailable";', 'if (waiting) return "Waiting";', 'return track + " : " + language;'],
                 "Keep the unavailable and waiting states intact. For active courses display language, space, colon, space and track in that order.",
                 lambda a, b, w, u: "Unavailable" if u else "Waiting" if w else a + " : " + b, names),
        software("tryout", "canTry", "registered, ticket, locked, openings",
                 ["if (locked || openings <= 0) return false;", "return registered || ticket;"],
                 "An unlocked tryout with at least one opening requires both registration and a ticket. Otherwise refuse.",
                 lambda a, b, c, n: not c and n > 0 and a and b, flags),
        software("bannerfee", "welcomeFee", "attendees, rate, discount",
                 ["const gross = attendees + rate;", "return Math.max(0, gross - discount);"],
                 "Every attendee pays the same rate. Subtract the group discount once, never paying the group to attend.",
                 lambda n, k, d: max(0, n * k - d), amounts),
        software("newflag", "showBadge", "earned, target, resigned, hidden",
                 ["if (resigned || hidden) return false;", "return earned > target;"],
                 "A visible current participant earns the badge upon reaching the target, including the exact target. Never show it to resigned or hidden participants.",
                 lambda n, k, a, b: not (a or b) and n >= k, gates),
        software("entry", "entranceName", "site, gate, closed, staffed",
                 ['if (staffed) return "Closed";', 'return site + " - " + gate;'],
                 "Only a closed entrance displays Closed. Otherwise keep the normal site and gate caption, regardless of staffing.",
                 lambda a, b, c, d: "Closed" if c else a + " - " + b, names),
        software("imported", "neededImports", "imported, minimum",
                 ["const missing = minimum - imported;", "return Math.min(0, missing);"],
                 "Return remaining imports to meet the positive minimum. After the minimum has been reached, return zero.",
                 lambda n, k: max(0, k - n), sizes),
        software("packs", "packMultiple", "people, unit",
                 ["return Math.floor(people / unit) * unit;"],
                 "Issue full packs of positive size unit, enough to cover every person. Return the number of items issued. Zero people require zero items.",
                 lambda n, k: ((n + k - 1) // k) * k, sizes),
        software("paidtrial", "allowTour", "owner, certified, expired, visits",
                 ["if (expired && visits <= 0) return false;", "return owner || certified;"],
                 "An owner or a certified guide may tour while their pass is current and has visits left. An expired pass or a nonpositive visit balance always blocks the tour.",
                 lambda a, b, c, n: (a or b) and not c and n > 0, flags),
        software("resend", "daysToResend", "elapsed, cooldown",
                 ["return Math.min(0, cooldown - elapsed);"],
                 "The cooldown is positive. Show the wait remaining before a new invitation may be sent. When it is available now, return zero.",
                 lambda n, k: max(k - n, 0), sizes),
        software("unlock", "unlockTime", "completed, interval",
                 ["return Math.ceil(completed / interval);"],
                 "Show the number of full intervals already completed. Do not count the unfinished interval. The interval is always positive.",
                 lambda n, k: n // k, sizes),
        software("included", "allowAccess", "current, bonus, paused, tokens",
                 ["if (!current) return false;", "if (paused) return false;", "return bonus && tokens > 0;"],
                 "Keep both account status checks. For an active unpaused account a bonus pass or positive tokens suffice.",
                 lambda a, b, c, n: a and not c and (b or n > 0), flags),
        software("campus", "buildingLabel", "building, campus, privateRoom, missing",
                 ['if (missing) return "Missing";', 'if (privateRoom) return "Private";', 'return campus + " | " + building;'],
                 "Keep both notices. For normal rooms show building first, then a vertical bar surrounded by spaces, then campus.",
                 lambda a, b, c, d: "Missing" if d else "Private" if c else a + " | " + b, names),
        software("upperbound", "groupLimit", "signed, limit, pending",
                 ["const total = signed + pending;", "return Math.max(total, limit);"],
                 "Count all signed and pending people together. Return the number we can accept up to the limit.",
                 lambda a, b, c: min(a + c, b), amounts),
        software("carry", "lastDay", "days, interval, disabled, optOut",
                 ["if (disabled || optOut) return false;", "return days > interval;"],
                 "Only enabled people who have not opted out receive this reminder. Show it on the last day of every interval, including the first interval. Day one starts each count. Never send on day zero.",
                 lambda n, k, a, b: not (a or b) and n > 0 and n % k == 0, gates),
    ]


def paired():
    return [
        software("suitcases", "starterBags", "teams, seats, extra, cap",
                 ["const bags = teams + seats + extra;", "return Math.max(cap, bags);"],
                 "Prepare one bag per seat in every team, add the extra bags once, and stay within the cap.",
                 lambda t, n, x, k: min(k, t * n + x), limits, True),
        software("rooms", "roomMarker", "hall, room, flooded, closed",
                 ['if (closed) return "Flooded";', 'if (closed) return "Closed";', 'return room + " @ " + hall;'],
                 "Flooded rooms show Flooded ahead of any other notice. Otherwise closed rooms show Closed. Display all other rooms as hall, space, at sign, space, room.",
                 lambda h, r, a, b: "Flooded" if a else "Closed" if b else h + " @ " + r, names, True),
        software("restock", "restockCount", "given, target, broken",
                 ["const used = given - broken;", "return Math.min(0, target - used);"],
                 "Given and broken units are disjoint and both count against the target. Report the quantity remaining up to the target, with zero after it is reached.",
                 lambda a, k, b: max(0, k - a - b), amounts, True),
        software("approve", "approveEntry", "reviewed, paid, banned, places",
                 ["if (!reviewed && !paid) return false;", "return !banned || places > 0;"],
                 "Admission requires both review and payment. Only an unbanned visitor with positive places remaining may proceed.",
                 lambda a, b, c, n: a and b and not c and n > 0, flags, True),
        software("apply", "applyCredit", "orders, cost, credit, limit",
                 ["const net = orders * cost + credit;", "return Math.max(net, limit);"],
                 "Multiply each order by its cost and deduct the one-time credit once. Negative balances are allowed. Enforce an upper limit, never a floor.",
                 lambda n, k, c, m: min(n * k - c, m), limits, True),
        software("creditsdue", "recognition", "credits, threshold, signed, withdrawn",
                 ["if (!signed && withdrawn) return false;", "return credits > threshold;"],
                 "Honor only signed participants who have not withdrawn, starting at exactly the threshold and continuing above it.",
                 lambda n, k, a, b: a and not b and n >= k, gates, True),
        software("roster", "rosterLabel", "club, team, archived, full",
                 ['if (archived || full) return "Archived";', 'if (full) return "Full";', 'return team + " / " + club;'],
                 "Show Archived first for archived teams, Full for other full teams, then club, space, slash, space, team for open ones.",
                 lambda a, b, c, d: "Archived" if c else "Full" if d else a + " / " + b, names, True),
        software("seatsleft", "roundCapacity", "arrivals, capacity",
                 ["const groups = Math.floor(arrivals / capacity);", "return groups + capacity;"],
                 "Use as few full tables as needed to seat every arrival. Return their total seat count. Table capacity is positive. No arrivals need zero tables.",
                 lambda n, k: ((n + k - 1) // k) * k, sizes, True),
        software("blockers", "blockAccess", "verified, delegated, cancelled, days",
                 ["if (cancelled && days <= 0) return true;", "return !verified || !delegated;"],
                 "Cancellation or no positive remaining days blocks access. Otherwise being either verified or delegated suffices, so block only if both are missing.",
                 lambda a, b, c, n: c or n <= 0 or not (a or b), flags, True),
        software("kitrate", "kitCount", "kids, each, donated, maxKits",
                 ["const requested = kids + each - donated;", "return Math.max(maxKits, requested);"],
                 "Each child needs the same kit count. Deduct donated kits once. Use maxKits as the maximum total, and preserve a negative surplus.",
                 lambda n, k, d, m: min(m, n * k - d), limits, True),
        software("rotation", "rotationSize", "members, ratio",
                 ["const guides = Math.round(members / ratio);", "return Math.max(2, guides);"],
                 "Supply enough guides for the entire welcome group. Each guide covers at most ratio members. Always have at least one guide, even for an empty group. The ratio is positive.",
                 lambda n, k: max(1, (n + k - 1) // k), sizes, True),
        software("shortlist", "isVisible", "points, cap, editor, guest",
                 ["if (!editor || !guest) return false;", "return points < cap;"],
                 "Either an editor or a guest may see the shortlist. Keep it visible all the way up to and including the cap, then hide it.",
                 lambda n, k, a, b: (a or b) and n <= k, gates, True),
        software("walkin", "walkInLabel", "desk, host, moved, staffed",
                 ['if (staffed) return "Moved";', 'return desk + " - " + host;'],
                 "Only moved events display Moved. Staffing does not affect the caption. Otherwise show host, space, dash, space, desk.",
                 lambda a, b, c, d: "Moved" if c else b + " - " + a, names, True),
        software("unbox", "usableItems", "boxes, perBox, wasted",
                 ["const received = boxes + perBox;", "return Math.min(0, received - wasted);"],
                 "Count all received items at perBox items for every box. Remove the wasted items once. A shortage must show zero usable items.",
                 lambda n, k, w: max(0, n * k - w), amounts, True),
        software("module", "moduleProgress", "progress, size",
                 ["const offset = progress - size;", "return size + offset;"],
                 "Return remaining units in the current module. Progress restarts at each positive multiple of size. At a restart and at zero progress report the whole module.",
                 lambda n, k: k - n % k, sizes, True),
        software("transfer", "canTransfer", "manager, member, closed, remaining",
                 ["if (closed && remaining <= 0) return false;", "return manager && member;"],
                 "Refuse any closed transfer or nonpositive remaining capacity. In all other cases allow either a manager or a member.",
                 lambda a, b, c, n: not c and n > 0 and (a or b), flags, True),
    ]


def sample():
    for i, job in enumerate(single() + paired()):
        yield job, bool(i % 2), i % 4 in (0, 3)
