// Optional UI regression: use a local Edge and a prebuilt dist, with no desktop IPC.
const { chromium } = require(process.env.PLAYWRIGHT_CORE || "playwright-core");
const assert = require("node:assert/strict");
const path = require("node:path");
async function run() {
  const browser = await chromium.launch({ channel: "msedge" });
  try {
    const page = await browser.newPage({
      viewport: { width: 850, height: 560 },
    });
    page.setDefaultTimeout(4000);
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    await page.route("**/*", (route) => {
      const u = new URL(route.request().url());
      if (u.origin !== "http://app.test") return route.abort();
      return route.fulfill({
        path: path.join(
          __dirname,
          "../dist",
          u.pathname.slice(1) || "index.html",
        ),
      });
    });
    await page.addInitScript(() => {
      window.step = 0;
      window.reads = 0;
      window.mode = "watch";
      const interval = window.setInterval;
      window.setInterval = (fn, ms, ...args) => {
        if (ms !== 1500) return interval(fn, ms, ...args);
        window.poll = fn;
        return 1;
      };
      window.mygo = {
        callWith: async (method) => {
          switch (method) {
            case "Manager.Rows":
              return Array.from({ length: 18 }, (_, i) => ({
                task: {
                  id: String(i),
                  group: "Demo",
                  name: "Demo " + i,
                  mode: i === 0 ? window.mode : "watch",
                  auto: false,
                  command: "Demo" + i,
                  health: i === 17 ? "" : "8000",
                  update: "",
                },
                checked: "12:30:0" + Math.floor(window.step / 2),
                pid: 0,
                usage: "",
                result: "",
                state: i === 2 && window.step === 2 ? "离线" : "在线",
                health:
                  i === 2 && window.step === 2 ? "HTTP 无响应" : "HTTP 正常",
              }));
            case "Manager.Log":
              window.reads++;
              return "line\n".repeat(150 + window.step);
            case "Manager.Overview":
              return {
                cpu: 12,
                memory: 34,
                policy: {},
                supply: "AC",
                host: "Demo",
                uptime: "1h",
              };
            case "Manager.Startup":
              return false;
            case "Manager.LLMDir":
              return "";
            default:
              throw Error("Unexpected desktop call: " + method);
          }
        },
      };
    });
    await page.goto("http://app.test/");
    await page.waitForSelector("#summary .line");
    for (const [tab, list] of [
      ["home", "summary"],
      ["tasks", "list"],
    ]) {
      await page.click("#" + tab + "Tab");
      const result = await page.evaluate(async (id) => {
        const rows = document.getElementById(id).children;
        const button = rows[7].querySelector("button");
        button.focus();
        button.scrollIntoView({ block: "center" });
        const positions = [];
        for (const step of [0, 1, 2, 3, 4]) {
          window.step = step;
          window.poll();
          await new Promise((resolve) =>
            requestAnimationFrame(() => requestAnimationFrame(resolve)),
          );
          positions.push({
            y: rows[7].getBoundingClientRect().top,
            scroll: scrollY,
            focused: document.activeElement === button,
            time: rows[0].innerText.includes("12:30:0" + Math.floor(step / 2)),
            offline: rows[2].innerText.includes("离线"),
            overflow:
              document.documentElement.scrollWidth >
              document.documentElement.clientWidth,
          });
        }
        return positions;
      }, list);
      for (const [i, r] of result.entries())
        assert.deepEqual(r, {
          y: result[0].y,
          scroll: result[0].scroll,
          focused: true,
          time: true,
          offline: i === 2,
          overflow: false,
        });
      console.log(
        tab,
        "5 refreshes: stable position, focus, health and timestamp",
      );
    }
    assert.equal(await page.isDisabled("#startGroup"), true);
    assert.equal(
      await page.isDisabled("#list article:last-child button:first-child"),
      true,
    );
    await page.evaluate(() => {
      window.mode = "service";
      window.poll();
    });
    await page.waitForSelector("#startGroup:enabled");
    await page.fill("#search", "Demo 1");
    assert.equal(await page.isDisabled("#startGroup"), true);
    await page.fill("#search", "");
    await page
      .locator("#list article")
      .nth(1)
      .getByText("日志", { exact: true })
      .click();
    await page.waitForFunction(() => window.reads > 0);
    await page.click("#logsTab");
    await page.waitForFunction(
      () => document.getElementById("logView").scrollTop > 0,
    );
    const stats = await page.evaluate(async () => {
      const v = document.getElementById("logView");
      v.scrollTop = 40;
      const before = window.reads;
      window.step++;
      window.poll();
      await new Promise((resolve) =>
        requestAnimationFrame(() => requestAnimationFrame(resolve)),
      );
      return [v.scrollTop, window.reads - before, v.innerText.includes("line")];
    });
    assert.deepEqual(stats, [40, 1, true]);
    assert.deepEqual(errors, []);
    console.log(
      "Batch filtering, missing endpoint, log scroll and single read: OK",
    );
  } finally {
    await browser.close();
  }
}
run().catch((e) => {
  console.error(e);
  process.exitCode = 1;
});
