// Tests the browser extension's hand-over with a pretend browser and FasterNet:
//   node scripts/extension-test.mjs
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import vm from "node:vm";

const code = readFileSync(new URL("../extensions/fasternet-turbo/background.js", import.meta.url), "utf8")
  .replace(/WAIT_MS = \d+/, "WAIT_MS = 1200");

async function run({ running = true, post = 200, tasks = [], config = {}, item = {}, pauseFails = false }) {
  const did = [], said = [];
  let created;
  const on = set => ({ addListener: f => set?.(f) });
  const chrome = {
    runtime: { onInstalled: on() },
    contextMenus: { onClicked: on() },
    storage: { local: { get: async () => ({ interceptExtensions: ["zip"], minSizeMB: 1, ...config }) } },
    cookies: { getAll: async () => [{ name: "a", value: "1" }] },
    notifications: { create: n => said.push(n.title) },
    downloads: {
      onCreated: on(f => created = f),
      pause: async () => { if (pauseFails) throw new Error("done"); did.push("pause"); },
      ...Object.fromEntries(["resume", "cancel", "erase"].map(k => [k, async () => { did.push(k); }]))
    }
  };
  let polls = 0;
  const fetch = async (url, options) => {
    if (!running) throw new TypeError("Failed to fetch");
    const reply = (status, body) => ({ ok: status < 300, status, json: async () => body, text: async () => String(body) });
    if (url.endsWith("/ping")) return reply(200, {});
    if (url.endsWith("/download")) { const body = JSON.parse(options.body); did.push("send " + body.cookies + (body.referrer ? " from " + body.referrer : "")); return reply(post, post < 300 ? { id: "t", filename: "f.zip" } : "refused"); }
    if (tasks[polls] === "gone") throw new TypeError("Failed to fetch");
    return reply(200, [{ id: "t", ...tasks[Math.min(polls++, tasks.length - 1)] }]);
  };
  vm.runInNewContext(code, { chrome, fetch, URL, AbortSignal, setTimeout, console, TypeError });
  await created({ id: 1, url: "https://x.example/f.zip?k=1", state: "in_progress", filename: "", totalBytes: -1, ...item });
  return { did: did.join(","), said: said.join() };
}

const wait = { status: "probing", done_bytes: 0 }, good = { status: "downloading", done_bytes: 9 };
const kept = "pause,send a=1,resume", instead = "Your browser is downloading it instead";
const cases = {
  "FasterNet closed": [{ running: false }, "", ""],
  "taken over": [{ tasks: [wait, { status: "downloading", done_bytes: 0 }, good] }, "pause,send a=1,cancel,erase", "FasterNet is downloading it"],
  "small file finished at once": [{ tasks: [{ status: "completed", done_bytes: 0 }] }, "pause,send a=1,cancel,erase", "FasterNet is downloading it"],
  "FasterNet refuses": [{ post: 403 }, kept, instead],
  "site refuses FasterNet": [{ tasks: [wait, { status: "error", error: "403" }] }, kept, instead],
  "FasterNet closes meanwhile": [{ tasks: [wait, "gone"] }, kept, instead],
  "site never answers": [{ tasks: [wait] }, kept, instead],
  "browser was faster": [{ pauseFails: true }, "", ""],
  "switched off": [{ config: { autoIntercept: false } }, "", ""],
  "not a wanted file": [{ item: { url: "https://x.example/a.html" } }, "", ""],
  "big unknown file": [{ item: { url: "https://x.example/get", totalBytes: 9e6 }, tasks: [good] }, "pause,send a=1,cancel,erase", "FasterNet is downloading it"],
  "2 MB file": [{ item: { url: "https://x.example/get", totalBytes: 2e6 }, tasks: [good] }, "pause,send a=1,cancel,erase", "FasterNet is downloading it"],
  "tiny file": [{ item: { url: "https://x.example/get", totalBytes: 2e5 } }, "", ""],
  "page it came from": [{ item: { referrer: "https://x.example/page" }, tasks: [good] }, "pause,send a=1 from https://x.example/page,cancel,erase", "FasterNet is downloading it"],
  "page's own data": [{ item: { url: "blob:https://x.example/1" } }, "", ""],
};
await Promise.all(Object.entries(cases).map(async ([name, [setup, did, said]]) => assert.deepEqual(await run(setup), { did, said }, name)));
console.log(`extension: ${Object.keys(cases).length} cases ok`);
