// Pages from tools/canvas have to work here: comms is where they are kept and
// read on other devices. So this publishes real ones and opens them.
import { afterAll, beforeAll, describe, expect, test } from "bun:test";
import { mkdtemp, readdir, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { findBrowser, openBrowser } from "../../../tests/browser.mjs";
import { FileBucket, noAssets, SqliteD1 } from "../src/adapters.js";
import { createApp } from "../src/api.js";

const API_KEY = "test-bootstrap-key";
const local = (path) => fileURLToPath(new URL(path, import.meta.url));
const canvas = (...args) => Bun.spawnSync([local("../../canvas/canvas"), ...args], { cwd: local("../../..") });
const EXAMPLES = (await readdir(local("../../canvas/examples"))).map((name) => name.replace(".canvas", ""));

let directory;
let db;
let server;
const published = new Map();

beforeAll(async () => {
  directory = await mkdtemp(join(tmpdir(), "comms-canvas-"));
  db = new SqliteD1(join(directory, "postplan.sqlite"));
  await db.exec(await Bun.file(local("../migrations/0001_initial.sql")).text());
  const env = { ASSETS: noAssets, DB: db, DRAFTS: new FileBucket(join(directory, "drafts")), POSTPLAN_BOOTSTRAP_API_KEY: API_KEY };
  const app = createApp();
  server = Bun.serve({ port: 0, hostname: "127.0.0.1", fetch: (request) => app.fetch(request, env, { waitUntil() {}, passThroughOnException() {} }) });
  for (const name of EXAMPLES) {
    const drawn = canvas("draw", local(`../../canvas/examples/${name}.canvas`), "-o", join(directory, `${name}.html`));
    expect(drawn.stderr.toString()).toBe("");
    const response = await fetch(new URL("/api/uploads", server.url), {
      method: "POST",
      headers: { "content-type": "application/json", authorization: `Bearer ${API_KEY}` },
      body: JSON.stringify({ html: await Bun.file(join(directory, `${name}.html`)).text(), filename: `${name}.html` })
    });
    published.set(name, { status: response.status, ...(await response.json()) });
  }
}, 60_000);

afterAll(async () => {
  await server?.stop(true);
  db?.close();
  await rm(directory, { recursive: true, force: true });
});

const link = (name) => new URL(`/d/${published.get(name).draftId}`, server.url).href;

test.each(EXAMPLES)("the %s page is accepted, and gives back the text it was drawn from", async (name) => {
  expect(published.get(name)).toMatchObject({ status: 201 });
  const copy = join(directory, "copy.html");
  await Bun.write(copy, await (await fetch(link(name))).text());
  expect(canvas("text", copy).stdout.toString()).toBe(canvas("text", join(directory, `${name}.html`)).stdout.toString());
  expect(canvas("text", copy).stdout.toString()).toContain("root = Canvas(");
});

describe.skipIf(!findBrowser())("in a browser", () => {
  test("a published page has its own fonts, and its boxes can be picked", async () => {
    const browser = await openBrowser();
    try {
      const page = await browser.page({ width: 390, height: 800 });
      const fonts = () => page.run(async () => { await document.fonts.ready; return [...document.fonts].map((font) => `${font.family}: ${font.status}`).sort(); });
      await page.go(link("dashboard"));
      expect(await fonts()).toEqual(["Canvas Mono: loaded", "Canvas Sans: loaded"]);
      await page.go(link("architecture"));
      expect(await fonts()).toEqual(["Canvas Mono: loaded"]);
      const details = await page.run(() => {
        const seen = (selector) => [...document.querySelectorAll(selector)].filter((e) => e.getClientRects().length);
        for (const box of seen(".node")) { box.dispatchEvent(new MouseEvent("click", { bubbles: true })); if (seen(".detail").length) break; }
        return seen(".detail").length;
      });
      expect(details).toBe(1);
      expect(page.errors).toEqual([]);
    } finally {
      await browser.close();
    }
  }, 30_000);
});
