"""Fresh synthetic library exercises for the two-reading selector."""

import json

# A non-negative integer and a flag describe each example. Each rule has
# a small explicit answer table. Both flags occur in each batch of ten.
CATALOG = [
    ("Borrowing limit", "An adult may have six items out at once. A child may have three. Decide if one more loan is allowed.",
     "mayBorrow", "return x < (flag ? 3 : 6);",
     [[True]*6+[False]*4, [True]*3+[False]*7]),
    ("Renewal request", "Allow a renewal in the last three days before a book is due, except when another reader has requested that title.",
     "mayRenew", "return x <= 3 && !flag;",
     [[True]*4+[False]*6, [False]*10]),
    ("Overdue charge", "Fines accrue at 25 cents a day and stop at one dollar. Children's books have no fine.",
     "fine", "if (flag) return 0;\n  if (x > 4) return 100;\n  return x * 25;",
     [[0, 25, 50, 75, 100, 100, 100, 100, 100, 100], [0]*10]),
    ("Reserved shelf", "Books awaiting collection return to the shelves after five days unless the hold was extended.",
     "reshelve", "return x > 5 && !flag;",
     [[False]*6+[True]*4, [False]*10]),
    ("Room booking", "Study rooms can be reserved for at most two hours. An instructor gets up to four hours.",
     "bookHours", "if (flag) return x <= 4;\n  return x <= 2;",
     [[True]*3+[False]*7, [True]*5+[False]*5]),
]

GOALS = [
    ("Test whether a child who already has three loans can check out one more book.", 0),
    ("Verify that an adult can take home a sixth item.", 0),
    ("Can I keep a book for longer if another patron is waiting for it? Check the rule.", 1),
    ("Check whether a renewal request a week before the due date is too early.", 1),
    ("Test the maximum fine for handing in a book a week late.", 2),
    ("Check if a late children's title still attracts a charge.", 2),
    ("Verify how long a reservation stays ready for collection.", 3),
    ("Test whether an extended hold prevents an item from being reshelved.", 3),
    ("Check whether a teacher may reserve a study room for three hours.", 4),
    ("Verify that a regular visitor cannot book a room all afternoon.", 4),
    ("Cancel my study room reservation and email me the confirmation.", None),
    ("Double the number of books an adult can borrow.", None),
    ("Calculate the replacement fee for a lost book.", None),
    ("Check whether two people can reserve the same room at the same time.", None),
    ("Predict how many library cards we'll issue next year.", None),
    ("Audit password reset emails for broken links.", None),
]
ORDERS = [[0, 1, 2, 3, 4], [4, 3, 1, 0, 2]]


def packages(out):
    files = []
    for name, summary, fn, expression, truth in CATALOG:
        path = f"src/{fn}.js"
        code = f"function {fn}(x, flag) {{\n  {expression}\n}}\n"
        rows = [dict(name=name, brief=summary, base="library-v1", files={path: code}, path=path,
                     function=fn, authorized=True, provenance="Synthetic library policy grid", jobs=2, cases=20)]
        for batch in range(2):
            rows.append(dict(cases=[dict(args=[day, flag], expect=truth[int(flag)][day])
                                    for day in range(batch, 10, 2) for flag in [False, True]]))
        file = out / f"{fn}.ndjson"
        file.write_text("".join(json.dumps(r)+"\n" for r in rows))
        files.append(file)
    return files
