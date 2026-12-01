import test from "node:test";
import assert from "node:assert/strict";
import { assignOverviewSlots, overviewLayout, placeOverviewNodes } from "./tower.js";

test("shorter syncing towers take the foreground slots", () => {
  const ids = ["bitcoin", "monero", "tari", "litecoin", "dogecoin", "bitcoincash", "zcash"];
  const progress = { bitcoin: 100, monero: 62, tari: 33, litecoin: 82, dogecoin: 48, bitcoincash: 94, zcash: 100 };
  const assignment = assignOverviewSlots(ids, progress, overviewLayout(1840, ids.length, 960));

  assert.ok(assignment.tari.y > assignment.dogecoin.y);
  assert.ok(assignment.dogecoin.y > assignment.monero.y);
  assert.ok(assignment.monero.y > assignment.litecoin.y);
  assert.ok(assignment.litecoin.y > assignment.bitcoincash.y);
  assert.ok(assignment.bitcoincash.y > assignment.bitcoin.y);
  assert.ok(assignment.bitcoin.y > assignment.zcash.y);
  assert.notEqual(assignment.dogecoin.x, assignment.zcash.x);
});

test("equal progress has a stable chain order", () => {
  const ids = ["zcash", "dogecoin", "bitcoin"];
  const assignment = assignOverviewSlots(ids, { bitcoin: 100, dogecoin: 100, zcash: 100 }, overviewLayout(1200, 3, 800));

  assert.ok(assignment.bitcoin.y > assignment.dogecoin.y);
  assert.ok(assignment.dogecoin.y > assignment.zcash.y);
});

for (const [width, count] of [[872, 6], [1840, 7]]) {
  test(`${count} installed towers keep unknown and zero-progress nodes clear in front at ${width}px`, () => {
    const ids = ["bitcoin", "monero", "tari", "litecoin", "dogecoin", "bitcoincash", "zcash"].slice(0, count);
    const progress = { monero: 100, tari: 80, litecoin: 60, dogecoin: 0, bitcoincash: 90, zcash: 100 };
    const layout = overviewLayout(width, count, 900);
    const assignment = assignOverviewSlots(ids, progress, layout);
    const front = [assignment.bitcoin.y, assignment.dogecoin.y];
    const remaining = ids.filter((node) => !["bitcoin", "dogecoin"].includes(node)).map((node) => assignment[node].y);

    assert.ok(Math.min(...front) > Math.max(...remaining));
    assert.equal(new Set(Object.values(assignment).map(({ x, y }) => `${x}:${y}`)).size, count);
    for (const { x, y, tw } of Object.values(assignment)) {
      assert.ok(Number.isFinite(x) && Number.isFinite(y) && Number.isFinite(tw));
      assert.ok(x > 0 && x < layout.contentWidth);
    }
  });
}

for (const [width, count] of [[1840, 6], [1840, 7], [872, 6], [600, 7]]) {
  test(`active towers take the slots nearest the middle of ${count} towers at ${width}px`, () => {
    const ids = ["bitcoin", "monero", "tari", "litecoin", "dogecoin", "bitcoincash", "zcash"].slice(0, count);
    const lit = new Set(["monero", "tari"]);
    const layout = overviewLayout(width, count, 960);
    const assignment = assignOverviewSlots(ids, { bitcoin: 100, monero: 100, tari: 40 }, layout, (node) => lit.has(node));
    const cx = layout.contentWidth / 2;
    const cy = Object.values(assignment).reduce((sum, slot) => sum + slot.y, 0) / count;
    const distance = (node) => Math.hypot(assignment[node].x - cx, assignment[node].y - cy);
    const outer = Math.min(...ids.filter((node) => !lit.has(node)).map(distance));
    for (const node of lit) assert.ok(distance(node) <= outer, `${node} is not among the central slots`);
    assert.equal(new Set(Object.values(assignment).map(({ x, y }) => `${x}:${y}`)).size, count);
    assert.ok(assignment.tari.y >= assignment.monero.y, "the less synced active tower keeps the front of the central slots");
    const replayed = placeOverviewNodes(Object.keys(assignment), layout);
    for (const node of ids) assert.deepEqual(replayed[node], assignment[node], `${node} moves when the kept order is replayed`);
  });
}

test("all active or all deactivated keeps the sync-progress layout", () => {
  const ids = ["bitcoin", "monero", "tari", "litecoin", "dogecoin", "bitcoincash"];
  const progress = { bitcoin: 100, monero: 62, tari: 33, litecoin: 82, dogecoin: 48, bitcoincash: 94 };
  const layout = overviewLayout(1840, ids.length, 960);
  const plain = assignOverviewSlots(ids, progress, layout);
  assert.deepEqual(assignOverviewSlots(ids, progress, layout, () => true), plain);
  assert.deepEqual(assignOverviewSlots(ids, progress, layout, () => false), plain);
});
