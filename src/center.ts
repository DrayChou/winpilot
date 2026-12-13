import {
  Manager as api,
  type Task,
  type Row,
  type ConfigLink,
  type Overview,
} from "./mygo";
import { initUpdates, refreshUpdates } from "./updates";
const el = (id: string) => document.getElementById(id)!;
const input = (id: string) => el(id) as HTMLInputElement;
const select = (id: string) => el(id) as HTMLSelectElement;
export function setText(node: HTMLElement, value: string) {
  if (node.textContent !== value) node.textContent = value;
}
const text = (id: string, s: string) => setText(el(id), s);
export function writeLog(
  view: HTMLElement,
  body: string,
  key: string,
  follow?: boolean,
) {
  const changed = view.dataset.source !== key;
  if (!changed && view.textContent === body) return;
  const top = view.scrollTop,
    atEnd = view.scrollHeight - view.clientHeight - top <= 3;
  view.dataset.source = key;
  setText(view, body);
  view.scrollTop =
    (follow ?? (changed || atEnd)) ? view.scrollHeight : changed ? 0 : top;
}
const sections = [
  "home",
  "tasks",
  "configs",
  "wsl",
  "updates",
  "power",
  "logs",
];
interface Hooks {
  ask: (title: string, detail: string) => Promise<boolean>;
  notify: (v: unknown) => void;
  edit: (t?: Task) => void;
  action: (t: Task, a: string) => Promise<void>;
  refresh: () => Promise<void>;
  draw: () => void;
  loadWSL: () => Promise<void>;
  button: (
    title: string,
    fn: () => void,
    disabled?: boolean,
  ) => HTMLButtonElement;
}
let hooks: Hooks,
  page = "home",
  rows: Row[] = [],
  files: ConfigLink[] = [],
  power: Overview | undefined,
  logSeq = 0,
  batching = false,
  scanID = 0;
const groups: Record<string, string> = {
  "pi-cli-ensure": "Pi CLI",
  "pi-update-daily": "Pi CLI",
  "pi-web-ensure-10m": "Pi Web",
  "pi-wsl-ensure-30m": "WSL · Ubuntu",
  "pi-wsl-keepalive": "WSL · Ubuntu",
  "syncthing-ensure-10m": "Syncthing",
  "local-llm-swap": "Local LLM",
};
export function groupName(name: string) {
  return (
    (Object.hasOwn(groups, name) ? groups[name]! : "") ||
    (/ubuntu/i.test(name)
      ? "WSL · Ubuntu"
      : /pi web/i.test(name)
        ? "Pi Web"
        : /pi cli/i.test(name)
          ? "Pi CLI"
          : /syncthing/i.test(name)
            ? "Syncthing"
            : /local llm/i.test(name)
              ? "Local LLM"
              : "未分组")
  );
}
const group = (t: Task) => t.group || groupName(t.name);
export function visibleTask(t: Task) {
  return (
    (!input("groupFilter").value || group(t) === input("groupFilter").value) &&
    `${t.name} ${t.command}`
      .toLowerCase()
      .includes(input("search").value.toLowerCase())
  );
}
function options(id: string, values: string[], all: string) {
  const box = select(id),
    old = box.value;
  box.replaceChildren(new Option(all, ""));
  for (const v of new Set(values)) box.add(new Option(v, v));
  if (values.includes(old)) box.value = old;
}
function line(
  parent: HTMLElement,
  title: string,
  detail: string,
  ...buttons: HTMLElement[]
) {
  const item = document.createElement("div"),
    body = document.createElement("div"),
    b = document.createElement("b"),
    small = document.createElement("small");
  item.className = "line";
  b.textContent = title;
  small.textContent = detail;
  body.append(b, small);
  item.append(body, ...buttons);
  parent.append(item);
  return item;
}
function inspectTask(id: string) {
  select("logTask").value = id;
  showPage("logs");
}
let definitions = "";
const overviewRows = new Map<string, (r: Row) => void>();
export function renderCenter(data: Row[]) {
  rows = data;
  const key = JSON.stringify(rows.map((r) => r.task));
  if (definitions !== key) {
    options(
      "groupFilter",
      rows.map((r) => group(r.task)),
      "全部分组",
    );
  }
  syncBatchButtons();
  if (definitions === key) {
    for (const r of rows) overviewRows.get(r.task.id)?.(r);
    return;
  }
  definitions = key;
  overviewRows.clear();
  const log = select("logTask"),
    prev = log.value;
  log.replaceChildren();
  for (const r of rows) log.add(new Option(r.task.name, r.task.id));
  if (rows.some((r) => r.task.id === prev)) log.value = prev;
  const summary = el("summary"),
    updates = el("updateRows");
  summary.replaceChildren();
  updates.replaceChildren();
  for (const r of rows) {
    const t = r.task;
    const state = document.createElement("span");
    const health = document.createElement("span"),
      clock = document.createElement("time");
    health.className = "health";
    const actions = document.createElement("div");
    actions.className = "buttons";
    const mode =
      t.mode === "watch"
        ? t.auto
          ? "自动唤醒"
          : "仅监测"
        : t.auto
          ? "自动启动"
          : "手动启动";
    const summaryLine = line(
      summary,
      t.name,
      [group(t), mode].join(" · "),
      state,
      health,
      clock,
      actions,
    );
    summaryLine.querySelector("b")!.title = t.name;
    actions.append(
      ...(t.mode === "watch"
        ? [
            hooks.button("检查", () => hooks.action(t, "check"), !t.health),
            hooks.button(
              "唤醒",
              () => hooks.action(t, "wake"),
              !t.health || !t.command,
            ),
          ]
        : []),
      hooks.button("日志", () => inspectTask(t.id)),
    );
    const update = t.update
      ? hooks.button("立即更新", () => hooks.action(t, "update"))
      : null;
    const detail = update
      ? line(
          updates,
          t.name,
          "",
          hooks.button("日志", () => inspectTask(t.id)),
          update,
        ).querySelector("small")
      : null;
    let previous: Row | undefined,
      lastBatch = false;
    function sync(current: Row) {
      setText(clock, current.checked || "");
      if (
        previous &&
        previous.state === current.state &&
        previous.pid === current.pid &&
        previous.health === current.health &&
        previous.result === current.result &&
        lastBatch === batching
      )
        return;
      previous = current;
      lastBatch = batching;
      setText(state, current.state);
      state.className = /异常|失败|占用|离线|重试暂停/.test(current.state)
        ? "failed"
        : current.pid || current.state === "在线"
          ? "running"
          : "";
      setText(
        health,
        current.health || (current.pid ? `PID ${current.pid}` : "未配置"),
      );
      health.title = current.health || current.result;
      if (update && detail) {
        update.disabled =
          busy(current) || (!!current.pid && t.mode !== "service") || batching;
        setText(
          detail,
          [
            t.daily ? "每天 " + t.daily : "仅手动",
            current.state,
            current.result,
          ]
            .filter(Boolean)
            .join(" · "),
        );
        detail.title = detail.textContent || "";
      }
    }
    overviewRows.set(t.id, sync);
    sync(r);
  }
  if (!rows.length)
    summary.textContent = "暂无任务，添加一条启动命令即可开始。";
  if (!updates.childElementCount) updates.textContent = "还没有配置更新命令。";
  el("serviceHead").hidden = !rows.length;
}
function showFiles() {
  const list = el("fileList"),
    q = input("fileSearch").value.toLowerCase(),
    g = select("serviceFilter").value;
  list.replaceChildren();
  const filtered = files.filter(
    (f) =>
      (!g || f.group === g) &&
      [f.group, f.path, f.label].join(" ").toLowerCase().includes(q),
  );
  for (const name of new Set(filtered.map((f) => f.group))) {
    const h = document.createElement("h2");
    h.textContent = name;
    const ledger = document.createElement("div");
    ledger.className = "ledger";
    list.append(h, ledger);
    for (const f of filtered.filter((f) => f.group === name)) {
      const act = async (a: string) => {
        try {
          if (
            a === "unlink" &&
            !(await hooks.ask("取消关联？", "只移除索引，不删除原文件。"))
          )
            return;
          if (
            (a === "view" || a === "edit") &&
            (f.label.includes("私密") ||
              /models(-store)?\.json$|config\.xml$/i.test(f.path)) &&
            !(await hooks.ask(
              "打开私密配置？",
              "文件可能含有凭据。请确认当前屏幕没有共享。",
            ))
          )
            return;
          if (a === "edit") {
            const { openEditor } = await import("./config-editor");
            await openEditor(f, hooks.ask, loadFiles);
            return;
          }
          await api.configAction(f.path, a);
          if (a === "unlink") await loadFiles();
        } catch (e) {
          hooks.notify(e);
        }
      };
      line(
        ledger,
        f.label + " · " + f.status,
        f.path,
        hooks.button(
          f.path.startsWith("\\\\") ? "预览" : "编辑",
          () => act("edit"),
          f.group === "WinPilot" || !!f.status?.startsWith("未找到"),
        ),
        hooks.button(
          "记事本",
          () => act("view"),
          f.group === "WinPilot" || !!f.status?.startsWith("未找到"),
        ),
        hooks.button("目录", () => act("folder")),
        hooks.button("移除", () => act("unlink")),
      );
    }
  }
  if (!filtered.length) list.textContent = "没有匹配的文件。";
}
export async function relatedConfigs(t: Task) {
  showPage("configs");
  await loadFiles();
  const name = group(t);
  input("fileSearch").value = "";
  select("serviceFilter").value = name;
  if (!select("serviceFilter").value) {
    select("serviceFilter").value = "";
    hooks.notify("暂无同组文件，可用「关联文件」添加到 " + name);
  }
  showFiles();
}
async function loadFiles() {
  files = await api.configs();
  options(
    "serviceFilter",
    files.map((f) => f.group),
    "全部服务 · " + files.length + " 个文件",
  );
  el("knownGroups").replaceChildren(
    ...Array.from(new Set(files.map((f) => f.group)), (v) => new Option(v, v)),
  );
  showFiles();
}
async function scan() {
  const id = ++scanID;
  const list = el("linkedTasks");
  list.replaceChildren();
  text("scheduleNote", "正在核对 Windows 计划任务…");
  try {
    await loadFiles();
    const found = (await api.schedules()).filter((s) =>
      Object.hasOwn(groups, s.name),
    );
    if (id !== scanID) return;
    text(
      "scheduleNote",
      `检测到 ${found.length} 项，原计划继续由 Windows 管理。复制启动动作不会迁移触发器。`,
    );
    for (const s of found) {
      const t = rows.find((r) => r.task.name === s.name);
      line(
        list,
        s.name,
        `${groups[s.name]} · ${s.state} · ${s.triggers}`,
        hooks.button(
          t ? "已添加" : "核对启动动作",
          () =>
            hooks.edit({
              name: s.name,
              id: "",
              group: groupName(s.name),
              priority: 0,
              command:
                `"${s.program}"` + (s.arguments ? " " + s.arguments : ""),
              dir: s.dir,
              mode: "native",
              auto: false,
              delay: 0,
              keep: false,
              health: "",
              update: "",
              daily: "",
              last: "",
              stop: "",
            }),
          !!t || !!s.issue,
        ),
      );
    }
  } catch (e) {
    text("scheduleNote", String(e));
  }
}
function fillPower(v: Overview) {
  input("prevent").checked = v.policy.enabled;
  input("onlyAC").checked = v.policy.acOnly;
  input("display").checked = v.policy.display;
  const d = select("duration");
  d.querySelector('option[value="-1"]')?.remove();
  if (v.policy.until) {
    d.add(new Option("沿用当前截止时间", "-1"));
    d.value = "-1";
  } else d.value = "0";
}
async function overview() {
  const v = await api.overview();
  if (!power) fillPower(v);
  power = v;
  text("machine", `${v.host} · 已开机 ${v.uptime} · ${v.supply}`);
  text("cpu", v.cpu < 0 ? "采样中" : v.cpu + "%");
  text("memory", v.memoryText + " · " + v.memory + "%");
  (el("cpuBar") as HTMLProgressElement).value = Math.max(0, v.cpu);
  (el("memoryBar") as HTMLProgressElement).value = v.memory;
  const state = [
    v.warning ||
      (v.active
        ? "防睡眠生效中"
        : v.policy.enabled
          ? "等待接通电源"
          : "使用系统睡眠策略"),
    v.active && v.policy.display ? "屏幕常亮" : "屏幕可熄灭",
    v.policy.until
      ? "截至 " + new Date(v.policy.until * 1000).toLocaleString()
      : "",
  ]
    .filter(Boolean)
    .join(" · ");
  text("policyLine", state);
  text("powerState", v.supply + " · " + state);
  input("awake").checked = v.policy.enabled;
  input("awake").disabled = false;
}
async function readLogs() {
  const id = ++logSeq,
    task = input("logTask").value,
    q = input("logQuery").value.toLowerCase();
  const raw = task ? await api.log(task) : "";
  if (id !== logSeq || page !== "logs") return;
  const body =
    raw
      .split("\n")
      .filter((s) => s.toLowerCase().includes(q))
      .join("\n") || "暂无匹配输出";
  const view = el("logView");
  writeLog(view, body, JSON.stringify([task, q]));
}
export function refreshCenter() {
  overview().catch(hooks.notify);
  if (page === "logs") readLogs().catch(hooks.notify);
  if (page === "updates") refreshUpdates().catch(hooks.notify);
  if (page === "updates")
    api
      .history()
      .then((s) => text("history", s || "尚无更新记录"))
      .catch(hooks.notify);
}
export function showPage(name: string) {
  page = name;
  for (const p of sections) {
    el(p + "Page").hidden = name !== p;
    el(p + "Tab").setAttribute("aria-pressed", String(p === name));
  }
  if (name === "wsl") hooks.loadWSL();
  if (name === "configs") scan();
  if (name === "power" && power) fillPower(power);
  if (name === "tasks") void hooks.refresh();
  else refreshCenter();
  window.scrollTo(0, 0);
}
function busy(r: Row) {
  return ["停止中", "更新中"].includes(r.state);
}
function eligible(r: Row, action: string) {
  if (busy(r)) return false;
  if (action === "update")
    return !!r.task.update && (!r.pid || r.task.mode === "service");
  return (
    r.task.mode === "service" &&
    visibleTask(r.task) &&
    (action === "start" ? !r.pid && !r.state.startsWith("等待") : !!r.pid)
  );
}
function syncBatchButtons() {
  for (const action of ["start", "stop", "restart", "update"]) {
    const button = input(
      action === "update" ? "batchUpdate" : action + "Group",
    );
    const count = rows.filter((r) => eligible(r, action)).length;
    button.disabled = batching || !count;
    button.title = count
      ? `可操作 ${count} 项`
      : action === "update"
        ? "没有可更新的任务"
        : "仅适用于筛选范围内可操作的后台服务，不影响外部监测项";
  }
}
async function batch(action: string) {
  if (batching) return;
  const targets = rows
    .filter((r) => eligible(r, action))
    .sort((a, b) => a.task.priority - b.task.priority);
  if (!targets.length) {
    hooks.notify("没有符合条件的任务");
    return;
  }
  const verb = (
    { start: "启动", stop: "停止", restart: "重启", update: "更新" } as Record<
      string,
      string
    >
  )[action];
  if (
    !(await hooks.ask(
      `确认${verb} ${targets.length} 项？`,
      targets.map((r) => r.task.name).join("、") +
        "。停止超时会强制结束进程，更新会依次执行。",
    ))
  )
    return;
  batching = true;
  renderCenter(rows);
  const failures: string[] = [];
  try {
    for (const r of targets) {
      try {
        const live = (await api.rows()).find((x) => x.task.id === r.task.id);
        if (
          !live ||
          live.pid !== r.pid ||
          !eligible(live, action) ||
          JSON.stringify(live.task) !== JSON.stringify(r.task)
        )
          throw Error("任务已变化");
        await api.action(r.task.id, action);
        if (action === "update") {
          for (;;) {
            await new Promise((resolve) => setTimeout(resolve, 500));
            const next = (await api.rows()).find(
              (x) => x.task.id === r.task.id,
            );
            if (!next || !busy(next)) {
              if (
                !next ||
                next.result.includes("失败") ||
                next.state === "端口占用"
              )
                failures.push(r.task.name);
              break;
            }
          }
        }
      } catch (e) {
        failures.push(`${r.task.name}: ${e}`);
      }
    }
    hooks.notify(
      failures.length
        ? "未完成：" + failures.join("；")
        : "批量请求已提交，请查看任务状态",
    );
  } finally {
    batching = false;
    renderCenter(rows);
    await hooks.refresh();
  }
}
export function initCenter(h: Hooks) {
  hooks = h;
  initUpdates(h.ask, h.notify);
  for (const name of sections) el(name + "Tab").onclick = () => showPage(name);
  el("manage").onclick = () => showPage("tasks");
  el("quickAdd").onclick = () => h.edit();
  el("goConfigs").onclick = () => showPage("configs");
  el("syncConfig").onclick = scan;
  el("fileSearch").oninput = showFiles;
  el("serviceFilter").onchange = showFiles;
  el("groupFilter").onchange = h.draw;
  const dialog = el("linkDialog") as HTMLDialogElement;
  el("linkFile").onclick = () => {
    input("linkGroup").value = input("serviceFilter").value;
    dialog.showModal();
  };
  el("linkCancel").onclick = () => dialog.close();
  el("linkSelect").onclick = async () => {
    try {
      await api.addConfig(input("linkGroup").value);
      dialog.close();
      await loadFiles();
    } catch (e) {
      dialog.close();
      h.notify(e);
    }
  };
  el("logTask").onchange = () => readLogs().catch(h.notify);
  el("logQuery").oninput = () => readLogs().catch(h.notify);
  for (const a of ["start", "stop", "restart"])
    el(a + "Group").onclick = () => batch(a);
  el("batchUpdate").onclick = () => batch("update");
  el("applyPower").onclick = async () => {
    try {
      const duration = Number(input("duration").value);
      if (
        duration === -1 &&
        (!power?.policy.until || power.policy.until * 1000 < Date.now())
      )
        throw Error("计时已结束，请重新选择时长");
      await api.setPower(
        input("prevent").checked,
        input("onlyAC").checked,
        input("display").checked,
        duration,
      );
      await overview();
      if (power) fillPower(power);
      h.notify("电源策略已应用");
    } catch (e) {
      h.notify(e);
    }
  };
}
