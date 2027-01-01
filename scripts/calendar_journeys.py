"""Independent confirmation set for local, four-file onboarding changes.

The reference answers use labelled scenario positions. No candidate receives
those labels, the reference edits or the expected output for an example.
"""

from itertools import product

from product_journeys import ScenarioArea, Study


def publish_cases(private):
    slots = [(480, 515, 6), (540, 585, 15), (580, 616, 5)]
    days = [-1, 0, 1]
    if private:
        slots = [(700, 752, 33), (75, 141, 36), (800, 895, 12)]
        days = [-8, 0, 27]
    for setup, slot, until, draft in product(range(4), range(3), range(3), [True, False]):
        args = [bool(setup & 2), bool(setup & 1), *slots[slot], days[until], draft]
        if setup != 3:
            label = "settings"
        elif not slot:
            label = "extend"
        elif not until:
            label = "expired"
        else:
            label = "preview" if draft else "live"
        yield dict(args=args, expect=label)


PUBLISH = ScenarioArea(
    "Availability",
    "An active calendar and a chosen timezone are both required. Otherwise return settings. "
    "Subtract the break from the duration in minutes. Under thirty usable minutes means extend. "
    "Next return expired if the last day has passed. Zero days left is still valid. "
    "Show preview for drafts and live for all other valid schedules.",
    "publish",
    (("publish", "active, zoned, start, end, pause, daysLeft, draft",
      'if (!ready(active, zoned)) return "settings";\n'
      'if (usable(start, end, pause) < 30) return "extend";\n'
      'if (closed(daysLeft)) return "expired";\n'
      'if (draft) return "preview";\n'
      'return "live";', "if (draft)", "if (!draft)"),
     ("usable", "start, end, pause", "return end - start - pause;", " - pause", ""),
     ("closed", "daysLeft", "return daysLeft < 0;", "<", "<="),
     ("ready", "active, zoned", "return active && zoned;", "&&", "||")),
    publish_cases)


def share_cases(private):
    quota = [(1, 2, 4), (3, 5, 8), (3, 5, 7)]
    ages = [14, 15, 16]
    if private:
        quota = [(10, 4, 25), (2, 7, 9), (3, 8, 6)]
        ages = [2, 15, 42]
    for access, level, age, copy in product(range(4), range(3), range(3), [False, True]):
        args = [bool(access & 2), bool(access & 1), *quota[level], ages[age], copy]
        if access == 2:
            label = "signin"
        elif level == 2:
            label = "upgrade"
        elif age == 2:
            label = "refresh"
        else:
            label = "copy" if copy else "send"
        yield dict(args=args, expect=label)


SHARE = ScenarioArea(
    "Share",
    "Require signin only for a restricted link opened by a visitor who has not signed in. "
    "Count sent and pending invites together. Above the plan limit return upgrade. "
    "Then return refresh for links older than fifteen minutes. If a copy was requested "
    "return copy. Otherwise return send.",
    "share",
    (("share", "restricted, signed, sent, pending, limit, age, copy",
      'if (loginNeeded(restricted, signed)) return "signin";\n'
      'if (totalInvites(sent, pending) > limit) return "upgrade";\n'
      'if (stale(age)) return "refresh";\n'
      'if (copy) return "copy";\n'
      'return "send";', 'return "copy";', 'return "send";'),
     ("loginNeeded", "restricted, signed", "return restricted && !signed;", "&&", "||"),
     ("stale", "age", "return age > 15;", ">", ">="),
     ("totalInvites", "sent, pending", "return sent + pending;", " + pending", "")),
    share_cases)


def book_cases(private):
    party = [(1, 3), (6, 6), (7, 5)]
    windows = [(20, 35), (70, 70), (87, 80)]
    if private:
        party = [(11, 12), (1, 1), (12, 4)]
        windows = [(485, 490), (625, 625), (965, 888)]
    for access, headcount, start, pay in product(range(4), range(3), range(3), [True, False]):
        args = [bool(access & 2), bool(access & 1), *party[headcount], *windows[start], pay]
        if not access:
            label = "account"
        elif not start:
            label = "busy"
        elif headcount == 2:
            label = "wait"
        else:
            label = "confirmed" if pay else "checkout"
        yield dict(args=args, expect=label)


BOOK = ScenarioArea(
    "Booking",
    "A member or a visitor with a pass can book. Others get account. A start before the "
    "previous meeting ends gives busy. The exact end minute is available. If free seats "
    "cannot fit the party, return wait. For remaining requests use confirmed after payment "
    "and checkout when unpaid.",
    "book",
    (("book", "member, pass, party, seats, start, lastEnd, paid",
      'if (!allowed(member, pass)) return "account";\n'
      'if (overlap(start, lastEnd)) return "busy";\n'
      'if (!enough(seats, party)) return "wait";\n'
      'if (paid) return "confirmed";\n'
      'return "checkout";', 'if (paid)', 'if (!paid)'),
     ("allowed", "member, pass", "return member || pass;", "||", "&&"),
     ("enough", "seats, party", "return seats >= party;", ">=", ">"),
     ("overlap", "start, lastEnd", "return start < lastEnd;", "<", "<=")),
    book_cases)


CALENDAR = Study("calendar-four-files", "Calendar setup", "First meeting booked within a week",
                 (PUBLISH, SHARE, BOOK), ((165, 360), (40, 120), (366, 825)),
                 ((1, 2), (0, 3), (0, 1)),
                 ((160, 240, "lower_priority", False), (390, 720, "selected", False),
                  (918, 1650, "already_passing", True)))
