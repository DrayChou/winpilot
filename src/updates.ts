import { Manager as api, type VersionReport, type VersionPolicy } from "./mygo";
import "./updates.css";
const el = (id: string) => document.getElementById(id)!;
const control = (id: string) => el(id) as HTMLInputElement;
let report: VersionReport | undefined,
  signature = "",
  seq = 0;
let notify: (e: unknown) => void;
function cell(text: string, cls = "") {
  const span = document.createElement("span");
  span.textContent = text || "–";
  span.title = text;
  span.className = cls;
  return span;
}
function drawVersions(r: VersionReport) {
  const p = r.plan,
    busy = r.checking || r.pending;
  const changed = r.products.filter((s) => s.upgrade);
  const checked = r.checked
    ? new Date(r.checked * 1000).toLocaleString()
    : "尚未检查";
  el("versionNote").textContent = [
    r.pending
      ? "等待原计划执行和复核"
      : r.checking
        ? "正在检查版本…"
        : r.checked
          ? `${changed.length} 项有新版`
          : "",
    checked,
    r.notice,
  ]
    .filter(Boolean)
    .join(" · ");
  control("checkVersions").disabled = busy;
  control("saveVersionPolicy").disabled = busy;
  control("versionMode").disabled = !p.adapter;
  control("installStack").disabled =
    busy ||
    !p.adapter ||
    !p.ready ||
    r.policy.mode === "check" ||
    !changed.some((s) => s.source === "npm");
  el("planSummary").textContent = !p.ready
    ? "未确认兼容的 pi-update-daily 计划。检查版本不会安装软件或修改系统计划。"
    : [
        "pi-update-daily",
        !p.adapter
          ? "未接入策略，仅展示原计划"
          : (
              {
                idle: "空闲时安装",
                scheduled: "定时执行",
                check: "只检查",
              } as Record<string, string>
            )[r.policy.mode],
        p.next ? "下次触发 " + p.next : "无下次触发时间",
        p.running
          ? "执行中"
          : p.last
            ? `上次 ${p.last} · ${p.result === 0 ? "返回 0" : p.result === 3 ? "延期" : `返回 ${p.result}`}`
            : "尚未执行",
      ].join(" · ");
  el("verification").textContent = r.outcome;
  el("stackLog").textContent = r.details || "暂无已识别的维护记录";
  const list = el("versions"),
    scoop = el("scoopList");
  list.replaceChildren();
  scoop.replaceChildren();
  const total = r.products.filter((s) => s.group === "Scoop").length;
  el("scoopPanel").hidden = !total;
  el("scoopTitle").textContent =
    `Scoop 本机清单 · ${total} 项，${changed.filter((s) => s.group === "Scoop").length} 项可更新`;
  if (!r.products.length) return;
  const head = document.createElement("div");
  head.className = "versionRow labels";
  head.append(
    ...["组件 / 来源", "已安装", "运行中", "最新 / 清单", "状态"].map((s) =>
      cell(s),
    ),
  );
  list.append(head);
  scoop.append(head.cloneNode(true));
  let group = "";
  for (const item of r.products) {
    const target = item.group === "Scoop" ? scoop : list;
    if (group !== item.group) {
      group = item.group;
      if (target === list) list.append(cell(group, "versionGroup"));
    }
    const row = document.createElement("div");
    row.className = "versionRow";
    const title = cell(item.name);
    const sub = document.createElement("small");
    sub.textContent = item.source;
    title.append(sub);
    const state = cell(
      item.status,
      item.upgrade ? "available" : item.status === "已是最新" ? "running" : "",
    );
    if (item.name === "WinPilot" && item.source === "GitHub") {
      const button = document.createElement("button");
      button.textContent = item.upgrade ? "下载新版" : "发布页";
      button.onclick = () => api.openReleases().catch(notify);
      state.append(button);
    }
    row.append(
      title,
      cell(item.installed),
      cell(item.running),
      cell(item.latest),
      state,
    );
    target.append(row);
  }
}
function fill(p: VersionPolicy) {
  control("versionHours").value = String(p.hours);
  control("versionMode").value = p.mode;
  control("versionWindows").value = p.windowsPort;
  control("versionWSL").value = p.wslPort;
  control("versionScoop").checked = p.scoop;
  const box = el("versionDistro") as HTMLSelectElement;
  if (p.distro) box.add(new Option(p.distro, p.distro, true, true));
  api
    .distros()
    .then((names) => {
      for (const s of names)
        if (s !== p.distro && !/^docker-desktop/i.test(s))
          box.add(new Option(s, s));
    })
    .catch(notify);
}
export async function refreshUpdates() {
  const id = ++seq;
  const r = await api.versionStatus();
  if (id !== seq) return;
  const {activity, retryAt, ...snapshot} = r;
  const idle = r.policy.mode === "idle" && r.plan.adapter;
  el("idleInfo").hidden = !idle;
  if (idle) {
    el("webActivity").textContent = activity || "正在检查两端会话…";
    const due = retryAt * 1000;
    const retry = due ? (Date.now() >= due ? "已到重试时间，等待调度" : `最早重试 ${new Date(due).toTimeString().slice(0,8)}`) : "";
    el("retryInfo").textContent = [r.plan.independent ? "按组件判断，忙碌的组件单独延期" : "整组等待空闲", retry].filter(Boolean).join(" · ");
  }
  const key = JSON.stringify(snapshot);
  if (signature === key) return;
  if (!report) fill(r.policy);
  report = r;
  signature = key;
  drawVersions(r);
}
export function initUpdates(
  ask: (title: string, detail: string) => Promise<boolean>,
  message: (e: unknown) => void,
) {
  notify = message;
  const run = (id: string, fn: () => Promise<void>) => {
    control(id).onclick = async () => {
      control(id).disabled = true;
      try {
        await fn();
      } catch (e) {
        notify(e);
      } finally {
        signature = "";
        await refreshUpdates().catch(notify);
      }
    };
  };
  run("checkVersions", () => api.checkVersions());
  run("saveVersionPolicy", async () => {
    if (!report) return;
    const p: VersionPolicy = {
      mode: control("versionMode").value,
      hours: Number(control("versionHours").value),
      windowsPort: control("versionWindows").value.trim(),
      wslPort: control("versionWSL").value.trim(),
      distro: control("versionDistro").value,
      scoop: control("versionScoop").checked,
    };
    if (
      p.mode !== report.policy.mode &&
      !(await ask(
        "更改原计划的安装策略？",
        p.mode === "scheduled"
          ? "到点升级可能中断当前 Pi Web 会话。"
          : "原计划仍按时触发。新策略对下一次执行生效。",
      ))
    )
      return;
    await api.saveVersionPolicy(p);
    await api.checkVersions();
    notify("设置已保存，正在检查版本");
  });
  run("installStack", async () => {
    if (!report) return;
    const targets = report.products
      .filter((s) => s.source === "npm" && s.upgrade)
      .map((s) => `${s.group} ${s.name} ${s.installed} → ${s.latest}`);
    if (
      await ask(
        "执行一次 pi-update-daily？",
        targets.join("；") +
          "。原计划会检查整个软件栈，已成功执行过的日期可能跳过。" +
          (report.policy.mode === "idle"
            ? report.plan.independent ? "各组件独立判断，空闲组件可先更新。" : "有活跃会话时整组延期。"
            : "可能中断正在运行的 Pi 会话。"),
      )
    )
      await api.startPiUpdate();
  });
}
