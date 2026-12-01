import assert from "node:assert/strict";
import { setTimeout as sleep } from "node:timers/promises";
import { expectSettings, flow, openSettings, reload, save } from "./harness.mjs";

const GLOBAL = "/api/settings?scope=global";
const nodes = ["monero", "tari", "litecoin", "dogecoin", "bitcoincash"];
const usage = { hostStats: true, settings: { computer_stats: true, tower_labels: true } };

flow("The usage panel stacks above every tower and its label", { nodes, ...usage }, async ({ page }) => {
  await page.waitVisible("#host-stats");
  await page.waitFor(() => document.querySelectorAll(".node-choice").length > 0 && [...document.querySelectorAll(".node-choice")].some((choice) => Number(choice.style.zIndex) > 5));
  const got = await page.evaluate(() => {
    const panel = document.getElementById("host-stats");
    const towers = [...document.querySelectorAll(".node-choice")].map((choice) => Number(choice.style.zIndex) || 0);
    return { panel: Number(getComputedStyle(panel).zIndex), tower: Math.max(...towers), sameLayer: panel.parentElement === document.querySelector(".node-choice").parentElement };
  });
  assert.ok(got.sameLayer, "the panel and the towers share one stacking context");
  assert.ok(got.panel > got.tower, `panel z-index ${got.panel} is not above tower z-index ${got.tower}`);
});

flow("Minimize shrinks the usage panel to a titled bar and restores it", { nodes, ...usage }, async ({ dash, page }) => {
  await page.waitVisible("#host-stats [data-host-pies]");
  await page.click("[data-host-minimize]");
  const bar = () => page.evaluate(() => {
    const panel = document.getElementById("host-stats");
    const box = (selector) => panel.querySelector(selector).getBoundingClientRect();
    const shown = (selector) => getComputedStyle(panel.querySelector(selector)).display !== "none";
    return {
      minimized: panel.hasAttribute("data-minimized"),
      height: panel.getBoundingClientRect().height,
      title: shown(".host-stats-title") ? panel.querySelector(".host-stats-title").textContent : "",
      body: ["[data-host-health]", "[data-host-line]", "[data-host-disk]", "[data-host-pies]"].some(shown),
      buttonsLeft: box("[data-host-close]").right <= box(".host-stats-title").left && box("[data-host-minimize]").right <= box(".host-stats-title").left,
      expanded: panel.querySelector("[data-host-minimize]").getAttribute("aria-expanded"),
    };
  });
  let got = await bar();
  assert.deepEqual([got.minimized, got.title, got.body, got.buttonsLeft, got.expanded], [true, "Node Manager usage", false, true, "false"]);
  assert.ok(got.height < 60, `minimized bar is ${got.height}px tall`);
  await page.evaluate(() => window.dispatchEvent(new CustomEvent("host-stats-data", { detail: { disk_available: true, disk_total_bytes: 1000, disk_free_bytes: 400, stats: { cpus: 4, mem_total_bytes: 2 ** 33, nodes: {}, other: { cpu_pct: 1, mem_bytes: 1 } } } })));
  assert.equal((await bar()).minimized, true, "new stats reopened the minimized panel");
  await reload(page, dash);
  await page.waitFor(() => !document.getElementById("host-stats").hidden);
  assert.equal((await bar()).minimized, true, "minimized does not survive a reload");
  await page.click("[data-host-minimize]");
  got = await bar();
  assert.deepEqual([got.minimized, got.title, got.body, got.expanded], [false, "", true, "true"]);
});

flow("Closing the usage panel turns it off in Settings, and Settings brings it back", { nodes, ...usage }, async ({ dash, page }) => {
  await page.waitVisible("#host-stats");
  await page.click("[data-host-close]");
  await page.waitFor(() => getComputedStyle(document.getElementById("host-stats")).display === "none" && document.body.dataset.computerStats === "0");
  assert.equal(await page.evaluate(() => document.activeElement?.id === "settings-open"), true, "focus did not move to Settings");
  for (let i = 0; i < 200 && page.requestsTo("POST", GLOBAL).length === 0; i++) await sleep(25);
  const [posted] = page.requestsTo("POST", GLOBAL).slice(-1);
  assert.deepEqual(posted.body, { computer_stats: false });
  expectSettings(dash, { computer_stats: false, tower_labels: true });
  await openSettings(page);
  assert.equal(await page.checked("#settings-computer-stats"), false);
  await page.setChecked("#settings-computer-stats", true);
  await save(page, "Settings saved.");
  await page.waitFor(() => getComputedStyle(document.getElementById("host-stats")).display !== "none");
  expectSettings(dash, { computer_stats: true, tower_labels: true });
});
