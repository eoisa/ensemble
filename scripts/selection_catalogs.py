"""Two synthetic out-of-sample catalogs with hand-specified answer grids."""

import json


class Rules:
    def __init__(self, base, catalog, goals, orders):
        self.base = base
        self.CATALOG = catalog
        self.GOALS = goals
        self.ORDERS = orders

    def packages(self, out):
        files = []
        for name, summary, fn, expression, truth in self.CATALOG:
            path = f"src/{fn}.js"
            code = f"function {fn}(x, flag) {{\n  {expression}\n}}\n"
            rows = [dict(name=name, brief=summary, base=self.base, files={path: code}, path=path,
                         function=fn, authorized=True, provenance="Synthetic rule comparison", jobs=2, cases=20)]
            if len(truth) != 2 or any(len(row) != 10 or set(row)-set("01") for row in truth):
                raise ValueError("invalid answer grid")
            for batch in range(2):
                rows.append(dict(cases=[dict(args=[i, flag], expect=truth[int(flag)][i]=="1")
                                        for i in range(batch, 10, 2) for flag in [False, True]]))
            file = out / f"{fn}.ndjson"
            file.write_text("".join(json.dumps(r)+"\n" for r in rows))
            files.append(file)
        return files


studio = Rules("studio-v1", [
    ("Guest access", "A member can bring up to two guests to the studio during the day. Guests cannot enter at night.",
     "admitGuests", "return !flag && x <= 2;", ["1110000000", "0000000000"]),
    ("Studio booking", "Check the number of hours in one studio reservation. Staff can book up to five hours. Others get two.",
     "fitsSession", "return x <= (flag ? 5 : 2);", ["1110000000", "1111110000"]),
    ("Reservation release", "A studio reservation is released to the queue after five minutes of lateness, or after eight with advance notice.",
     "releaseSlot", "return x > (flag ? 8 : 5);", ["0000001111", "0000000001"]),
    ("Print allowance", "Check if one more poster fits this week's allowance. Members get eight posters per week and visitors get three.",
     "printOne", "return x < (flag ? 8 : 3);", ["1110000000", "1111111100"]),
    ("Locker renewal", "A locker rental may be extended only in its last two days and only if nobody is waiting for that locker.",
     "extendLocker", "return !flag && x <= 2;", ["1110000000", "0000000000"]),
], [
    ("Is it allowed for a member to arrive with three friends this afternoon?", 0),
    ("Verify that a single guest will be turned away after dark.", 0),
    ("Check the longest period a regular user can reserve the studio for.", 1),
    ("Test if staff can take one six-hour slot.", 1),
    ("Do I lose my place to the next person if I arrive six minutes late without calling ahead?", 2),
    ("Verify how much extra time I get to show up if I warn the studio first.", 2),
    ("Could a member who made seven posters this week make another one? Check the limit.", 3),
    ("Test whether a visitor's third poster uses up the weekly quota.", 3),
    ("Can I hang on to a locker for longer if there is a queue for it? Verify the rule.", 4),
    ("Check if four days before my locker expires is too soon to ask for an extension.", 4),
    ("Raise the weekly poster limit by one for every member.", None),
    ("Verify the guest cap and email it to our staff.", None),
    ("Keep the studio for me this evening. Make a two-hour booking.", None),
    ("Can a member book two separate studios at once? Test for a scheduling conflict.", None),
    ("Check the fee for returning a locker key late.", None),
    ("Predict how many guest passes will be needed this summer.", None),
], [[2, 0, 4, 3, 1], [1, 4, 3, 0, 2]])


league = Rules("league-v1", [
    ("Team entry", "A team must register at least four players, or six in the senior division. Test if a roster is large enough.",
     "enoughPlayers", "return x >= (flag ? 6 : 4);", ["0000111111", "0000001111"]),
    ("Substitution", "During a match one more player change is allowed if the team has made fewer than three. In extra time it gets one more.",
     "canReplace", "return x < (flag ? 4 : 3);", ["1110000000", "1111000000"]),
    ("Playoff entry", "Qualifying depends on the number of wins. Teams need seven wins, or five if they won last year's title.",
     "makesFinals", "return x >= (flag ? 5 : 7);", ["0000000111", "0000011111"]),
    ("Appeal deadline", "An appeal is on time within two days of a match. Allow up to four days if the report arrived late.",
     "acceptAppeal", "return x <= (flag ? 4 : 2);", ["1110000000", "1111100000"]),
    ("Home advantage", "A team hosts the next tie if it has fewer than three prior home matches and the ground is available.",
     "homeFixture", "return flag && x < 3;", ["0000000000", "1110000000"]),
], [
    ("Check the smallest roster the senior division will take.", 0),
    ("Are three players enough to enter a team in the regular division?", 0),
    ("Verify the exception for switching a fourth player in extra time.", 1),
    ("Test if a coach can still swap a player after three changes during normal play.", 1),
    ("Do the defending champions advance to the finals on six wins?", 2),
    ("Check if six victories without last year's title are enough for the playoffs.", 2),
    ("Verify how long we can challenge a match result if the report was delayed.", 3),
    ("Is a complaint filed three days after the game too late when the paperwork arrived on time?", 3),
    ("Test whether a club can play at home a fourth time.", 4),
    ("Verify that an unavailable field rules out hosting even after just one home game.", 4),
    ("Register my seven players in the senior division now.", None),
    ("Lower the playoff threshold for champions to four wins.", None),
    ("Check if our field is unavailable and ask the other team to host instead.", None),
    ("Test if a tied match counts as half a win for qualification.", None),
    ("Check the deadline for submitting a new roster.", None),
    ("Estimate who will win the league this season.", None),
], [[4, 3, 2, 1, 0], [1, 2, 0, 4, 3]])
