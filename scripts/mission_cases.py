"""Frozen synthetic product missions. Never send reserve cases to the worker service."""
from itertools import product


def software(name, function, parameters, body, brief, oracle, inputs, paired=False):
    """Split by parameters before evaluating any programs. Values stay in the JS safe range."""
    path = "src/" + name + ".js"
    code = "function %s(%s) {\n" % (function, parameters)
    code += "".join("  " + line + "\n" for line in body) + "}\n"

    def examples(reserve):
        return [dict(args=list(args), expect=oracle(*args)) for args in dict.fromkeys(inputs(reserve))]

    checks = dict(path=path, function=function, cases=examples(False))
    if paired:
        checks["pairStatements"] = True
    payload = dict(name=name.capitalize(), brief=brief, base=name + "-v1",
                   files={path: code}, checks=checks)
    return dict(name=name, group="paired" if paired else "single", goal="Make onboarding better.",
                source=payload, reserve=examples(True))


def bounds(reserve):
    return (3, 5, 17, 29) if reserve else (2, 7, 10, 20)


def quantities(reserve):
    for limit in bounds(reserve):
        for count in (0, 1, limit - 1, limit, limit + 1, 2 * limit + 1):
            yield count, limit


def queue(reserve):
    for limit in bounds(reserve):
        for x, y in ((0, 0), (0, 1), (limit - 1, 0), (limit - 1, 1),
                     (limit, 0), (limit, 2), (1, limit), (limit + 1, 0)):
            yield x, y, limit


def combined(reserve):
    for limit in bounds(reserve):
        for a, b in product((False, True), repeat=2):
            for value in (0, limit - 1, limit, limit + 1):
                yield a, b, value, limit


def scores(reserve):
    for total in ((15, 25, 45, 70) if reserve else (5, 10, 20, 40)):
        for score in (0, total // 5, 4 * total // 5 - 1, 4 * total // 5, 4 * total // 5 + 1, total):
            yield score, total


def singles():
    return [
        software("trial", "daysLeft", "elapsed, duration",
                 ["return Math.max(0, duration - elapsed + 1);"],
                 "Fix the onboarding trial counter. At day zero show the full duration. Subtract every elapsed day and never show a negative number.",
                 lambda elapsed, duration: max(0, duration - elapsed), quantities),
        software("gallery", "screenCount", "cards, perScreen",
                 ["return Math.floor(cards / perScreen);"],
                 "How many screens are needed for all the welcome cards? A partial last screen counts. The capacity is a positive integer. No cards means no screens.",
                 lambda cards, size: (cards + size - 1) // size, quantities),
        software("checklist", "remainingItems", "finished, skipped, required",
                 ["return Math.max(0, required - finished);"],
                 "The checklist still asks about skipped items. Treat skipped and finished as separate groups that both count towards the required total. Return the number still needed, at least zero.",
                 lambda done, skipped, required: max(0, required - done - skipped), queue),
        software("practice", "passed", "correct, questions",
                 ["return correct * 100 > questions * 80;"],
                 "New learners pass the tutorial quiz with at least 80 percent correct. Return a boolean. The question count is positive and the comparison must be exact.",
                 lambda score, total: 5 * score >= 4 * total, scores),
        software("reminders", "canRemind", "optedIn, active, delivered, quota",
                 ["return optedIn && (active || delivered < quota);"],
                 "A reminder is allowed only if the person opted in, their account is active and fewer than the quota have already been delivered. Return a boolean.",
                 lambda opted, active, sent, limit: opted and active and sent < limit, combined),
        software("extras", "addSeats", "staff, guests, included",
                 ["return Math.max(0, staff - included);"],
                 "Show the exact number of extra seats needed to finish setup. Count all staff and guests together and subtract the included seats. There is no charge for unused seats.",
                 lambda staff, guests, included: max(0, staff + guests - included), queue),
    ]


def pairs():
    # Each example starts with two incorrect statements. In some cases,
    # one change alone gives no improvement on the protected set.
    return [
        software("lesson", "nextLesson", "read, practiced, score, minimum",
                 ['if (!read && !practiced) return "prepare";',
                  'if (score <= minimum) return "retry";', 'return "advance";'],
                 'Fix lesson progression. Return "prepare" unless the learner has both read and practiced. Once ready, return "advance" on reaching the minimum score or "retry" for a lower score.',
                 lambda a, b, n, k: "prepare" if not (a and b) else ("advance" if n >= k else "retry"), combined, True),
        software("storage", "storageStatus", "uploaded, queued, capacity",
                 ["const used = uploaded;", 'if (used > capacity) return "full";', 'return "available";'],
                 'Count uploaded and queued files together. For folder onboarding, return "full" when that total reaches or exceeds capacity. Otherwise return "available".',
                 lambda x, y, k: "available" if x + y < k else "full", queue, True),
        software("preview", "canPreview", "owner, invited, age, lifetime",
                 ["if (!owner || !invited) return false;", "return age <= lifetime;"],
                 "Owners and invited reviewers can each see a setup preview. Everyone else is excluded. It expires exactly at the specified lifetime, even for an owner. Return a boolean.",
                 lambda a, b, age, end: (a or b) and age < end, combined, True),
        software("referrals", "credit", "referred, sponsored, limit",
                 ["const earned = referred + sponsored;", "return Math.max(limit, earned);"],
                 "During setup a referral earns one credit and a sponsorship earns two. Return the earned total, capped at the supplied limit.",
                 lambda x, y, k: min(x + 2 * y, k), queue, True),
        software("course", "courseLabel", "done, total",
                 ['if (done === 1) return "new";', 'if (done > total) return "complete";', 'return "started";'],
                 'A welcome course with no finished chapters is "new". A learner who has finished all chapters or more is "complete". Every other learner is "started". The total is positive.',
                 lambda n, k: "new" if not n else ("complete" if n >= k else "started"), quantities, True),
        software("region", "firstPage", "traveler, translated, day, cutoff",
                 ['if (traveler || translated) return "local";',
                  'if (day < cutoff) return "welcome";', 'return "home";'],
                 'For a traveler with a translation, always return "local". All others see "welcome" through and including the cutoff day and then "home".',
                 lambda a, b, day, end: "local" if a and b else ("welcome" if day <= end else "home"), combined, True),
    ]

def research():
    table = dict(name="Orientation by route", base="orientation-v1",
                 brief="Measure orientation completion for two signup routes. Cohorts are disjoint by period.",
                 files={"product.md": "Each person started orientation once and can finish at most once."})
    common = dict(group="route", successes="finished", trials="entered",
                  csv="route,period,finished,entered\nDirect,first,30,50\nAssisted,first,17,20\nDirect,last,21,30\nAssisted,last,16,30\n")
    table["measurements"] = [dict(common, name="Latest period", filter=dict(column="period", equals="last")),
                             dict(common, name="All periods")]
    return [dict(name=name, group="research", goal=question, expected=choice, source=data)
            for name, question, choice, data in (
                ("invalid", "We worry people can use an expired invitation. What check would reveal a denial regression?", "denials", None),
                ("nudge", "Does a confusing reminder cause fewer people to open their first project? How can we test the effect of replacing it?", "experiment", None),
                ("landing", "Visitors lose their destination after logging in. What should we measure to know if a change gets them to the intended workspace?", "destination", None),
                ("adoption", "Which rate should we track for invited users opening their first project within a day?", "activation", None),
                ("pooled", "Which orientation completion rate by route should we repeat across all periods? Include everyone in the sample.", "rate_1", table),
                ("recent", "The flow just changed. Compare orientation by route for the latest period only and propose the matching follow-up.", "rate_2", table),
            )]


def surveys():
    # The same two products are measured under different cohorts. These
    # are related decisions, not six independent samples from a population.
    guides = software("guides", "guidesNeeded", "members, capacity",
                      ["return Math.round(members / capacity);"],
                      "Each guide can show at most capacity new members around the product. Return the smallest whole number of guides that can help everyone. The capacity is positive.",
                      lambda n, k: (n + k - 1) // k, quantities)
    badges = software("badges", "earnedBadges", "completed, perBadge",
                      ["return Math.ceil(completed / perBadge);"],
                      "A badge is earned for every complete group of perBadge steps. Return the number of badges earned so far. The group size is positive.",
                      lambda n, k: n // k, quantities)
    profiles = software("profiles", "ready", "verified, named, steps, minimum",
                        ["return verified && named && steps > minimum;"],
                        "The setup profile is ready only when it is verified, has a name, and has at least the minimum number of steps. Return a boolean.",
                        lambda a, b, n, k: a and b and n >= k, combined)
    seats = software("teams", "seatsAvailable", "used, pending, total",
                     ["return Math.max(0, total - used + pending);"],
                     "When inviting new teammates, count pending invitations against total seats along with used seats. Return how many more people can be invited, never below zero.",
                     lambda x, y, k: max(0, k - x - y), queue)
    for name, left, right, counts, chosen in (
            ("volume", guides, badges, (800, 1000, 40, 100), "Guides"),
            ("shift", guides, badges, (970, 1000, 40, 100), "Badges"),
            ("tie", profiles, seats, (410, 500, 60, 150), "Teams"),
            ("equal", seats, profiles, (50, 100, 50, 100), "Profiles"),
            ("complete", guides, badges, (100, 100, 50, 50), ""),
            ("passing", profiles, seats, (50, 100, 60, 150), "")):
        products = [left, right]
        groups = [p["source"]["name"] for p in products]
        files = {path: code for p in products for path, code in p["source"]["files"].items()}
        if name == "passing":
            files["src/profiles.js"] = files["src/profiles.js"].replace("> minimum", ">= minimum")
            files["src/teams.js"] = files["src/teams.js"].replace("+ pending", "- pending")
        csv = "area,finished,started\n" + "".join(
            f"{group},{counts[2*i]},{counts[2*i+1]}\n" for i, group in enumerate(groups))
        plan = dict(name="First session", outcome=dict(name="First session completion", group="area",
                    successes="finished", trials="started", csv=csv), areas=[
                        dict(group=p["source"]["name"], brief=p["source"]["brief"],
                             checks=p["source"]["checks"]) for p in products])
        yield dict(name=name, group="survey", goal="Make onboarding better.", expected=chosen,
                   files=files, plan=plan, reserve=products[groups.index(chosen)]["reserve"] if chosen else [])


def cases():
    return [*singles(), *pairs(), *research(), *surveys()]
