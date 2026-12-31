"""Separate product sample for the frozen adapter comparison."""
from itertools import product

from mission_cases import software


def sizes(reserve):
    return (3, 5, 13, 23) if reserve else (4, 6, 8, 10)


def counts(reserve):
    for size in sizes(reserve):
        for value in (0, 1, size // 2, size - 1, size, size + 1, size * 2, size * 3 - 1):
            yield value, size


def rates(reserve):
    for total in ((30, 50, 90, 110) if reserve else (10, 20, 40, 100)):
        boundary = total * 7 // 10
        for n in (0, 1, boundary - 1, boundary, boundary + 1, total):
            yield n, total


def flags(reserve):
    for a, b in product((False, True), repeat=2):
        for k in sizes(reserve):
            for value in (0, k - 1, k, k + 1):
                yield a, b, value, k


def amounts(reserve):
    for cap in sizes(reserve):
        for x, y in ((0, 0), (1, 0), (0, 1), (cap - 1, 1), (cap - 1, 2), (cap, 1), (cap + 1, cap)):
            yield x, y, cap


def labels(reserve):
    for label, region in product(("Cloud", "Leaf", "Forest") if reserve else ("Solar", "Orbit", "Lunar"),
                                 ("South", "West", "Central") if reserve else ("North", "East", "Coastal")):
        yield label, region


def products():
    return [
        software("averages", "tasksEach", "items, teams",
                 ["return Math.ceil(items / teams);"],
                 "Show the average tasks per team rounded to the nearest whole number. Round a half up. Teams is positive.",
                 lambda n, k: (2 * n + k) // (2 * k), counts),
        software("regionlabel", "folderTitle", "topic, region",
                 ['return topic + " / " + region;'],
                 'New project folders must display the region first and then the topic, separated by the exact string " / ". Preserve spelling and case.',
                 lambda name, region: f"{region} / {name}", labels),
        software("banner", "offerHints", "accepted, offered",
                 ["return accepted * 10 >= offered * 7;"],
                 "Enable hint banners only if more than seventy percent of offers were accepted. Return a boolean. Offered is positive.",
                 lambda accepted, offered: 10 * accepted > 7 * offered, rates),
        software("checkpoints", "missingUntilSave", "items, every",
                 ["return items % every;"],
                 "Return how many more items reach the next automatic save. Save at positive multiples of every. Return zero at an exact multiple, including when items is zero. Every is positive.",
                 lambda n, k: (-n) % k, counts),
        software("milestones", "revealedCount", "reached, available",
                 ["return Math.min(available, reached + 1);"],
                 "Reveal one milestone for each step reached. Return the number revealed. Never reveal more milestones than available. Inputs are nonnegative.",
                 min, counts),
        software("tips", "suggestTool", "enabled, dismissed, sessions, threshold",
                 ["return enabled || !dismissed || sessions >= threshold;"],
                 "Suggest the setup tool only when enabled, the user has not dismissed the suggestion and the session count has reached the threshold. Return a boolean.",
                 lambda enabled, closed, n, k: enabled and not closed and n >= k, flags),
        software("awards", "welcomePoints", "points, extra, maximum",
                 ["return Math.min(maximum, points - extra);"],
                 "Award the sum of points and extra up to the maximum. All inputs are nonnegative. Return the capped number of points.",
                 lambda n, m, k: min(n + m, k), amounts),
        software("changes", "remainingEdits", "included, consumed, extra",
                 ["return Math.max(0, included + consumed + extra);"],
                 "The welcome offer includes some free edits. Add any extra edits and subtract those already consumed. Return remaining edits with a floor of zero.",
                 lambda n, m, k: max(0, n + k - m), amounts),
        software("themes", "initialTheme", "selected, synced, age, lifetime",
                 ['if (selected && synced) return "saved";', 'if (age <= lifetime) return "trial";', 'return "standard";'],
                 'A selection or a synced preference is sufficient for the "saved" theme. Otherwise use "trial" until the lifetime is reached and "standard" from then on.',
                 lambda a, b, n, k: "saved" if a or b else ("trial" if n < k else "standard"), flags, True),
        software("batch", "batchStage", "count, packet",
                 ['if (count === 0) return "review";', 'if (count < packet) return "later";', 'return "send";'],
                 'A single item needs "review". For all other sizes, use "later" if the count is at most the packet size, including zero. Use "send" only for larger batches.',
                 lambda n, k: "review" if n == 1 else ("later" if n <= k else "send"), counts, True),
        software("credits", "welcomeCredit", "staff, guides, minimum",
                 ["const earned = staff + guides;", "return Math.min(minimum, earned);"],
                 "Each staff member earns three points, each guide earns one. Guarantee the stated minimum. Return the larger of that minimum and the earned total.",
                 lambda n, m, k: max(3 * n + m, k), amounts, True),
        software("quota", "availableTasks", "active, planned, limit",
                 ["const left = limit - active + planned;", "return Math.min(0, left);"],
                 "Active and planned tasks both count towards the limit. Return the number still available, or zero when no more fit.",
                 lambda n, m, k: max(0, k - n - m), amounts, True),
    ]


def sample():
    # Fixed settings per task. The first and second halves both have
    # four single changes and two integrations.
    for i, job in enumerate(products()):
        yield job, bool(i % 2), (i // 2) % 2 == i % 2
