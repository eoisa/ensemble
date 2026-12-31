"""Independent positive controls for the synthetic product tasks.

Only run this offline. These reference changes never enter a model request.
"""
import difflib
import os
from pathlib import Path
import tempfile

import mission_bench as bench


def reference(source):
    fixes = {
        # Reserved comparison. The service never receives this dictionary.
        "staffpass": [('code + " # " + team', 'team + " # " + code')],
        "streak": [("finished === period", "finished > 0 && period > 0 && finished % period === 0")],
        "binders": [("Math.round", "Math.floor")],
        "outsider": [("staff && sponsor", "staff || sponsor")],
        "locker": [("issued - length", "issued % length")],
        "staffing": [("Math.max(5,", "Math.max(2,")],
        "welcomecredit": [("units + held", "units - held")],
        "supplydraw": [("starter + mailed", "starter - mailed")],
        "elevator": [("Math.floor", "Math.ceil")],
        "thumbnails": [("Math.min(20,", "Math.min(9,")],
        "checkoutdesk": [('desk + ", " + room', 'room + ", " + desk')],
        "waitroom": [("adult || waiver", "adult && waiver")],
        "reset": [("week >= cadence", "week % cadence === 0")],
        "clay": [("tables + packs", "tables * packs")],
        "rescue": [("hours > 5", "hours >= 4")],
        "pager": [("index - height", "index % height")],
        "ledgerroom": [('if (hidden) return "Repair"', 'if (repair) return "Repair"'),
                       ('locker + " & " + club', 'club + " & " + locker')],
        "minibus": [("Math.floor", "Math.ceil"), ("Math.max(4,", "Math.max(1,")],
        "scholarship": [("groups + rate", "groups * rate"), ("Math.max", "Math.min")],
        "tryagain": [("banned &&", "banned ||"), ("first &&", "first ||")],
        "portion": [("portions - capacity", "portions % capacity"), ("capacity + left", "capacity - left")],
        "stamping": [("frozen &&", "frozen ||"), ("visits > span", "visits > 0 && span > 0 && visits % span === 0")],
        "dues": [("earned + spent", "earned - spent"), ("left - forgiven", "left + forgiven")],
        "prioritydesk": [("active || waived", "active && waived"), ("quota > 5", "quota >= 3")],
        "petitions": [("Math.ceil", "Math.floor"), ("Math.min(7,", "Math.min(2,")],
        "tagprint": [("closed &&", "closed ||"), ('member + " @ " + event', 'event + " @ " + member')],
        "trophies": [("Math.round", "Math.ceil"), ("boxes - extra", "boxes + extra")],
        "staffrole": [("resigned &&", "resigned ||"), ("invited ||", "invited &&")],
        "weekpins": [("!email ||", "!email &&"),
                     ("weeks >= spacing", "weeks > 0 && spacing > 0 && weeks % spacing === 0")],
        "frame": [("images - width", "images % width"), ("used - 1", "used + 1")],
        "sandwich": [("lunches - donated", "lunches + donated"), ("Math.max", "Math.min")],
        "voicefee": [("Math.floor", "Math.ceil"), ("speaking + rate", "speaking * rate")],
        "lightbox": [("Math.floor", "Math.ceil")],
        "retries": [("failed + undone", "failed - undone")],
        "language": [('track + " : " + language', 'language + " : " + track')],
        "tryout": [("registered || ticket", "registered && ticket")],
        "bannerfee": [("attendees + rate", "attendees * rate")],
        "newflag": [("earned > target", "earned >= target")],
        "entry": [("if (staffed)", "if (closed)")],
        "imported": [("Math.min", "Math.max")],
        "packs": [("Math.floor", "Math.ceil")],
        "paidtrial": [("expired && visits", "expired || visits")],
        "resend": [("Math.min", "Math.max")],
        "unlock": [("Math.ceil", "Math.floor")],
        "included": [("bonus && tokens", "bonus || tokens")],
        "campus": [('campus + " | " + building', 'building + " | " + campus')],
        "upperbound": [("Math.max", "Math.min")],
        "carry": [("days > interval", "days > 0 && days % interval === 0")],
        "suitcases": [("teams + seats", "teams * seats"), ("Math.max", "Math.min")],
        "rooms": [('(closed) return "Flooded"', '(flooded) return "Flooded"'), ('room + " @ " + hall', 'hall + " @ " + room')],
        "restock": [("given - broken", "given + broken"), ("Math.min", "Math.max")],
        "approve": [("!reviewed && !paid", "!reviewed || !paid"), ("!banned || places", "!banned && places")],
        "apply": [("cost + credit", "cost - credit"), ("Math.max", "Math.min")],
        "creditsdue": [("!signed && withdrawn", "!signed || withdrawn"), ("credits > threshold", "credits >= threshold")],
        "roster": [("archived || full", "archived"), ('team + " / " + club', 'club + " / " + team')],
        "seatsleft": [("Math.floor", "Math.ceil"), ("groups + capacity", "groups * capacity")],
        "blockers": [("cancelled && days", "cancelled || days"), ("!verified || !delegated", "!verified && !delegated")],
        "kitrate": [("kids + each", "kids * each"), ("Math.max", "Math.min")],
        "rotation": [("Math.round", "Math.ceil"), ("max(2,", "max(1,")],
        "shortlist": [("!editor || !guest", "!editor && !guest"), ("points < cap", "points <= cap")],
        "walkin": [("if (staffed)", "if (moved)"), ('desk + " - " + host', 'host + " - " + desk')],
        "unbox": [("boxes + perBox", "boxes * perBox"), ("Math.min", "Math.max")],
        "module": [("progress - size", "progress % size"), ("size + offset", "size - offset")],
        "transfer": [("closed && remaining", "closed || remaining"), ("manager && member", "manager || member")],
        "translations": [('course + " / " + locale','locale + " / " + course')],
        "envelopes": [("people * extras", "people + extras")],
        "coaching": [("Math.round", "Math.ceil")],
        "directory": [("invited && member", "invited || member")],
        "welcome": [("completed ===", "completed >=")],
        "handouts": [("each + reserved", "each - reserved")],
        "countdown": [("return duration - elapsed;", "return Math.max(0, duration - elapsed);")],
        "release": [("blocked && credits", "blocked || credits")],
        "install": [("Math.min", "Math.max")],
        "rounds": [("Math.ceil", "Math.floor")],
        "summary": [('topic + ": " + mentor', 'mentor + ": " + topic + "."')],
        "allocations": [("saved - rejected", "saved + rejected")],
        "refresh": [("elapsed >= every", "elapsed % every === 0")],
        "sync": [("local || remote", "local && remote")],
        "catalog": [("Math.floor", "Math.ceil")],
        "materials": [("packages + count", "packages * count")],
        "invitations": [(" - extras;", " + extras;"), ("Math.max", "Math.min")],
        "guided": [("!requested && dismissed", "!requested || dismissed"), ("minutes >", "minutes >=")],
        "pairing": [("if (pinned)", "if (absent)"), ('subject + " - " + person','person + " - " + subject')],
        "loaners": [("reserved - damaged", "reserved + damaged"), ("Math.min", "Math.max")],
        "rollout": [("frozen &&", "frozen ||"), ("staff && sponsor", "staff || sponsor")],
        "surveys": [("answered === 1", "answered === 0"), ("answered >", "answered >=")],
        "seminars": [("Math.ceil", "Math.floor"), ("Math.min", "Math.max")],
        "rides": [("cancelled || full", "cancelled"), ('destination + " / " + origin','origin + " / " + destination')],
        "accreditation": [("suspended &&", "suspended ||"), ("enrolled || qualified", "enrolled && qualified")],
        "pacing": [("completed - chapter", "completed % chapter"), ("chapter + offset", "chapter - offset")],
        "posters": [("printRuns + perRun", "printRuns * perRun"), ("Math.max", "Math.min")],
        "welcomeweek": [("!optedIn && left", "!optedIn || left"), ("days > cycle", "days > 0 && days % cycle === 0")],
        "arrival": [("if (online)", "if (removed)"), ('city + " | " + room','room + " | " + city')],
        "oncall": [("Math.round", "Math.ceil"), ("Math.max(2", "Math.max(1")],
        "transport": [("booked + guests", "booked + 2 * guests"), ("Math.min", "Math.max")],
        "export": [("!finished &&", "!finished ||"), ("!revoked ||", "!revoked &&")],
        "backlog": [("+ waived", "- waived")],
        "grace": [("> delay", ">= delay")],
        "caption": [('if (starred) return team + " / " + room;', 'if (starred) return room + " / " + team;')],
        "attendance": [("Math.floor", "Math.round")],
        "unpack": [("- extras", "+ extras")],
        "moderation": [("admin && linked", "admin || linked")],
        "drawer": [("Math.ceil(index / size)", "Math.floor(index / size) + 1")],
        "notifications": [("!enabled && snoozed", "!enabled || snoozed")],
        "sessions": [("Math.floor(total / length)", "(Math.floor(total / length) + 1)")],
        "pictures": [("credits < 0", "credits > 0")],
        "digest": [("(offset + wait) % interval", "offset + wait === 0 ? 0 : (offset + wait - 1) % interval + 1")],
        "batchcost": [("total - free", "Math.max(0, total - free)")],
        "inbox": [("!joined && hidden", "!joined || hidden"), ("> delay", ">= delay")],
        "orientation": [("if (starred)", "if (archived)"), ('team + " - " + track', 'track + " - " + team')],
        "stickers": [("bundles + stickers", "bundles * stickers"), ("Math.max", "Math.min")],
        "walkthrough": [("complete > total", "complete >= total"), ("complete == 1", "complete === 0")],
        "incentive": [("+ trained;", "+ 3 * trained;"), ("cap - 1", "cap")],
        "window": [("paused &&", "paused ||"), ("elapsed <= period", "elapsed < period")],
        "permissions": [("suspended &&", "suspended ||"), ("owner ||", "owner &&")],
        "readiness": [("Math.floor(done / required)", "Math.floor(100 * done / required)"), ("Math.max", "Math.min")],
        "seating": [("online - reserved", "online + reserved"), ("Math.max", "Math.min")],
        "overview": [("archived || favorite", "archived"), ('topic + ": " + group', 'group + ": " + topic')],
        "schedule": [("!active &&", "!active ||"), ("elapsed > every", "elapsed % every === 0")],
        "helpdesk": [("Math.floor", "Math.ceil"), ("Math.max(1, batches)", "batches")],
        "averages": [("Math.ceil", "Math.round")],
        "regionlabel": [('topic + " / " + region', 'region + " / " + topic')],
        "banner": [(" >= ", " > ")],
        "checkpoints": [("items % every", "(every - items % every) % every")],
        "milestones": [("reached + 1", "reached")],
        "tips": [("enabled || !dismissed ||", "enabled && !dismissed &&")],
        "awards": [("points - extra", "points + extra")],
        "changes": [("included + consumed", "included - consumed")],
        "themes": [(" && ", " || "), (" <= ", " < ")],
        "batch": [(" === 0", " === 1"), (" < packet", " <= packet")],
        "credits": [("staff + guides", "3 * staff + guides"), ("Math.min", "Math.max")],
        "quota": [(" + planned;", " - planned;"), ("Math.min", "Math.max")],
        "trial": [(" - elapsed + 1", " - elapsed")],
        "gallery": [("Math.floor", "Math.ceil")],
        "checklist": [("required - finished", "required - finished - skipped")],
        "practice": [(" > ", " >= ")],
        "reminders": [(" || ", " && ")],
        "extras": [("staff - included", "staff + guests - included")],
        "lesson": [(" && ", " || "), (" <= ", " < ")],
        "storage": [("= uploaded;", "= uploaded + queued;"), ("used > capacity", "used >= capacity")],
        "preview": [(" || ", " && "), (" <= ", " < ")],
        "referrals": [("+ sponsored;", "+ sponsored * 2;"), ("Math.max", "Math.min")],
        "course": [("=== 1", "=== 0"), ("> total", ">= total")],
        "region": [(" || ", " && "), (" < ", " <= ")],
        "guides": [("Math.round", "Math.ceil")],
        "badges": [("Math.ceil", "Math.floor")],
        "profiles": [(" > ", " >= ")],
        "teams": [(" + pending", " - pending")],
    }
    path, = source["files"]
    original = revised = source["files"][path]
    for before, after in fixes[Path(path).stem]:
        bench.require(revised.count(before) == 1, "control no longer matches " + path)
        revised = revised.replace(before, after)
    return "".join(difflib.unified_diff(original.splitlines(True), revised.splitlines(True),
                                         "a/" + path, "b/" + path, n=100))


def controls(jobs=None):
    if jobs is None:
        jobs = bench.sources()
    print("Frozen questions and inputs", bench.digest(bench.canonical(jobs)), flush=True)
    total = reserve = 0
    with tempfile.TemporaryDirectory(dir=".local") as d:
        for case in jobs:
            if case["group"] == "research":
                continue
            root = Path(d).resolve() / case["name"]
            root.mkdir()
            source = case.get("source")
            if case["group"] == "survey":
                _, source = bench.launch_survey(os.environ, root, case)
                if source is None:
                    print(root.name, "no change", flush=True)
                    continue
            primary, extra = bench.recheck(os.environ, root, case, source, reference(source))
            bench.require(primary["verified"] and extra["verified"], "incorrect reference for " + root.name)
            bench.require(all(g["scores"]["baseline"] < g["scores"]["total"] for g in (primary, extra)),
                          "source already passes " + root.name)
            total += primary["scores"]["total"]
            reserve += extra["scores"]["total"]
            print(root.name, "baseline", primary["scores"]["baseline"], "protected", primary["scores"]["total"],
                  "reserve", extra["scores"]["total"], flush=True)
    print(total, "protected checks and", reserve, "reserve checks passed on reference changes")


if __name__ == "__main__":
    import sys
    if sys.argv[1:] == ["--fieldwork"]:
        ordered, identity = bench.plan(fieldwork=True)
        print("Frozen field schedule", identity, flush=True)
        controls([case for case, _ in ordered])
    elif sys.argv[1:] == ["--comparisons"]:
        ordered, identity = bench.plan(comparisons=True)
        print("Frozen comparison schedule", identity, flush=True)
        controls([case for case, _ in ordered])
    elif sys.argv[1:] == ["--alternatives"]:
        ordered, identity = bench.plan(alternatives=True)
        print("Frozen alternatives schedule", identity, flush=True)
        controls([case for case, _ in ordered])
    elif sys.argv[1:] == ["--validation"]:
        ordered, identity = bench.plan(validation=True)
        print("Frozen validation schedule", identity, flush=True)
        controls([case for case, _ in ordered])
    elif sys.argv[1:] == ["--new"]:
        import new_products
        controls(new_products.products())
    elif not sys.argv[1:]:
        controls()
    else:
        raise SystemExit("use mission_witnesses.py [--new|--validation|--alternatives|--comparisons|--fieldwork]")
