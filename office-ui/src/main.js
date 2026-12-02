import "./style.css";
import { setText, text } from "./i18n.js";
let workbook, api, univer, ready = false, revision = 0, exportedRevision = 0, composing = false, disposed = false, snapshotQueued = false, timer, exporting = Promise.resolve();
const requests = new AbortController();
const state = document.querySelector("#state"), notice = document.querySelector("#notice");
const page = document.documentElement;
setText(document.querySelector("#name"), "正在打开…", "Opening…");
function setTheme(light) {
  page.classList.toggle("light", light);
  if (api && api.isDarkMode() === light) {
    api.toggleDarkMode(!light);
  }
}
const send = (message) => window.viva?.postMessage(JSON.stringify(message));
function failure(error, request = 0) {
  const message = error?.message || String(error);
  notice.textContent = message;
  notice.hidden = false;
  send({ kind: "error", message, request });
}
function changed() {
  if (!ready || disposed) {
    return;
  }
  revision++;
  setText(state, "未保存", "Unsaved");
  send({ kind: "dirty", revision });
  clearTimeout(timer);
  timer = setTimeout(() => snapshot(0), 900);
}
async function snapshot(request) {
  if (disposed || (!request && snapshotQueued)) {
    return exporting;
  }
  if (composing) {
    if (request) {
      failure(new Error(text("请先完成中文选词，再保存或关闭文档", "Finish composing text before saving or closing the document")), request);
    }
    return;
  }
  if (request) {
    clearTimeout(timer);
  } else {
    snapshotQueued = true;
  }
  const execute = async () => {
    if (!request) {
      snapshotQueued = false;
    }
    if (disposed) {
      return;
    }
    try {
      if (composing) {
        throw new Error(text("请先完成中文选词，再保存或关闭文档", "Finish composing text before saving or closing the document"));
      }
      if (request) {
        document.querySelector("#busy").hidden = false;
        if (workbook) {
          await workbook.endEditingAsync(true);
        } else {
          document.activeElement?.blur();
        }
      }
      if (disposed) {
        return;
      }
      const capturedRevision = revision;
      if (capturedRevision === exportedRevision) {
        if (request) {
          send({ kind: "flushed", revision: capturedRevision, request });
        }
        return;
      }
      const body = JSON.stringify(workbook.save());
      const result = await fetch(`snapshot?revision=${capturedRevision}`, { method: "POST", body, signal: requests.signal });
      if (!result.ok) {
        throw new Error(await result.text());
      }
      exportedRevision = capturedRevision;
      send({ kind: "snapshot", revision: capturedRevision, request });
    } catch (error) {
      if (!disposed) {
        failure(error, request);
      }
    }
  };
  exporting = exporting.then(execute, execute);
  return exporting;
}
window.office = { setTheme, flush: snapshot, release() {
  document.querySelector("#busy").hidden = true;
}, ack(savedRevision) {
  if (revision === savedRevision) {
    setText(state, "已保存", "Saved");
  }
  notice.hidden = true;
}, get ready() {
  return ready;
}, get workbook() {
  return workbook;
} };
window.addEventListener("pagehide", () => {
  disposed = true;
  ready = false;
  clearTimeout(timer);
  requests.abort();
  univer?.dispose();
  editor = workbook = api = univer = undefined;
}, { once: true });
document.addEventListener("compositionstart", () => {
  composing = true;
});
document.addEventListener("compositionend", () => {
  composing = false;
});
document.addEventListener("keydown", (event) => {
  if (!document.querySelector("#busy").hidden) {
    event.preventDefault();
    event.stopImmediatePropagation();
    return;
  }
  if (!(event.ctrlKey || event.metaKey)) {
    return;
  }
  const key = event.key.toLowerCase();
  const kind = { s: event.shiftKey ? "save-as" : "save", o: "open", n: event.shiftKey ? "new-window" : "new", w: "close", tab: event.shiftKey ? "previous-tab" : "next-tab" }[key];
  if (kind) {
    event.preventDefault();
    event.stopImmediatePropagation();
    send({ kind });
  }
}, true);
document.querySelector("#save").onclick = () => send({ kind: "save" });
document.querySelector("#save-as").onclick = () => send({ kind: "save-as" });
async function documentResponse(path) {
  const response = await fetch(path, { signal: requests.signal });
  if (!response.ok) {
    throw new Error(await response.text());
  }
  return response;
}

try {
  // Load the editor engine and read the local document while the metadata is in flight.
  const [info, engine, documentData] = await Promise.all([
    documentResponse("info").then((response) => response.json()),
    import(new URL("xlsx.js", document.baseURI).href),
    documentResponse("document").then((response) => response.json()),
  ]);
  revision = exportedRevision = info.revision || 0;
  const name = document.querySelector("#name");
  name.title = document.title = info.name;
  setText(name, info.name);
  const { createUniver, LocaleType, CommandType, ICommandService, UniverSheetsCorePreset,
    isUnsupportedSheetCommand, unsupportedSheetMenu, locale, englishLocale } = engine;
  const currentLocale = () => page.lang === "en" ? LocaleType.EN_US : LocaleType.ZH_CN;
  const { univer: instance, univerAPI } = createUniver({
    darkMode: !page.classList.contains("light"),
    locale: currentLocale(),
    locales: { [LocaleType.ZH_CN]: locale, [LocaleType.EN_US]: englishLocale },
    presets: [UniverSheetsCorePreset({ container: "editor", menu: unsupportedSheetMenu() })],
  });
  univer = instance;
  api = univerAPI;
  workbook = api.createWorkbook(documentData);
  const injector = univer.__getInjector();
  const commands = injector.get(ICommandService);
  document.addEventListener("editorx-language", () => api.setLocale(currentLocale()));
  commands.beforeCommandExecuted((command) => {
    if (isUnsupportedSheetCommand(command.id)) {
      failure(new Error(text("当前版本暂不支持此工作表结构操作", "This workbook structure operation is unavailable")));
      throw new Error(text("当前版本支持单元格、公式和格式编辑；暂不支持增删或移动工作表、行列。", "You can edit cells, formulas, and formatting. Sheet, row, and column structure changes are unavailable."));
    }
  });
  commands.onCommandExecuted((command, options) => {
    if (command.type === CommandType.MUTATION && command.id.startsWith("sheet.mutation.") && !options?.onlyLocal && !options?.applyFormulaCalculationResult) {
      changed();
    }
  });
  ready = true;
  if (ready) {
    if (info.dirty) setText(state, "未保存", "Unsaved");
    else setText(state, "就绪", "Ready");
    send({ kind: "ready" });
  }
} catch (error) {
  if (!disposed) {
    failure(error);
  }
}
