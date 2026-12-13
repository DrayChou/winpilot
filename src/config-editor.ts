import { basicSetup } from "codemirror";
import { EditorState } from "@codemirror/state";
import { EditorView } from "@codemirror/view";
import { oneDark } from "@codemirror/theme-one-dark";
import { json } from "@codemirror/lang-json";
import { xml } from "@codemirror/lang-xml";
import { yaml } from "@codemirror/lang-yaml";
import { StreamLanguage } from "@codemirror/language";
import { powerShell } from "@codemirror/legacy-modes/mode/powershell";
import { properties } from "@codemirror/legacy-modes/mode/properties";
import { createTwoFilesPatch } from "diff";
import { applyEdits, format } from "jsonc-parser";
import { Manager as api, type ConfigLink } from "./mygo";
import "./config-editor.css";

function language(ext: string) {
  switch (ext) {
    case "json":
      return json();
    case "xml":
      return xml();
    case "yaml":
    case "yml":
      return yaml();
    case "ps1":
      return StreamLanguage.define(powerShell);
    case "ini":
    case "conf":
    case "socket":
    case "service":
    case "wslconfig":
      return StreamLanguage.define(properties);
    default:
      return [];
  }
}
export async function openEditor(
  f: ConfigLink,
  ask: (title: string, detail: string) => Promise<boolean>,
  refresh: () => Promise<void>,
) {
  const path = f.path,
    ext = path.split(".").pop()!.toLowerCase();
  let doc = await api.readConfig(path, "");
  const dialog = document.createElement("dialog");
  dialog.id = "configEditor";
  dialog.innerHTML = `<div class="tools"><h2></h2><button id="leaveConfig">关闭</button></div><small></small>
 <div class="tools"><button id="validateConfig">校验</button><button id="formatConfig">格式化 JSON</button><button id="backupConfig">备份原文件</button><select id="versions" aria-label="历史备份"></select><button id="restoreConfig">载入历史版本</button></div>
 <div id="source"></div><pre id="changes" hidden></pre><div class="tools"><span role="status"></span><button id="previewConfig">查看差异</button><button class="primary" id="saveConfig">备份并保存</button></div>`;
  document.body.append(dialog);
  const ctrl = (id: string) =>
    dialog.querySelector<HTMLButtonElement>("#" + id)!;
  const history = dialog.querySelector("select")!,
    status = dialog.querySelector("span")!,
    diff = dialog.querySelector("pre")!,
    source = dialog.querySelector<HTMLElement>("#source")!;
  dialog.querySelector("h2")!.textContent = f.group + " / " + f.label;
  dialog.querySelector("small")!.textContent = path;
  const supported = ["json", "xml", "yaml", "yml"].includes(ext);
  ctrl("formatConfig").hidden = ext !== "json" || doc.readOnly;
  ctrl("validateConfig").hidden = !supported;
  for (const id of [
    "backupConfig",
    "saveConfig",
    "previewConfig",
    "restoreConfig",
  ])
    ctrl(id).hidden = doc.readOnly;
  history.hidden = doc.readOnly;
  let locked = false;
  const view = new EditorView({
    parent: source,
    doc: doc.text,
    extensions: [
      basicSetup,
      language(ext),
      matchMedia("(prefers-color-scheme: dark)").matches ? oneDark : [],
      EditorState.readOnly.of(doc.readOnly),
      EditorView.editable.of(!doc.readOnly),
      EditorView.updateListener.of((u) => {
        if (u.docChanged) status.textContent = "草稿已修改，尚未保存";
      }),
    ],
  });
  const value = () => view.state.doc.toString();
  const set = (s: string) =>
    view.dispatch({
      changes: { from: 0, to: view.state.doc.length, insert: s },
    });
  function versions() {
    history.replaceChildren(
      ...doc.versions.map((v) => new Option(v.replace(".dpapi", " UTC"), v)),
    );
    if (!doc.versions.length) history.add(new Option("暂无备份", ""));
    ctrl("restoreConfig").disabled = !history.value;
  }
  versions();
  status.textContent = doc.readOnly
    ? "WSL 只读预览"
    : supported
      ? "保存前将校验语法"
      : "仅编辑文本，不执行或验证脚本";
  function preview(show: boolean) {
    if (show) {
      const body = value();
      if (body === doc.text) throw Error("当前没有修改");
      const patch = createTwoFilesPatch(
        "磁盘版本",
        "草稿",
        doc.text,
        body,
        "",
        "",
        { context: 3, timeout: 400 },
      );
      if (!patch) throw Error("差异过大，请分批修改");
      diff.textContent = patch;
    }
    source.hidden = show;
    diff.hidden = !show;
    ctrl("previewConfig").textContent = show ? "返回编辑" : "查看差异";
    if (!show) view.requestMeasure();
  }
  function bind(id: string, fn: () => Promise<void>) {
    ctrl(id).onclick = async () => {
      if (locked) return;
      locked = true;
      dialog.inert = true;
      try {
        await fn();
      } catch (e) {
        status.textContent = String(e);
      } finally {
        locked = false;
        dialog.inert = false;
      }
    };
  }
  bind("leaveConfig", async () => {
    if (
      value() !== doc.text &&
      !(await ask("放弃未保存的修改？", "磁盘文件不会改变。"))
    )
      return;
    view.destroy();
    dialog.close();
    dialog.remove();
  });
  dialog.oncancel = (e) => {
    e.preventDefault();
    ctrl("leaveConfig").click();
  };
  bind("previewConfig", async () => preview(!!diff.hidden));
  bind("validateConfig", async () => {
    await api.checkConfig(path, value());
    status.textContent = "语法校验通过（未检查服务配置语义）";
  });
  bind("formatConfig", async () => {
    const raw = value();
    await api.checkConfig(path, raw);
    preview(false);
    set(
      applyEdits(
        raw,
        format(raw, undefined, { tabSize: 2, insertSpaces: true, eol: "\n" }),
      ),
    );
  });
  bind("backupConfig", async () => {
    await api.saveConfig(path, doc.revision, "", true);
    const fresh = await api.readConfig(path, "");
    doc.versions = fresh.versions;
    versions();
    status.textContent = "已加密备份磁盘版本，不包含未保存的草稿";
  });
  bind("restoreConfig", async () => {
    if (!history.value) return;
    if (
      value() !== doc.text &&
      !(await ask("替换当前草稿？", "载入后需另行保存才会修改磁盘文件。"))
    )
      return;
    const old = await api.readConfig(path, history.value);
    if (old.revision !== doc.revision) throw Error("原文件已改变，请重新打开");
    preview(false);
    set(old.text);
    status.textContent = "已载入历史版本，请核对差异后保存";
  });
  bind("saveConfig", async () => {
    const raw = value();
    if (raw === doc.text) throw Error("当前没有修改");
    await api.checkConfig(path, raw);
    if (diff.hidden) {
      preview(true);
      status.textContent = "请核对差异，再次点击「备份并保存」确认";
      return;
    }
    if (
      !(await ask(
        "备份并替换原文件？",
        "备份由当前 Windows 用户加密。不会自动运行脚本或重启服务。",
      ))
    )
      return;
    await api.saveConfig(path, doc.revision, raw, false);
    const fresh = await api.readConfig(path, "");
    if (fresh.text !== raw) throw Error("磁盘内容再次变化，请关闭后重新打开");
    doc = fresh;
    versions();
    preview(false);
    status.textContent = "已备份并保存，未重启服务";
    await refresh();
  });
  dialog.showModal();
  view.focus();
}
