// UI characterization: drives two real cove nodes through a headless Chromium
// (fake mic/camera) and prints normalized DOM snapshots.
//   PW=<dir with playwright> node ui-judge.mjs <binA> <binB>
import { spawn } from "node:child_process";
import { mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { createRequire } from "node:module";
const require = createRequire(process.env.PW + "/");
const { chromium } = require("playwright");

const out = [];
const seen = new Map();
const norm = (s) =>
  s
    .replace(/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/g, (m) => idOf("uuid", m))
    .replace(/\b[0-9a-f]{32,48}\b/g, (m) => idOf("hex", m))
    .replace(/blob:http:\/\/[^"')\s]+/g, "blob:<url>")
    .replace(/\b\d{1,2}:\d{2}(:\d{2})?(\s?[AP]M)?\b/gi, "<time>")
    .replace(/index-[\w-]+\.(js|css)/g, "index-<hash>.$1")
    .replace(/\bkey=[^&"\s]+/g, "key=<key>")
    .replace(/ring-2 ring-ok shadow-\[0_0_0_3px_rgba\(115,168,139,0\.3\),0_18px_40px_rgba\(0,0,0,0\.5\)\]/g, "ring-white/10 shadow-[0_18px_40px_rgba(0,0,0,0.5)]")
    .replace(/ pulse-soft/g, "")
    .replace(/<option value="[0-9a-f]{64}"/g, '<option value="<device>"')
    .replace(/(transition-\[width\] duration-100) bg-\w+" style="width: [\d.]+%;"/g, '$1 <level>"');
function idOf(k, m) {
  const key = k + m;
  if (!seen.has(key)) seen.set(key, `<${k}${seen.size + 1}>`);
  return seen.get(key);
}

function start(bin, name, port) {
  const dir = mkdtempSync(join(tmpdir(), "cove-ui-" + name));
  const p = spawn(bin, [], {
    env: { PATH: "/nonexistent", HOME: dir, COVE_ADDR: "127.0.0.1:" + port, COVE_DATA: dir, COVE_ANNOUNCE: "127.0.0.1:" + port },
  });
  return new Promise((res) => {
    let buf = "";
    p.stderr.on("data", (d) => {
      buf += d;
      const m = buf.match(/UI key:\s+(\S+)/);
      if (m && !p.key) {
        p.key = m[1];
        res({ p, port, key: m[1] });
      }
    });
  });
}
const api = async (n, method, path, body) => {
  const r = await fetch(`http://127.0.0.1:${n.port}${path}`, {
    method,
    headers: { "X-Cove-Key": n.key, "Content-Type": "application/json" },
    body: body ? JSON.stringify(body) : undefined,
  });
  return r.status === 204 ? null : r.json();
};

const png = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGP4z8DwHwAFAAH/q842iQAAAABJRU5ErkJggg==",
  "base64",
);

async function snap(page, label) {
  await page.waitForTimeout(600);
  // drop volatile talking-indicator state (fake mic beeps) before snapshotting
  const html = await page.evaluate(() => {
    const r = document.getElementById("root").cloneNode(true);
    r.querySelectorAll("video").forEach((v) => v.removeAttribute("src"));
    return r.outerHTML;
  });
  out.push(`### ${label}\n` + norm(html).replace(/></g, ">\n<"));
}

const A = await start(process.argv[2], "A", 18491);
const B = await start(process.argv[3], "B", 18492);
let browser;
try {
  await api(A, "POST", "/api/identity", { name: "alice" });
  await api(B, "POST", "/api/identity", { name: "bob" });
  await api(A, "POST", "/api/friends", { addr: "127.0.0.1:18492" });
  await api(A, "POST", "/api/channels", { name: "general" });
  await new Promise((r) => setTimeout(r, 800));

  browser = await chromium.launch({
    args: ["--use-fake-ui-for-media-stream", "--use-fake-device-for-media-stream", "--autoplay-policy=no-user-gesture-required", "--auto-select-desktop-capture-source=Entire screen"],
  });
  const mk = async (n) => {
    const ctx = await browser.newContext({ viewport: { width: 1280, height: 800 }, permissions: ["microphone", "camera"] });
    const page = await ctx.newPage();
    page.on("pageerror", (e) => out.push("PAGEERROR " + norm(String(e))));
    return { ctx, page, n };
  };
  const a = await mk(A), b = await mk(B);

  // key gate without a key, then with a wrong one
  await a.page.goto(`http://127.0.0.1:${A.port}/`);
  await snap(a.page, "keygate");
  await a.page.goto(`http://127.0.0.1:${A.port}/?key=${A.key}`);
  await b.page.goto(`http://127.0.0.1:${B.port}/?key=${B.key}`);
  await a.page.waitForSelector('[aria-label="Message input"], [aria-label="Settings"]');
  await snap(a.page, "A home");
  await a.page.getByText("general").first().click();
  await b.page.getByText("general").first().click();
  await snap(a.page, "A general empty");

  // text messages
  const inputA = a.page.getByLabel("Message input"), inputB = b.page.getByLabel("Message input");
  await inputA.fill("hello bob");
  await snap(b.page, "B sees nothing yet");
  await inputA.press("Enter");
  await b.page.getByText("hello bob").waitFor();
  await inputB.fill("typing…");
  await a.page.waitForTimeout(300);
  await snap(a.page, "A sees B typing");
  await inputB.fill("");
  await inputB.fill("hi alice");
  await inputB.press("Enter");
  await a.page.getByText("hi alice").waitFor();
  await snap(a.page, "A after exchange");
  await snap(b.page, "B after exchange");

  // image + file attachment
  await a.page.locator('input[type="file"]').setInputFiles([
    { name: "pic.png", mimeType: "image/png", buffer: png },
  ]);
  await snap(a.page, "A staged attachment");
  await inputA.press("Enter");
  await b.page.locator("img").first().waitFor();
  await b.page.waitForTimeout(500);
  await snap(b.page, "B received image");
  await a.page.locator('input[type="file"]').setInputFiles([{ name: "notes.txt", mimeType: "text/plain", buffer: Buffer.from("hello file") }]);
  await inputA.press("Enter");
  await b.page.getByText("notes.txt").waitFor();
  await snap(b.page, "B received file");
  await b.page.locator("img").first().click();
  await snap(b.page, "B lightbox");
  await b.page.keyboard.press("Escape");

  // long history: scrolled-up reading position, unread bar, scroll-to-latest
  for (let i = 0; i < 30; i++) {
    await inputB.fill(`filler ${i}`);
    await inputB.press("Enter");
  }
  await a.page.getByText("filler 29").waitFor();
  await a.page.waitForTimeout(500);
  await snap(a.page, "A long history at bottom");
  await a.page.locator("div.overflow-y-auto.px-5").evaluate((el) => { el.scrollTop = 0; });
  await a.page.waitForTimeout(400);
  await snap(a.page, "A scrolled to top");
  await inputB.fill("unread ping");
  await inputB.press("Enter");
  await a.page.getByText("unread ping").waitFor();
  await snap(a.page, "A unread bar");
  await a.page.getByText(/1 new message/).click();
  await a.page.waitForTimeout(1200);
  await snap(a.page, "A after unread click");
  await a.page.getByLabel("Message input").fill("line1");
  await a.page.getByLabel("Message input").press("Shift+Enter");
  await a.page.getByLabel("Message input").type("line2");
  await snap(a.page, "A multiline composer");
  await a.page.getByLabel("Message input").fill("");

  // DM
  await b.page.getByText("alice").first().click();
  await snap(b.page, "B DM empty");

  // settings
  await a.page.getByLabel("Settings").click();
  await snap(a.page, "A settings");
  await a.page.getByRole("switch", { name: "Noise suppression" }).click();
  await a.page.getByLabel("Talking sensitivity threshold").fill("0.05");
  await snap(a.page, "A settings toggled");
  await a.page.getByLabel("Friend address").fill("127.0.0.1:1");
  await a.page.getByLabel("Add friend by address").click();
  await a.page.waitForTimeout(800);
  await snap(a.page, "A add friend error");
  await a.page.getByLabel("Scan the tailnet for cove nodes").click();
  await a.page.waitForTimeout(800);
  await snap(a.page, "A scan error");
  await a.page.keyboard.press("Escape");
  await a.page.reload();
  await a.page.waitForSelector('[aria-label="Settings"]');

  // calls
  await a.page.getByText("general").first().click();
  await a.page.getByRole("button", { name: /Call/ }).first().click();
  await a.page.getByLabel("Leave call").waitFor();
  await snap(a.page, "A in call alone");
  await b.page.getByText("general").first().click();
  await b.page.getByRole("button", { name: /Join call/ }).first().click();
  await b.page.getByLabel("Leave call").waitFor();
  await a.page.waitForTimeout(2500);
  await snap(a.page, "A in call with B");
  await snap(b.page, "B in call with A");
  await a.page.getByLabel("Mute microphone").click();
  await snap(a.page, "A muted");
  await a.page.getByLabel("Turn camera on").click();
  await a.page.waitForTimeout(1500);
  await snap(a.page, "A camera on");
  await b.page.waitForTimeout(500);
  await snap(b.page, "B sees A video");
  await a.page.getByLabel("Maximize").first().click();
  await snap(a.page, "A maximized tile");
  await a.page.getByLabel("Restore size").first().click();
  // floating-window gestures, volume popover, dock drag, screen share
  const drag = async (page, loc, dx, dy) => {
    const box = await loc.boundingBox();
    const x = box.x + box.width / 2, y = box.y + box.height / 2;
    await page.mouse.move(x, y);
    await page.mouse.down();
    await page.mouse.move(x + dx / 2, y + dy / 2, { steps: 4 });
    await page.mouse.move(x + dx, y + dy, { steps: 4 });
    await page.mouse.up();
  };
  const headers = a.page.locator('[title="Drag to move · double-click to maximize"]');
  await drag(a.page, headers.nth(1), -260, 140);
  await snap(a.page, "A dragged peer tile");
  await drag(a.page, a.page.locator(".cursor-nwse-resize").nth(1), 60, 40);
  await snap(a.page, "A resized peer tile");
  await drag(a.page, a.page.locator(".cursor-ew-resize").nth(0), -30, 0);
  await drag(a.page, a.page.locator(".cursor-ns-resize").nth(0), 0, 20);
  await snap(a.page, "A edge-resized self tile");
  await headers.nth(0).dblclick();
  await snap(a.page, "A dblclick maximize");
  await headers.nth(0).dblclick();
  await snap(a.page, "A restored after dblclick");
  await a.page.getByLabel("Audio for bob").dispatchEvent("click");
  await snap(a.page, "A volume popover");
  await a.page.getByLabel("Volume for bob").fill("1.5");
  await snap(a.page, "A volume 150");
  await a.page.getByLabel("Mute bob").click();
  await snap(a.page, "A peer muted");
  await a.page.keyboard.press("Escape");
  await snap(a.page, "A popover closed");
  await drag(a.page, a.page.locator('[title="Drag to move the dock"]'), 200, -150);
  await snap(a.page, "A dock dragged");
  await a.page.getByLabel("Share screen").click();
  await a.page.waitForTimeout(1500);
  await snap(a.page, "A screen share attempt");
  await b.page.waitForTimeout(500);
  await snap(b.page, "B during A share attempt");
  const stop = a.page.getByLabel("Stop screen share");
  if (await stop.count()) await stop.click();
  await snap(a.page, "A after share");
  await a.page.getByLabel("Mute everyone").click();
  await snap(a.page, "A all muted");
  await a.page.getByLabel("Leave call").click();
  await a.page.waitForTimeout(500);
  await snap(a.page, "A after leaving");
  await snap(b.page, "B after A left");
  await a.page.getByLabel("Settings").click();
  await a.page.getByLabel("Remove bob").click();
  await a.page.waitForTimeout(800);
  await snap(a.page, "A friend removed");
} catch (e) {
  out.push("SCRIPT ERROR " + norm(String(e)).split("\n")[0]);
} finally {
  await browser?.close();
  A.p.kill();
  B.p.kill();
}
console.log(out.join("\n"));
