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
        on: (name, fn) => {
          window[name] = fn;
          return () => {};
        },
        callWith: async (method, args) => {
          switch (method) {
            case "Manager.History":
              return "";
            case "Manager.VersionStatus":
              return {
                policy: {
                  mode: "idle",
                  hours: 6,
                  windowsPort: "30141",
                  wslPort: "30142",
                  distro: "Ubuntu",
                  scoop: true,
                },
                plan: {
                  ready: true,
                  adapter: true,
                  independent: true,
                  running: false,
                  last: "2026-12-12 10:00:00",
                  next: "2026-12-14 10:00:00",
                  result: 1,
                },
                checking: false,
                activity: "Windows Pi Web：运行 1　·　WSL Pi Web：空闲",
                retryAt: window.installs ? 0 : Math.floor(Date.now()/1000)+900,
                pending: !!window.installs,
                checked: (Date.now() / 1000) | 0,
                notice: "",
                details: "",
                outcome: "",
                products: [
                  ...["Windows", "WSL · Ubuntu"].flatMap((group) => [
                    {
                      group,
                      name: "Pi CLI",
                      installed: "1.10.0",
                      running: "",
                      latest: "1.10.0",
                      status: "已是最新",
                      source: "npm",
                      upgrade: false,
                    },
                    {
                      group,
                      name: "Pi Web",
                      installed: "0.22.1",
                      running: "0.22.1",
                      latest: "0.22.2",
                      status: "可更新",
                      source: "npm",
                      upgrade: true,
                    },
                  ]),
                  {
                    group: "Scoop",
                    name: "demo",
                    installed: "1.0.0",
                    running: "",
                    latest: "1.1.0",
                    status: "可更新",
                    source: "本机 bucket",
                    upgrade: true,
                  },
                ],
              };
            case "Manager.StartPiUpdate":
              window.installs = (window.installs || 0) + 1;
              return;
            case "Manager.Distros":
              return ["Ubuntu", "Debian"];
            case "Manager.Pick":
              return "C:\\Demo Folder\\Tool.exe";
            case "Manager.Schedules":
              return [
                { name: "Wake Demo", demand: true },
                { name: "Disabled", demand: false },
              ];
            case "Manager.CheckEndpoint":
              return "端口在线";
            case "Manager.Save":
              window.saved = args[0];
              return;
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
                memoryText: "5.4 / 16 GB",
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
    const shot = async (name) => {
      if (process.env.WP_SCREEN)
        await page.screenshot({
          path: path.join(process.env.WP_SCREEN, name + ".png"),
        });
    };
    await page.click("#homeTab");
    await page.click("#quickAdd");
    await shot("wp-choice");
    await page.click("#fromApp");
    await shot("wp-app");
    assert.equal(await page.isVisible("#command"), false);
    assert.equal(await page.inputValue("#name"), "Tool");
    await page.click("#save");
    await page.waitForFunction(() => window.saved?.mode === "native");
    assert.equal(
      await page.evaluate(() => window.saved.command),
      '"C:\\Demo Folder\\Tool.exe"',
    );
    await page.click("#add");
    await page.click("#fromWatch");
    await page.fill("#name", "Local");
    await page.fill("#health", "9876");
    await page.click("#probe");
    await page.waitForSelector("#probeResult:not(:empty)");
    await shot("wp-watch");
    await page.click("#save");
    await page.waitForFunction(() => window.saved?.mode === "watch");
    assert.equal(await page.evaluate(() => window.saved.command), "");
    await page.click("#add");
    await page.click("#fromWatch");
    await page.fill("#name", "Wake");
    await page.fill("#health", "9877");
    await page.check("#auto");
    await page.waitForSelector("#plans option", { state: "attached" });
    assert.equal(await page.locator("#plans option").count(), 1);
    await page.fill("#plan", "Wake Demo");
    await page.click("#save");
    await page.waitForFunction(() => window.saved?.auto === true);
    await page.click("#add");
    await page.click("#fromWSL");
    await page.selectOption("#distro", "Debian");
    await page.selectOption("#wslKind", "service");
    assert.match(await page.inputValue("#command"), /Debian.*sleep infinity/);
    await page.click("#cancel");
    await page.evaluate(() => window.taskFiles(["C:\\Test\\Run.ps1"]));
    assert.equal(await page.inputValue("#name"), "Run");
    assert.equal(await page.isVisible("#command"), false);
    await page.click("#cancel");
    await page.click("#add");
    await page.click("#fromScript");
    assert.equal(await page.isVisible("#command"), true);
    await page.fill("#name", "Demo 1");
    await page.fill("#command", "echo hello");
    await page.click("#save");
    await page.waitForSelector("#error:not(:empty)");
    await page.fill("#name", "Other");
    await page.fill("#command", "Demo1");
    await page.click("#save");
    await page.click("#no");
    assert.equal(await page.isVisible("#editor"), true);
    await page.click("#cancel");
    console.log(
      "New task chooser, EXE, passive/active watch, WSL, drop, duplicate guard: OK",
    );
    await page.click("#updatesTab");
    await page.waitForSelector("#versions .available");
    await page.waitForTimeout(100);
    await shot("wp-updates");
    assert.equal(await page.locator("#versions .available").count(), 2);
    assert.equal(await page.isVisible("#scoopList"), false);
    assert.match(await page.innerText("#idleInfo"), /运行 1.*WSL Pi Web：空闲/);
    assert.match(await page.innerText("#retryInfo"), /按组件判断.*最早重试/);
    await page.click("#installStack");
    await page.click("#no");
    assert.equal(await page.evaluate(() => window.installs || 0), 0);
    await page.click("#installStack");
    await page.click("#yes");
    await page.waitForFunction(()=>window.installs===1);
    await page.waitForSelector("#installStack:disabled");
    assert.equal(await page.evaluate(() => window.installs), 1);
    console.log("Version groups, confirmation, single stack request: OK");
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
