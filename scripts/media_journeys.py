"""Fresh product for confirming a candidate chosen on the community study."""

from collections.abc import Callable, Iterator
from dataclasses import dataclass
from itertools import product

from product_journeys import Files, Study


@dataclass(frozen=True)
class MediaArea(Files):
    name: str
    brief: str
    route: str
    programs: tuple[tuple[str, str, str, str, str], ...]
    examples: Callable[[bool], Iterator[dict]]

    def files(self, changes):
        result = []
        for i, (name, args, body, replacement, wrong) in enumerate(self.programs):
            if body.count(replacement) != 1:
                raise ValueError("the editable expression must be unique")
            if i in changes:
                body = body.replace(replacement, wrong)
            js = f"function {name}({args}) {{\n  " + "\n  ".join(body.splitlines()) + "\n}\n"
            result.append((f"src/{self.route}/{name}.js", name, js))
        return result


def import_cases(private):
    slots = [(7, 4, 2), (7, 4, 3), (7, 6, 2)]
    if private:
        slots = [(56, 41, 5), (56, 39, 17), (56, 50, 20)]
    days = (0, 14, 43) if private else (13, 14, 15)
    for role, size, age, online in product(range(4), range(3), range(3), (False, True)):
        limit, used, pending = slots[size]
        args = [bool(role & 2), bool(role & 1), limit, used, pending, days[age], online]
        if role == 0:
            answer = "subscribe"
        elif size in (1, 2):
            answer = "upgrade"
        elif age == 2:
            answer = "renew"
        else:
            answer = "import" if online else "queue"
        yield dict(args=args, expect=answer)


def canvas_cases(private):
    limit = 640 if private else 320
    widths = (8, 640, 2000) if private else (319, 320, 321)
    errors = ((0, 0), (0, 3)) if private else ((0, 0), (0, 1))
    for kind, online, confirmed, width, pending in product(
            ("shared", "archive", "local"), (False, True), (False, True), range(3), range(2)):
        args = [kind, online, confirmed, widths[width], limit, *errors[pending]]
        if kind == "shared" and not online:
            answer = "connect"
        elif not confirmed:
            answer = "confirm"
        elif pending:
            answer = "restore"
        else:
            answer = ("open", "open", "shrink")[width]
        yield dict(args=args, expect=answer)


def render_cases(private):
    times = (2, 30, 230) if private else (29, 30, 31)
    limit = 41 if private else 8
    for fmt, paid, delay, full, draft in product(
            ("video", "jpeg", "poster"), (False, True), range(3), (False, True), (False, True)):
        args = [fmt, paid, times[delay], limit if full else limit-1, limit, draft]
        if fmt == "video" and not paid:
            answer = "unlock"
        elif delay == 0:
            answer = "render"
        elif full:
            answer = "clean"
        else:
            answer = "preview" if draft else "download"
        yield dict(args=args, expect=answer)


INGEST = MediaArea(
    "Import",
    "A paid account or a trial is required. Otherwise return subscribe. A pending import also uses "
    "a slot. With no remaining slot return upgrade. Then return renew for a link over 14 days old. "
    "An offline client gets queue and an online client gets import.",
    "ingest",
    (("ingest", "paid, trial, limit, used, pending, days, online",
      'if (needsPlan(paid, trial)) return "subscribe";\n'
      'if (spaceLeft(limit, used, pending) < 1) return "upgrade";\n'
      'if (expired(days)) return "renew";\n'
      'if (!online) return "queue";\n'
      'return "import";', "!online", "online"),
     ("spaceLeft", "limit, used, pending", "return limit - used - pending;", " - pending", ""),
     ("needsPlan", "paid, trial", "return !paid && !trial;", "&&", "||"),
     ("expired", "days", "return days > 14;", ">", ">=")),
    import_cases)

CANVAS = MediaArea(
    "Canvas",
    "Only shared templates require a connection. Return connect if it is missing. Return confirm if "
    "confirmation is missing. Return restore if there are broken or missing references. Return shrink "
    "if width exceeds the limit, otherwise open.",
    "canvas",
    (("canvas", "kind, online, confirmed, width, limit, broken, missing",
      'if (needsNetwork(kind) && !online) return "connect";\n'
      'if (!confirmed) return "confirm";\n'
      'if (totalErrors(broken, missing) > 0) return "restore";\n'
      'if (!fits(width, limit)) return "shrink";\n'
      'return "open";', "!confirmed", "confirmed"),
     ("needsNetwork", "kind", 'return kind === "shared";', '=== "shared"', '!== "local"'),
     ("fits", "width, limit", "return width <= limit;", "<=", "<"),
     ("totalErrors", "broken, missing", "return broken + missing;", " + missing", "")),
    canvas_cases)

RENDER = MediaArea(
    "Export",
    "Only video requires payment. Return unlock when required payment is missing. Return render if "
    "less than 30 seconds elapsed. Then return clean if export count reached the limit. A draft gets "
    "preview and a finished work gets download.",
    "render",
    (("render", "format, paid, seconds, count, limit, draft",
      'if (!permitted(format, paid)) return "unlock";\n'
      'if (remaining(seconds) > 0) return "render";\n'
      'if (!canExport(count, limit)) return "clean";\n'
      'if (draft) return "preview";\n'
      'return "download";', '"preview"', '"download"'),
     ("permitted", "format, paid", 'if (format === "video") return paid;\nreturn true;', '"video"', '"poster"'),
     ("remaining", "seconds", "return 30 - seconds;", "-", "+"),
     ("canExport", "count, limit", "return count < limit;", "<", "<=")),
    render_cases)

MEDIA = Study("media-four-files", "Media editor", "First project completed in 48 hours",
              (INGEST, CANVAS, RENDER), ((210, 300), (30, 80), (260, 500)),
              ((2, 3, 0), (0, 1, 3), (1, 2, 3)),
              ((100, 160, "lower_priority", False), (180, 600, "selected", False),
               (480, 1000, "already_passing", True)))
