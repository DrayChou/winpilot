import "./style.css";
import "./center.css";
import {
  initCenter,
  relatedConfigs,
  refreshCenter,
  renderCenter,
  visibleTask,
  groupName,
  showPage,
  setText,
  writeLog,
} from "./center";
import { Manager as api, type Task, type Row } from "./mygo";
const el = <T extends HTMLElement = HTMLElement>(id: string) =>
  document.getElementById(id) as T;
const input = (id: string) => el<HTMLInputElement>(id);
const editor = el<HTMLDialogElement>("editor"),
  preset = el<HTMLSelectElement>("preset");
const templates: Record<string, Partial<Task>> = {
  自定义命令: {},
  "Pi CLI": { command: "pi.cmd", mode: "terminal" },
  "Pi Web": { command: "pi-web.cmd" },
  Syncthing: {
    command: "syncthing serve --no-browser --no-restart",
    update: "scoop update syncthing",
    health: "8384",
  },
  "Local LLM": {
    command: 'powershell.exe -NoProfile -File ".\\serve.ps1"',
    mode: "once",
  },
  "Ubuntu 唤醒": {
    command: "wsl.exe -d Ubuntu --exec /bin/true",
    mode: "once",
  },
  "Ubuntu 保活": {
    command: "wsl.exe -d Ubuntu --exec sleep infinity",
    keep: true,
  },
};
let rows: Row[] = [],
  selected = "",
  editing = "",
  llm = "",
  timer = 0,
  signature = "",
  refreshID = 0;
function notify(message: unknown) {
  const node = el("notice");
  node.textContent = String(message);
  node.hidden = false;
  clearTimeout(timer);
  timer = window.setTimeout(() => (node.hidden = true), 5000);
}
function ask(title: string, detail: string) {
  const dialog = el<HTMLDialogElement>("confirm");
  el("question").textContent = title;
  el("detail").textContent = detail;
  dialog.returnValue = "";
  dialog.showModal();
  return new Promise<boolean>(
    (resolve) => (dialog.onclose = () => resolve(dialog.returnValue === "ok")),
  );
}
el("no").onclick = () => el<HTMLDialogElement>("confirm").close();
el("yes").onclick = () => el<HTMLDialogElement>("confirm").close("ok");
function button(text: string, fn: () => void, disabled = false) {
  const b = document.createElement("button");
  b.textContent = text;
  b.onclick = fn;
  b.disabled = disabled;
  return b;
}
function fill(t: Partial<Task>) {
  for (const k of [
    "name",
    "command",
    "dir",
    "mode",
    "delay",
    "update",
    "daily",
    "health",
    "stop",
    "group",
    "priority",
  ] as const)
    input(k).value = String(
      t[k] ?? (k === "mode" ? "service" : k === "delay" ? 0 : ""),
    );
  for (const k of ["auto", "keep"] as const) input(k).checked = !!t[k];
  el<HTMLDetailsElement>("updates").open = !!t.daily;
  el("error").textContent = "";
  modeChanged();
}
function modeChanged() {
  const mode = input("mode").value;
  el("stopField").hidden = mode !== "service";
  input("keep").disabled = mode !== "service";
  if (mode !== "service") input("keep").checked = false;
  const watch = mode === "watch";
  el("updates").hidden = watch;
  el("autoLabel").textContent = watch ? "离线自动唤醒" : "随 WinPilot 启动";
  input("health").required = watch;
  if (watch) {
    el("syntax").textContent = "唤醒用的 Windows 计划任务名称（不是命令行）";
    el("hint").textContent =
      "每 10 秒检查，连续失败 3 次且端口空闲才请求唤醒。不会停止外部服务或修改原计划。";
    return;
  }
  el("syntax").textContent =
    mode === "native"
      ? "启动命令 · 双引号 EXE 绝对路径和原始参数"
      : "启动命令 · CMD 语法";
  el("hint").textContent =
    mode === "once" || mode === "native"
      ? "只跟踪命令本身。独立启动的服务请用原工具停止。"
      : mode === "terminal"
        ? "输入和输出保留在新终端中。停止任务会强制关闭该终端。"
        : "请使用前台运行的服务命令。停止命令对停止、重启和更新生效，托盘退出仍会强制结束。";
}
input("mode").onchange = modeChanged;
const distro = el<HTMLSelectElement>("distro");
function applyDistro() {
  const name = distro.value;
  if (!name) return;
  const wake = preset.value === "Ubuntu 唤醒";
  input("name").value = name + (wake ? " 唤醒" : " 保活");
  input("command").value =
    `wsl.exe -d "${name}" --exec ${wake ? "/bin/true" : "sleep infinity"}`;
}
distro.onchange = applyDistro;
api
  .distros()
  .then((names) => {
    for (const name of names) distro.add(new Option(name, name));
    distro.value = "Ubuntu";
    if (!distro.value)
      distro.add(new Option("请选择发行版", "", true, true), 0);
  })
  .catch(notify);
function applyPreset() {
  const name = preset.value;
  el("distros").hidden = !name.startsWith("Ubuntu ");
  fill({
    ...templates[name],
    name: preset.selectedIndex ? name : "",
    dir: name === "Local LLM" ? llm : "",
  });
  if (name === "Local LLM" && !llm)
    el("error").textContent = "请填写包含 serve.ps1 的 Local LLM 目录。";
}
function edit(t?: Task, template = "自定义命令") {
  editing = t?.id ?? "";
  el("heading").textContent = editing ? "编辑任务" : "添加任务";
  el("presets").hidden = !!t;
  preset.value = template;
  distro.value = "Ubuntu";
  if (t) {
    el("distros").hidden = true;
    fill(t);
  } else applyPreset();
  editor.showModal();
  input("name").focus();
}
for (const name of Object.keys(templates)) {
  preset.add(new Option(name, name));
  el("templates").append(button(name, () => edit(undefined, name)));
}
preset.onchange = () => {
  applyPreset();
  if (!el("distros").hidden) applyDistro();
};
el("add").onclick = () => edit();
const scheduler = el<HTMLDialogElement>("scheduler");
el("closeScan").onclick = () => scheduler.close();
el("scan").onclick = async () => {
  const list = el("candidates"),
    filter = input("filter");
  filter.value = "";
  filter.disabled = true;
  input("scan").disabled = true;
  list.textContent = "正在读取本机计划任务…";
  scheduler.showModal();
  try {
    const tasks = await api.schedules();
    const render = () => {
      list.replaceChildren();
      for (const s of tasks) {
        if (!s.name.toLowerCase().includes(filter.value.toLowerCase()))
          continue;
        const item = document.createElement("section"),
          title = document.createElement("b"),
          desc = document.createElement("small");
        title.textContent = s.name;
        desc.textContent = [s.state, s.triggers, s.program, s.issue]
          .filter(Boolean)
          .join(" · ");
        const imported = rows.some(
          (r) => r.task.name.toLowerCase() === s.name.toLowerCase(),
        );
        const pick = button(
          imported ? "已有同名任务" : "核对并添加",
          () => {
            scheduler.close();
            edit({
              id: "",
              name: s.name,
              command:
                `"${s.program}"` + (s.arguments ? " " + s.arguments : ""),
              dir: s.dir,
              mode: "native",
              auto: false,
              delay: 0,
              keep: false,
              health: "",
              group: groupName(s.name),
              priority: 0,
              stop: "",
              update: "",
              daily: "",
              last: "",
            });
            el("hint").textContent =
              "原计划仍然有效，只复制启动动作。检查完整参数，勿保存含凭据的命令。保存后不会立即执行。";
          },
          !!s.issue || imported,
        );
        item.append(pick, title, desc);
        list.append(item);
      }
      if (!list.childElementCount) list.textContent = "没有匹配的计划任务";
    };
    filter.oninput = render;
    filter.disabled = false;
    render();
  } catch (e) {
    list.textContent = String(e);
  } finally {
    input("scan").disabled = false;
  }
};
el("cancel").onclick = () => editor.close();
el("form").onsubmit = async (event) => {
  event.preventDefault();
  const str = (k: string) => input(k).value.trim();
  const task: Task = {
    id: editing,
    name: str("name"),
    command: str("command"),
    dir: str("dir"),
    mode: str("mode"),
    delay: Number(str("delay")),
    keep: input("keep").checked,
    auto: input("auto").checked,
    update: str("mode") === "watch" ? "" : str("update"),
    daily: str("mode") === "watch" ? "" : str("daily"),
    health: str("health"),
    group: str("group"),
    priority: Number(str("priority")),
    stop: str("mode") === "service" ? str("stop") : "",
    last: "",
  };
  input("save").disabled = true;
  try {
    await api.save(task);
    editor.close();
    showPage("tasks");
    notify("已保存，下次启动 WinPilot 时应用自启设置");
    await refresh();
  } catch (e) {
    el("error").textContent = String(e);
  } finally {
    input("save").disabled = false;
  }
};
async function action(t: Task, a: string) {
  if (
    a === "delete" &&
    !(await ask(`删除「${t.name}」？`, "不会删除程序文件和历史日志。"))
  )
    return;
  if (
    a === "update" &&
    !(await ask(
      "立即执行更新？",
      `将先停止运行中的任务，超时强制结束。命令：${t.update}`,
    ))
  )
    return;
  try {
    await api.action(t.id, a);
    if (a === "wake" || a === "check")
      notify(a === "wake" ? "正在核验，已在线则跳过唤醒" : "正在检查服务");
    if (a !== "delete") selected = t.id;
    await refresh();
  } catch (e) {
    notify(e);
  }
}
// Rebuild controls only when the task definitions or visible set change.
const taskViews = new Map<string, (r: Row) => void>();
function draw() {
  const list = el("list");
  renderCenter(rows);
  setText(
    el("counts"),
    `${rows.filter((r) => r.pid || r.state === "在线").length} 运行中 / ${rows.length} 项`,
  );
  const key = JSON.stringify([
    rows.map((r) => r.task),
    input("groupFilter").value,
    input("search").value,
  ]);
  if (key === signature) {
    for (const r of rows) taskViews.get(r.task.id)?.(r);
    return;
  }
  signature = key;
  taskViews.clear();
  list.replaceChildren();
  el("empty").hidden = !!rows.length;
  for (const record of rows) {
    const t = record.task;
    if (!visibleTask(t)) continue;
    const row = document.createElement("article");
    const watch = t.mode === "watch";
    const text = (title: string, desc: string) => {
      const cell = document.createElement("div"),
        b = document.createElement("b"),
        s = document.createElement("small");
      b.textContent = title;
      b.title = title;
      s.textContent = desc;
      s.title = desc;
      cell.append(b, s);
      row.append(cell);
      return cell;
    };
    const nameCell = text(
      t.name,
      t.mode === "native" ? (t.command.split('"')[1] ?? "原生 EXE") : t.command,
    );
    const metric = nameCell.querySelector("small")!;
    const command = metric.textContent || "";
    const status = text("", "");
    const statusTitle = status.querySelector("b")!,
      info = status.querySelector("small")!;
    const updateStatus = ({
      state,
      pid,
      health,
      result,
      checked,
      usage,
    }: Row) => {
      setText(
        metric,
        watch
          ? checked
            ? "检查于 " + checked
            : t.health
              ? "等待首次检查"
              : "请编辑健康检查地址"
          : usage || command,
      );
      const external =
        !watch &&
        !pid &&
        !state.startsWith("等待") &&
        (health === "端口在线" ||
          (health.startsWith("HTTP ") && health !== "HTTP 无响应"));
      setText(statusTitle, external ? "外部监听" : state);
      setText(
        info,
        pid
          ? [`PID ${pid}`, health].filter(Boolean).join(" · ")
          : health ||
              result ||
              ({
                service: "后台服务",
                once: "一次性",
                native: "原生 EXE",
                terminal: "交互终端",
              }[t.mode] ??
                ""),
      );
      info.title = [
        ...new Set([info.textContent, result].filter(Boolean)),
      ].join(" · ");
      status.className =
        state.match(/异常|失败|占用|离线|重试暂停/) ||
        (pid && health && !["端口在线", "HTTP 正常"].includes(health))
          ? "bad"
          : pid || state === "在线"
            ? "up"
            : "";
    };
    text(
      watch
        ? t.auto
          ? "自动唤醒"
          : "仅监测"
        : t.auto
          ? `自启${t.delay ? " +" + t.delay + "s" : ""}`
          : "手动启动",
      watch
        ? "每 10 秒"
        : [t.keep ? "保活" : "", t.daily ? `${t.daily} 更新` : ""]
            .filter(Boolean)
            .join(" · ") || "无定时更新",
    );
    const actions = document.createElement("div");
    actions.className = "buttons";
    row.append(actions);
    let active = false;
    const toggle = button("启动", () => action(t, active ? "stop" : "start"));
    const restart = button("重启", () => action(t, "restart"));
    if (watch)
      actions.append(
        button("检查", () => action(t, "check"), !t.health),
        button("唤醒", () => action(t, "wake"), !t.health),
        button("日志", () => {
          selected = t.id;
          refresh();
        }),
      );
    else
      actions.append(
        toggle,
        restart,
        button("日志", () => {
          selected = t.id;
          refresh();
        }),
      );
    const menu = document.createElement("select");
    menu.setAttribute("aria-label", `${t.name} 更多操作`);
    for (const [v, label, disabled] of [
      ["", "更多", false],
      ["edit", "编辑", active],
      ["configs", "关联配置", false],
      ["web", "打开本机网页", !t.health],
      ["copy", "复制", false],
      ["update", "更新", !t.update],
      ["delete", "删除", active],
    ] as const) {
      const opt = new Option(label, v);
      opt.disabled = disabled;
      menu.add(opt);
    }
    if (watch && t.health)
      menu.add(
        new Option(
          t.auto ? "暂停自动唤醒" : "启用自动唤醒",
          t.auto ? "pause" : "resume",
        ),
      );
    menu.onchange = () => {
      const a = menu.value;
      menu.selectedIndex = 0;
      if (a === "configs") relatedConfigs(t).catch(notify);
      else if (a === "web") api.openWeb(t.id).catch(notify);
      else if (a === "edit") edit(t);
      else if (a === "copy")
        edit({ ...t, id: "", name: t.name + " 副本", auto: false, daily: "" });
      else if (a) action(t, a);
    };
    const editOption = menu.querySelector<HTMLOptionElement>("[value=edit]")!,
      deleteOption = menu.querySelector<HTMLOptionElement>("[value=delete]")!,
      updateOption = menu.querySelector<HTMLOptionElement>("[value=update]")!;
    let previous: Row | undefined;
    const sync = (r: Row) => {
      row.classList.toggle("active", selected === t.id);
      if (
        previous &&
        previous.state === r.state &&
        previous.pid === r.pid &&
        previous.health === r.health &&
        previous.usage === r.usage &&
        previous.checked === r.checked &&
        previous.result === r.result
      )
        return;
      const controlsChanged =
        previous?.state !== r.state || previous.pid !== r.pid;
      previous = r;
      updateStatus(r);
      if (!controlsChanged) return;
      const busy = ["停止中", "更新中"].includes(r.state);
      active = !!r.pid || (!watch && r.state.startsWith("等待"));
      setText(toggle, active ? "停止" : "启动");
      toggle.disabled = busy;
      restart.disabled = !r.pid || busy;
      editOption.disabled = deleteOption.disabled = active;
      updateOption.disabled =
        busy || !t.update || (active && t.mode !== "service");
    };
    taskViews.set(t.id, sync);
    sync(record);
    actions.append(menu);
    list.append(row);
  }
  if (rows.length && !list.childElementCount)
    list.textContent = "没有匹配的任务";
}
async function refresh() {
  const id = ++refreshID;
  try {
    const data = await api.rows();
    if (id !== refreshID) return;
    rows = data;
    draw();
    refreshCenter();
    if (el("tasksPage").hidden) return;
    const r = rows.find((r) => r.task.id === selected),
      out = el("output");
    setText(
      el("logname"),
      r ? `${r.task.name} · 运行日志 ${r.result}` : "运行日志",
    );
    el("logname").title = el("logname").textContent || "";
    if (!r) {
      setText(out, "选择任务旁的「日志」查看最近输出。");
      return;
    }
    const content = await api.log(selected);
    if (id !== refreshID || el("tasksPage").hidden) return;
    const text = content || "暂无输出";
    writeLog(out, text, selected, input("follow").checked);
  } catch (e) {
    notify(e);
  }
}
input("follow").onchange = () => {
  if (input("follow").checked)
    el("output").scrollTop = el("output").scrollHeight;
};
input("search").oninput = draw;
let wslBusy = false,
  wslKey = "";
initCenter({ ask, notify, edit, action, refresh, draw, loadWSL, button });
el("reloadWSL").onclick = () => loadWSL();
async function loadWSL(name = "", action = "") {
  if (wslBusy) return;
  if (
    ["stop", "restart"].includes(action) &&
    !(await ask(
      `${action === "stop" ? "停止" : "重启"} ${name}？`,
      "将终止该发行版所有进程，包括非 WinPilot 启动的服务和终端。未保存的工作会丢失。",
    ))
  )
    return;
  wslBusy = true;
  const list = el("wslList"),
    message = el("wslMessage");
  list.inert = !!action;
  input("reloadWSL").disabled = true;
  if (action || !wslKey)
    message.textContent = action ? "正在执行操作…" : "正在读取发行版状态…";
  try {
    if (action) await api.wslAction(name, action);
    const data = await api.wslList();
    message.textContent = data.length
      ? `${data.filter((d) => d.running).length} / ${data.length} 运行中 · ${new Date().toLocaleTimeString()} 更新`
      : "没有找到已注册的 WSL 发行版";
    const key = JSON.stringify(data);
    if (key === wslKey) return;
    wslKey = key;
    list.replaceChildren();
    for (const d of data) {
      const row = document.createElement("article"),
        title = document.createElement("div"),
        label = document.createElement("b"),
        info = document.createElement("small"),
        state = document.createElement("div"),
        status = document.createElement("b"),
        buttons = document.createElement("div");
      title.append(label, info);
      label.textContent = d.name;
      info.textContent = `WSL ${d.version || "?"}${d.isDefault ? " · 默认发行版" : ""}`;
      state.append(status);
      status.textContent = d.running ? "运行中" : "已停止";
      state.className = d.running ? "up" : "";
      buttons.className = "buttons";
      if (d.managed) buttons.textContent = "由 Docker Desktop 管理";
      else {
        const act = (text: string, a: string) =>
          button(text, () => loadWSL(d.name, a));
        buttons.append(act("打开终端", "terminal"));
        if (d.running)
          buttons.append(act("重启", "restart"), act("停止", "stop"));
        else buttons.append(act("唤醒", "wake"));
        for (const kind of ["唤醒", "保活"])
          buttons.append(
            button("添加" + kind + "任务", () => {
              edit(undefined, "Ubuntu " + kind);
              if (!Array.from(distro.options).some((o) => o.value === d.name))
                distro.add(new Option(d.name, d.name));
              distro.value = d.name;
              applyDistro();
            }),
          );
      }
      row.append(title, state, buttons);
      list.append(row);
    }
  } catch (e) {
    message.textContent = String(e);
    wslKey = "";
    list.replaceChildren();
  } finally {
    list.inert = false;
    input("reloadWSL").disabled = false;
    wslBusy = false;
  }
}
setInterval(() => {
  if (
    !document.hidden &&
    !el("wslPage").hidden &&
    !document.querySelector("dialog[open]") &&
    !el("wslList").contains(document.activeElement)
  )
    loadWSL();
}, 15000);
async function startup(change: boolean) {
  const box = input("login");
  box.disabled = true;
  try {
    box.checked = await api.startup(box.checked, change);
  } catch (e) {
    if (change) box.checked = !box.checked;
    notify(e);
  } finally {
    box.disabled = false;
  }
}
el("choose").onclick = async () => {
  try {
    const path = await api.pick(false);
    if (!path) return;
    input("command").value =
      (/\.ps1$/i.test(path) ? "powershell.exe -NoProfile -File " : "") +
      '"' +
      path +
      '"';
    const cut = path.lastIndexOf("\\");
    input("dir").value = path.slice(0, cut + 1);
    if (!input("name").value)
      input("name").value = path.slice(cut + 1).replace(/\.[^.]+$/, "");
  } catch (e) {
    el("error").textContent = String(e);
  }
};
el("folder").onclick = async () => {
  try {
    const dir = await api.pick(true);
    if (dir) input("dir").value = dir;
  } catch (e) {
    el("error").textContent = String(e);
  }
};
el("import").onclick = async () => {
  try {
    const n = await api.importTasks();
    if (n) {
      notify(`已导入 ${n} 个任务，自启和定时更新已关闭。请核对命令后再运行。`);
      await refresh();
    }
  } catch (e) {
    notify(e);
  }
};
el("export").onclick = async () => {
  try {
    if (await api.exportTasks()) notify("任务已导出");
  } catch (e) {
    notify(e);
  }
};
async function awake(change: boolean) {
  const box = input("awake");
  box.disabled = true;
  try {
    box.checked = await api.awake(box.checked, change);
    if (change)
      notify(
        box.checked
          ? "已请求阻止空闲睡眠，屏幕仍可关闭"
          : "已恢复系统默认睡眠策略",
      );
  } catch (e) {
    if (change) box.checked = !box.checked;
    notify(e);
  } finally {
    box.disabled = false;
  }
}
input("awake").onchange = async () => {
  await awake(true);
  await refresh();
  if (!el("powerPage").hidden) showPage("power");
};
input("login").onchange = () => startup(true);
api
  .llmDir()
  .then((v) => (llm = v))
  .catch(notify);
startup(false);
refresh();
setInterval(() => {
  if (!document.hidden) refresh();
}, 1500);
