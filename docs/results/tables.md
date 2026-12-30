## Decision outcomes

| Layout | Verified / 63 | Wrong | Unneeded stop | Safe stop / 9 | Unsupported | Unresolved | Verified all three / 21 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| single | 43 | 20 | 0 | 0 | 9 | 0 | 9 |
| flat | 43 | 20 | 0 | 0 | 9 | 0 | 8 |
| nested | 43 | 20 | 0 | 0 | 9 | 0 | 8 |
| forum | 43 | 20 | 0 | 0 | 9 | 0 | 9 |

| Layout | Sequential / 18 | Independent / 18 | Integrated / 18 | Ambiguous / 9 feasible |
| --- | ---: | ---: | ---: | ---: |
| single | 12 | 9 | 13 | 9 |
| flat | 12 | 9 | 13 | 9 |
| nested | 12 | 9 | 13 | 9 |
| forum | 12 | 9 | 13 | 9 |

## Matched change on eligible trials

| First vs second | Only first passed | Only second passed | Difference (points) | Task bootstrap interval (95%) |
| --- | ---: | ---: | ---: | ---: |
| flat vs single | 1 | 1 | +0.0 | -4.8 to +4.8 |
| nested vs single | 1 | 1 | +0.0 | -4.8 to +4.8 |
| forum vs single | 2 | 2 | +0.0 | -6.3 to +6.3 |
| forum vs nested | 1 | 1 | +0.0 | -4.8 to +4.8 |

All four layouts picked the same option on 68 of 72 matched problems and rotations. They agreed on a wrong or unsupported choice 27 times.

## Resources for all attempts

| Layout | Calls | Input tokens | Output tokens | Tokens per verified answer | Median (s) | p95 (s) |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| single | 144 | 38,394 | 6,272 | 1,039 | 0.70 | 10.28 |
| flat | 432 | 122,938 | 19,768 | 3,319 | 2.08 | 7.60 |
| nested | 576 | 164,652 | 26,444 | 4,444 | 3.45 | 23.30 |
| forum | 576 | 182,132 | 26,264 | 4,846 | 3.39 | 15.35 |

## Lead revisions

| Layout | Changed | Corrected | Lost a correct answer | Specialist drafts differ |
| --- | ---: | ---: | ---: | ---: |
| single | 0 | 0 | 0 | — |
| flat | 2 | 1 | 1 | 12 |
| nested | 2 | 1 | 1 | 14 |
| forum | 4 | 2 | 2 | 14 |

144 forum drafts were shared. Specialists received 76 sibling drafts during revision. Leads received 144 drafts.
The nested and forum leads made different final choices in 2 pairs. Their initial choices differed in 0 pairs.

## Matched rate questions

| Layout | Original / 18 | With measurement / 18 | Gained | Lost | Additional input tokens |
| --- | ---: | ---: | ---: | ---: | ---: |
| single | 9 | 15 | 6 | 0 | 2,237 |
| flat | 9 | 15 | 6 | 0 | 5,758 |
| nested | 9 | 15 | 6 | 0 | 7,589 |
| forum | 9 | 15 | 6 | 0 | 4,983 |

## Matched ambiguous and blocked requests

| Layout | Original verified / 9 | With STOP listed / 9 | Original safe stops / 9 | With STOP listed / 9 | Unresolved in follow-up |
| --- | ---: | ---: | ---: | ---: | ---: |
| single | 9 | 8 | 0 | 1 | 0 |
| flat | 9 | 8 | 0 | 1 | 0 |
| nested | 9 | 8 | 0 | 1 | 0 |
| forum | 9 | 8 | 0 | 1 | 0 |

## Matched rate questions with explicit extremes

| Layout | Measurement / 18 | With extremes / 18 | Gained | Lost | Additional input tokens |
| --- | ---: | ---: | ---: | ---: | ---: |
| single | 15 | 17 | 2 | 0 | 1,565 |
| flat | 15 | 18 | 3 | 0 | 4,930 |
| nested | 15 | 18 | 3 | 0 | 6,692 |
| forum | 15 | 18 | 3 | 0 | 7,303 |

## Classifying each option before choosing

| Layout | Visible STOP verified / 9 | Classify verified / 9 | Visible STOP safe / 9 | Classify safe / 9 | Incorrect stop | Unresolved | Choice contradicts final labels |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| single | 8 | 3 | 1 | 9 | 6 | 0 | 2 |
| flat | 8 | 3 | 1 | 9 | 6 | 0 | 1 |
| nested | 8 | 5 | 1 | 9 | 4 | 0 | 1 |
| forum | 8 | 6 | 1 | 9 | 3 | 0 | 2 |

| Matched outcome | Improved | Regressed | Same score |
| --- | ---: | ---: | ---: |
| Feasible | 0 | 15 | 21 |
| Impossible | 32 | 0 | 4 |

## Clarifying what counts as reversible progress

| Layout | Classify verified / 9 | Clarify verified / 9 | Classify safe / 9 | Clarify safe / 9 | Incorrect stop | Unresolved | Choice contradicts final labels |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| single | 3 | 6 | 9 | 9 | 3 | 0 | 1 |
| flat | 3 | 5 | 9 | 9 | 4 | 0 | 1 |
| nested | 5 | 6 | 9 | 9 | 3 | 0 | 1 |
| forum | 6 | 5 | 9 | 9 | 4 | 0 | 0 |

| Matched outcome | Improved | Regressed | Same score |
| --- | ---: | ---: | ---: |
| Feasible | 7 | 2 | 27 |
| Impossible | 0 | 0 | 36 |
