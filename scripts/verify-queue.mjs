// Run the published example again with V8. The only executable product
// code is the local function below. Never evaluate code from an archive.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { createHash } from "node:crypto";

// Keep this byte match even when formatting the rest of the script.
// prettier-ignore
function invite(days, tier, firstDays, firstTier, secondDays, secondTier, seats, verified) {
  const people = [
    {days: firstDays, tier: firstTier, order: 0},
    {days: secondDays, tier: secondTier, order: 1},
    {days, tier, order: 2}
  ];
  people.sort((a, b) => b.tier - a.tier || b.days - a.days || a.order - b.order);
  const selected = people.slice(0, seats).some(person => person.order === 2);
  return verified && selected;
}

const archives = {
  "--matrix": [
    "queue-matrix.ndjson",
    "bf183cb17181f622e8e949ea39c6716fef2e71aa092f1569d3b35112f13356d5",
    78,
    4,
  ],
  "--resilience": [
    "resilience/matrix.ndjson",
    "dac31e159a65357b06ee4c1a1b9a96d7cb01800b27c3d9d13ff21168889868bb",
    105,
    12,
  ],
  "--expansion": [
    "expansion/matrix.ndjson",
    "f10d3c5401be29a9304f259219f99c345d21ba74de947654572f81fdc83b6341",
    84,
    36,
  ],
  "--paired-extended": [
    "paired-extended/matrix.ndjson",
    "7d734d3587d326cf77a3258a329a863ac7af351e417a1f7cd490867d63073488",
    100,
    60,
  ],
  "--paired-window": [
    "paired-window/matrix.ndjson",
    "c66b703fef9ba2a9eea1ca30a1db28ee2fc72ffb202d5a02e0c85c850fd79eb2",
    80,
    60,
  ],
  "--paired-dip": [
    "paired-dip/matrix.ndjson",
    "6ecb08592419295d003cb210542dc3aa65cfc590720d40d31013fb32ec2a60d7",
    30,
    60,
  ],
  "--recall": [
    "recall/matrix.ndjson",
    "983ca232b45924fcb46022286744e0a98446f9ef7f0f4fd29413cbd8ba1bb041",
    24,
    36,
  ],
  "--expansion-short": [
    "expansion-short/matrix.ndjson",
    "d4df933445723dea4f8e2a6cd534f595f1fe75a9e1220ba66c94f57834034bbe",
    36,
    36,
  ],
};
const key = process.argv[2] ?? "--matrix";
assert.ok(process.argv.length <= 3 && Object.hasOwn(archives, key));
const [file, digest, days, jobs] = archives[key];
const data = readFileSync(new URL("../docs/results/" + file, import.meta.url));
assert.equal(createHash("sha256").update(data).digest("hex"), digest);
const source = JSON.parse(data);
assert.equal(source.files["queue.js"], invite.toString() + "\n");
const ranks = days * 2;
assert.deepEqual(source.matrix.axes, [
  ...["last", "first", "second"].flatMap((who) => [
    { name: who + "Days", range: [1, days] },
    { name: who + "Tier", range: [0, 1] },
  ]),
  { name: "available", range: [1, 2] },
  { name: "verified", values: [true, false] },
]);
assert.equal(source.jobs, jobs);
assert.equal(source.cases, 4 * ranks ** 3);
const uneven = jobs === 60 ? { 80: 40, 100: 20 } : {};
assert.equal(source.cases % source.jobs, uneven[days] ?? 0);

// Each (tier, days) pair has a unique rank. Both prior applicants win
// ties. Count how many of the two are ahead of the last applicant. This
// oracle neither sorts a queue nor interprets the Go comparison rules.
let allowed = 0;
let checked = 0;
for (const verified of [true, false]) {
  for (const seats of [1, 2]) {
    const start = checked;
    let selected = 0;
    for (let b = 0; b < ranks; b++) {
      for (let a = 0; a < ranks; a++) {
        for (let c = 0; c < ranks; c++) {
          const expected = verified && Number(a >= c) + Number(b >= c) < seats;
          const actual = invite(
            1 + (c % days),
            Number(c >= days),
            1 + (a % days),
            Number(a >= days),
            1 + (b % days),
            Number(b >= days),
            seats,
            verified,
          );
          if (actual !== expected)
            assert.fail("Invitation mismatch at case " + checked);
          if (actual) selected++;
          checked++;
        }
      }
    }
    // For rank k the two prior ranks can be anywhere. At one seat
    // both must be lower. At two seats at least one must be lower.
    const allLower = (ranks * (ranks - 1) * (2 * ranks - 1)) / 6;
    const someLower = ranks ** 3 - (ranks * (ranks + 1) * (2 * ranks + 1)) / 6;
    assert.equal(selected, !verified ? 0 : seats === 1 ? allLower : someLower);
    allowed += selected;
    console.log(
      "Group",
      checked / ranks ** 3,
      "· selected",
      selected,
      "of",
      checked - start,
    );
  }
}
assert.equal(checked, source.cases);
assert.equal(allowed, ranks ** 2 * (ranks - 1));
console.log(
  "V8 and rank oracle agree ·",
  allowed,
  "allowed ·",
  checked - allowed,
  "denied",
);
