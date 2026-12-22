// Drives the smoke app in Chromium. Usage: node test.mjs <built web dir> <screenshot dir>
import { createServer } from "node:http";
import { readFile, mkdir } from "node:fs/promises";
import { extname, join } from "node:path";
const { chromium } = await import(process.env.PLAYWRIGHT ?? "playwright-core");

const [dir, shots] = process.argv.slice(2);
await mkdir(shots, { recursive: true });
const types = { ".html": "text/html", ".js": "text/javascript", ".wasm": "application/wasm" };
const server = createServer(async (req, res) => {
  const name = req.url === "/" ? "/index.html" : req.url;
  try {
    const data = await readFile(join(dir, name));
    res.writeHead(200, { "content-type": types[extname(name)] ?? "application/octet-stream" }).end(data);
  } catch { res.writeHead(404).end(); }
}).listen(0, "127.0.0.1");
await new Promise(r => server.on("listening", r));
const url = `http://127.0.0.1:${server.address().port}/`;
const browser = await chromium.launch(process.env.CHROME ? { executablePath: process.env.CHROME } : { channel: "chrome" });

let failed = 0;
async function scenario(name, options, run) {
  const context = await browser.newContext({ viewport: { width: 420, height: 480 }, permissions: ["clipboard-read", "clipboard-write"], ...options });
  const page = await context.newPage();
  const seen = {};
  let ready = false;
  page.on("console", m => {
    const t = m.text(), at = t.match(/^smoke (\w+)=(.*)$/);
    if (at) seen[at[1]] = JSON.parse(at[2]);
    else if (t === "smoke ready") ready = true;
    else if (!t.includes("favicon") && !t.includes("404")) { console.log(`${name}: console: ${t}`); if (m.type() === "error") failed++; }
  });
  page.on("pageerror", e => { console.log(`${name}: ${e}`); failed++; });
  const until = async (what, ok) => {
    for (let i = 0; i < 100; i++) { if (ok()) return console.log(`ok   ${name}: ${what}`); await page.waitForTimeout(50); }
    failed++; console.log(`FAIL ${name}: ${what}; saw ${JSON.stringify(seen)}`);
  };
  await page.goto(url);
  await until("starts", () => ready);
  await run({ page, seen, until, context });
  await page.waitForTimeout(400);
  await page.screenshot({ path: join(shots, `web-${name}.png`) });
  await context.close();
}

const button = [60, 28], one = [200, 72], many = [200, 125], list = [200, 330];
await Promise.all([
  scenario("mouse", { colorScheme: "light" }, async ({ page, seen, until }) => {
    const mod = process.platform === "darwin" ? "Meta" : "Control";
    await until("is light", () => seen.dark === "false");
    await page.mouse.click(...button);
    await until("click", () => seen.clicks === "1");
    await page.mouse.click(...one);
    await page.keyboard.type("Hello wörld");
    await until("typing", () => seen.one === "Hello wörld");
    await page.keyboard.press("Backspace");
    await until("backspace", () => seen.one === "Hello wörl");
    await page.keyboard.press(`${mod}+a`);
    await page.keyboard.press(`${mod}+c`);
    await page.mouse.click(...many);
    await page.keyboard.press(`${mod}+v`);
    await until("copy and paste", () => seen.many === "Hello wörl");
    await page.keyboard.press("Enter");
    await page.keyboard.type("x");
    await until("new line", () => seen.many === "Hello wörl\nx");
    await page.keyboard.press("Tab");
    const cdp = await page.context().newCDPSession(page);
    await page.mouse.click(...one);
    await page.keyboard.press("End");
    await cdp.send("Input.imeSetComposition", { text: "にほ", selectionStart: 2, selectionEnd: 2 });
    await page.waitForTimeout(200);
    await page.screenshot({ path: join(shots, "web-compose.png") });
    await cdp.send("Input.insertText", { text: "日本" });
    await until("input method", () => seen.one === "Hello wörl日本");
    await cdp.send("Input.imeSetComposition", { text: "ご", selectionStart: 1, selectionEnd: 1 });
    await page.waitForTimeout(100);
    await page.mouse.click(...many);
    await page.waitForTimeout(200);
    await until("click away while composing", () => seen.one === "Hello wörl日本ご" && seen.many === "Hello wörl\nx");
    await page.mouse.move(...list);
    await page.mouse.wheel(0, 640);
    await until("wheel", () => +seen.top > 10);
    await page.setViewportSize({ width: 500, height: 600 });
    await until("resize", () => seen.size === "500x600");
    await page.emulateMedia({ colorScheme: "dark" });
    await until("turns dark", () => seen.dark === "true");
  }),
  scenario("touch", { colorScheme: "dark", hasTouch: true, isMobile: true, deviceScaleFactor: 2 }, async ({ page, seen, until }) => {
    await page.touchscreen.tap(...button);
    await until("tap", () => seen.clicks === "1");
    await page.touchscreen.tap(...one);
    const cdp = await page.context().newCDPSession(page);
    await cdp.send("Input.insertText", { text: "phone" });
    await until("soft keyboard", () => seen.one === "phone");
    const hold = async (x, y) => {
      await cdp.send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: [{ x, y }] });
      await page.waitForTimeout(700);
      await page.screenshot({ path: join(shots, "web-menu.png") });
      await cdp.send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] });
    };
    await hold(30, one[1]);
    await page.touchscreen.tap(80, one[1] - 40); // Copy
    await page.touchscreen.tap(...many);
    await hold(...many);
    await page.touchscreen.tap(30, 68); // Paste
    await until("edit menu", () => seen.many === "phone");
    const touch = (type, y) => cdp.send("Input.dispatchTouchEvent", { type, touchPoints: type === "touchEnd" ? [] : [{ x: list[0], y }] });
    await touch("touchStart", 440);
    for (let y = 430; y >= 250; y -= 20) { await touch("touchMove", y); await page.waitForTimeout(8); }
    await touch("touchEnd");
    await page.waitForTimeout(30);
    const at = +seen.top;
    await until("swipe", () => +seen.top >= 2);
    await until("glides on", () => +seen.top > at + 3);
    if (seen.clicks !== "1") { failed++; console.log("FAIL touch: the swipe pressed something"); }
  }),
]);
await browser.close();
server.close();
if (failed) { console.log(`${failed} failed`); process.exit(1); }
