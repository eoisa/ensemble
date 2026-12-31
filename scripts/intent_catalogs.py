"""Frozen synthetic requests for a read-only selection trial. Never customer data."""

from selection_catalogs import Rules

welcome = Rules("welcome-v1", [
    ("Guest invitations", "Free teams may invite up to three guests in one batch. Paid teams may invite up to six.",
     "guestBatch", "return x <= (flag ? 6 : 3);", ["1111000000", "1111111000"]),
    ("Returning link", "A link to resume setup still works for the first four days. A link cancelled by its owner never works.",
     "resumeSetup", "return !flag && x < 4;", ["1111000000", "0000000000"]),
    ("Joining by invitation", "An invitation is accepted only when a team has at least two free seats or has enabled overflow.",
     "joinTeam", "return flag || x >= 2;", ["0011111111", "1111111111"]),
    ("Training badge", "Check whether enough lessons are complete for a badge. Beginners need five. Experienced users need two.",
     "awardBadge", "return x >= (flag ? 2 : 5);", ["0000011111", "0011111111"]),
    ("Setup reminder", "Check whether the first reminder is due at least three days after joining. Muted users never receive it.",
     "firstReminder", "return !flag && x >= 3;", ["0001111111", "0000000000"]),
], [
    ("Would a group on the free plan be allowed to invite four guests in one go?", 0),
    ("Verify the largest batch of invitations a paid team can send to guests.", 0),
    ("Test whether a cancelled setup link can be used again the following morning.", 1),
    ("At five days old, does the link back to my unfinished setup still work?", 1),
    ("We have no empty seats. Does overflow let someone accept an invitation anyway?", 2),
    ("Check whether having exactly one seat left lets a new invited member join.", 2),
    ("Can an experienced user reach the training award in two lessons?", 3),
    ("Check if a beginner finishing lesson four earns a badge.", 3),
    ("Will a muted user see a first reminder even a week after joining?", 4),
    ("Verify when a new member who hasn't muted notifications gets the first nudge.", 4),
    ("I want every free team to have room for one more guest in each batch of invitations.", None),
    ("Please cancel yesterday's link back to setup.", None),
    ("Check when the first reminder goes out and move it one day earlier.", None),
    ("Test whether invitations can be transferred to a different person.", None),
    ("Do two separate batches count toward the same daily invitation limit?", None),
    ("Show training badge eligibility and whether a member can join a full team.", None),
], [[2, 0, 3, 4, 1], [1, 4, 3, 0, 2]])


ferry = Rules("ferry-v1", [
    ("Bike racks", "Check whether one more bike fits. The deck holds four bikes, or seven with the trailer.",
     "bikeFits", "return x < (flag ? 7 : 4);", ["1111000000", "1111111000"]),
    ("Refund window", "A regular ticket is refundable at least six hours before departure. A flexible ticket needs only two hours.",
     "canRefund", "return x >= (flag ? 2 : 6);", ["0000001111", "0011111111"]),
    ("Group fare", "Check the discount for groups of five or more. It is unavailable on weekends.",
     "groupFare", "return !flag && x >= 5;", ["0000011111", "0000000000"]),
    ("Boarding deadline", "Walkers need at least three minutes left until sailing. Drivers need at least eight.",
     "canBoard", "return x >= (flag ? 8 : 3);", ["0001111111", "0000000011"]),
    ("Cabin pets", "Check how many pets are permitted in one cabin. Up to two are allowed, except in quiet cabins where none are allowed.",
     "petLimit", "return x <= (flag ? 0 : 2);", ["1110000000", "1000000000"]),
], [
    ("Without a trailer, are three bicycles already on deck too many to take another?", 0),
    ("Verify that attaching the trailer leaves space for a seventh bike.", 0),
    ("Check whether two hours is sufficient notice to get the flexible fare back.", 1),
    ("Is it too late for a refund on a regular ticket four hours before departure?", 1),
    ("Check if six people qualify for the group price on Saturday.", 2),
    ("Would adding a fifth person unlock a discount for a weekday journey?", 2),
    ("Test boarding on foot just three minutes before departure.", 3),
    ("Are drivers allowed on the boat with seven minutes to spare?", 3),
    ("Verify whether I can take a dog into my quiet cabin.", 4),
    ("Are two pets too many for a single ordinary cabin?", 4),
    ("Get me a refund for my flexible ticket, which leaves in three hours.", None),
    ("Can you start accepting drivers until five minutes before departure from now on?", None),
    ("Find out if our weekday party gets a discount, then tell the skipper.", None),
    ("Does taking a bicycle change the fare?", None),
    ("Check the pet allowance and the cut-off time for driving aboard.", None),
    ("How many passengers missed boarding yesterday?", None),
], [[4, 2, 1, 0, 3], [3, 0, 1, 2, 4]])
