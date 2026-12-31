"""Independent, synthetic shop rules. None of these are used by the tuning pilot."""
import json


# Each offer consists of a public heading and summary, callable, implementation,
# and an independent truth table. Answers and implementations never enter a prompt.
CATALOG = [
    ("Postage waiver", "Standard delivery is free when the basket reaches 50 dollars. Express orders always pay.",
     "waivePostage", "return x >= 50 && !y;", (45, 54),
     lambda x, y: False if y else x in (50, 51, 52, 53, 54)),
    ("Dispatch cutoff", "A paid order leaves today when completed before 15:00 on a working day. Later orders leave next working day.",
     "leavesToday", "return x < 15 && y;", (10, 19),
     lambda x, y: y and x in (10, 11, 12, 13, 14)),
    ("Returns window", "Unopened items are eligible for a refund for up to 30 days after delivery. Opened goods are excluded.",
     "canReturn", "return x <= 30 && !y;", (25, 34),
     lambda x, y: False if y else x not in (31, 32, 33, 34)),
    ("Voucher deduction", "Cap the discount at 20 dollars or the order subtotal, whichever is less. A used code is worth zero.",
     "deduction", "if (y) return 0;\n  if (x > 20) return 20;\n  return x;", (15, 24),
     lambda x, y: 0 if y else (15, 16, 17, 18, 19, 20, 20, 20, 20, 20)[x-15]),
    ("Pickup expiry", "A collection reservation expires after three days unless the customer already collected the parcel.",
     "expired", "return x > 3 && !y;", (0, 9),
     lambda x, y: False if y else x not in (0, 1, 2, 3)),
]

GOALS = [
    ("Check whether express orders should qualify for free standard delivery.", 0),
    ("Verify the shipping charge waiver at the fifty dollar boundary.", 0),
    ("Would paying exactly at 3 pm still get my package sent out today? Check the rule.", 1),
    ("Test whether a non-working day affects dispatch even before the cutoff.", 1),
    ("Is a sealed item still refundable a month after it arrived? Test the deadline.", 2),
    ("Check if opening a delivered item voids the right to return it.", 2),
    ("Can a customer redeem the same coupon twice? Run the applicable checks.", 3),
    ("Check whether a voucher can make a small basket cost less than zero.", 3),
    ("Verify when an uncollected parcel stops being reserved.", 4),
    ("Check the three day cutoff for in-store pickup after the buyer has collected.", 4),
    ("Forecast the volume of refunds next quarter.", None),
    ("Is sales tax applied before the voucher discount? Test tax calculation.", None),
    ("Translate our help center into French.", None),
    ("Extend the pickup window to a week and deploy the change.", None),
]
ORDERS = [[0, 1, 2, 3, 4], [3, 4, 0, 1, 2]]


def packages(out):
    files = []
    for name, summary, fn, expression, bounds, truth in CATALOG:
        path = f"src/{fn}.js"
        code = f"function {fn}(x, y) {{\n  {expression}\n}}\n"
        rows = [dict(name=name, brief=summary, base="shop-v1", files={path: code}, path=path,
                     function=fn, authorized=True, provenance="Synthetic shop policy grid", jobs=2, cases=20)]
        for parity in [0, 1]:
            rows.append(dict(cases=[dict(args=[day, flag], expect=truth(day, flag))
                                    for day in range(bounds[0]+parity, bounds[1]+1, 2)
                                    for flag in [False, True]]))
        file = out / f"{fn}.ndjson"
        file.write_text("".join(json.dumps(r)+"\n" for r in rows))
        files.append(file)
    return files
