import * as pdfjs from "pdfjs-dist/build/pdf.mjs";
import "./pdf-view.css";
import { bindDocumentOutline } from "./document-outline.js";
import { readPDFOutline } from "./pdf-outline.js";
import { setText, text } from "./i18n.js";

// PDF.js iterates the text stream for search and tagged headings. Older
// WKWebView versions provide the reader API without its async iterator.
if (!ReadableStream.prototype[Symbol.asyncIterator]) {
  Object.defineProperty(ReadableStream.prototype, Symbol.asyncIterator, {
    configurable: true, writable: true,
    value: async function* ({ preventCancel = false } = {}) {
      const reader = this.getReader();
      let finished = false;
      try {
        while (true) {
          const { value, done } = await reader.read();
          if (done) { finished = true; return; }
          yield value;
        }
      } finally {
        try {
          if (!finished && !preventCancel) await reader.cancel();
        } finally {
          reader.releaseLock();
        }
      }
    },
  });
}

const element = (name) => document.getElementById(name);
const send = (kind, text = "") => window.viva?.postMessage(JSON.stringify({kind, text}));
const name = element("name");
const options = new URLSearchParams(location.search);
const title = options.get("title") || text("PDF 预览", "PDF Preview");
name.textContent = name.title = document.title = title;
const message = element("message");
setText(message, "正在加载 PDF…", "Loading PDF…");
setText(element("fit"), "适合宽度", "Fit to Width");
const page = element("page");
const container = element("viewer-container");
const find = element("find");
const query = element("find-query");
const count = element("find-count");
const passwordForm = element("password-form");
const password = element("password");
const assets = new URL("pdf-resources/", document.baseURI);
const localAsset = (path) => new URL(path, assets).href;

globalThis.pdfjsLib = pdfjs;
pdfjs.GlobalWorkerOptions.workerSrc = localAsset("pdf.worker.min.mjs");
const task = pdfjs.getDocument({
  url: new URL("document.pdf", document.baseURI).href,
  cMapUrl: localAsset("cmaps/"),
  cMapPacked: true,
  standardFontDataUrl: localAsset("standard_fonts/"),
  iccUrl: localAsset("iccs/"),
  wasmUrl: localAsset("wasm/"),
  isEvalSupported: false,
});
let unlock, viewer, disposed = false;
task.onPassword = (update, reason) => {
  unlock = update;
  if (reason === pdfjs.PasswordResponses.INCORRECT_PASSWORD) {
    setText(message, "密码有误，请重试", "Incorrect password. Try again.");
  } else {
    setText(message, "此 PDF 需要打开密码", "This PDF requires a password.");
  }
  passwordForm.hidden = false;
  password.focus();
};
passwordForm.onsubmit = (event) => {
  event.preventDefault();
  unlock?.(password.value);
  password.value = "";
  passwordForm.hidden = true;
};
window.addEventListener("pagehide", () => {
  disposed = true;
  viewer?.setDocument(null);
  void task.destroy();
}, {once: true});
const external = element("external");
external.hidden = options.has("temporary");
external.onclick = () => send("external");
element("save-copy").onclick = () => send("save-copy");

try {
  const [documentPDF, components] = await Promise.all([task.promise, import("pdfjs-dist/web/pdf_viewer.mjs")]);
  if (!disposed) {
    const { EventBus, FindState, LinkTarget, PDFLinkService, PDFFindController, PDFViewer } = components;
    const events = new EventBus();
    const links = new PDFLinkService({eventBus: events, externalLinkTarget: LinkTarget.BLANK});
    const search = new PDFFindController({eventBus: events, linkService: links});
    viewer = new PDFViewer({
      container, eventBus: events, linkService: links, findController: search,
      removePageBorders: true, imageResourcesPath: localAsset("images/"),
      annotationMode: pdfjs.AnnotationMode.ENABLE, annotationEditorMode: pdfjs.AnnotationEditorType.DISABLE,
      enableAutoLinking: false,
    });
    links.setViewer(viewer);
    links.setDocument(documentPDF);
    const go = (delta) => {
      viewer.currentPageNumber = Math.min(documentPDF.numPages, Math.max(1, viewer.currentPageNumber + delta));
    };
    element("back").onclick = () => go(-1);
    element("forward").onclick = () => go(1);
    page.onchange = () => {
      const value = Math.round(Number(page.value)) || viewer.currentPageNumber;
      viewer.currentPageNumber = Math.max(1, Math.min(documentPDF.numPages, value));
      page.value = viewer.currentPageNumber;
    };
    element("smaller").onclick = () => viewer.decreaseScale();
    element("larger").onclick = () => viewer.increaseScale();
    element("fit").onclick = () => { viewer.currentScaleValue = "page-width"; };
    events.on("pagesinit", () => {
      viewer.currentScaleValue = "auto";
      const savedPosition = options.get("position");
      if (savedPosition?.startsWith("#page=")) {
        links.setHash(savedPosition.slice(1));
      }
      page.max = documentPDF.numPages;
      page.disabled = false;
      element("total").textContent = "/ " + documentPDF.numPages;
      element("forward").disabled = documentPDF.numPages === 1;
      for (const control of ["smaller", "fit", "larger"]) {
        element(control).disabled = false;
      }
      bindDocumentOutline(() => readPDFOutline(documentPDF),
        (destination) => links.goToDestination(destination),
        () => text("这份 PDF 没有书签或已标记的标题。", "This PDF has no bookmarks or tagged headings."));
    });
    let lastPosition = "";
    const rememberPosition = (position) => {
      if (position !== lastPosition) {
        lastPosition = position;
        send("position", position);
      }
    };
    const positionForPage = (pageNumber) => {
      const pageHash = `#page=${pageNumber}`;
      const scale = viewer.currentScale;
      return scale > 0 ? `${pageHash}&zoom=${Math.round(scale * 10000) / 100}` : pageHash;
    };
    events.on("updateviewarea", ({location}) => {
      const pageNumber = viewer.currentPageNumber;
      // Multiple pages can fit in the viewport, so the first visible page can
      // differ from the one selected from the outline or toolbar.
      rememberPosition(location.pageNumber === pageNumber ? location.pdfOpenParams : positionForPage(pageNumber));
    });
    events.on("pagechanging", ({pageNumber}) => {
      rememberPosition(positionForPage(pageNumber));
      page.value = pageNumber;
      element("back").disabled = pageNumber <= 1;
      element("forward").disabled = pageNumber >= documentPDF.numPages;
    });
    events.on("scalechanging", ({scale}) => {
      setText(element("fit"), Math.round(scale * 100) + "%");
    });
    events.on("pagerendered", ({error, cssTransform}) => {
      if (error) {
        message.hidden = false;
        setText(message, error.message);
        send("error", error.message);
      } else if (!cssTransform && !message.hidden) {
        message.hidden = true;
        send("ready");
      }
    });
    const openFind = (open) => {
      find.hidden = !open;
      element("find-toggle").setAttribute("aria-expanded", open);
      if (open) {
        query.focus();
        query.select();
      } else {
        events.dispatch("findbarclose", {source: find});
        container.focus();
      }
    };
    const findText = (type = "", previous = false) => events.dispatch("find", {
      source: find, type, query: query.value, caseSensitive: false, entireWord: false,
      highlightAll: true, findPrevious: previous, matchDiacritics: false,
    });
    element("find-toggle").onclick = () => openFind(find.hidden);
    element("find-close").onclick = () => openFind(false);
    element("find-previous").onclick = () => findText("again", true);
    element("find-next").onclick = () => findText("again");
    query.oninput = () => findText();
    query.onkeydown = (event) => {
      if (event.key === "Enter" && !event.isComposing) {
        event.preventDefault();
        findText("again", event.shiftKey);
      }
    };
    const showCount = ({current, total}) => {
      setText(count, total ? current + " / " + total : "");
    };
    events.on("updatefindmatchescount", ({matchesCount}) => showCount(matchesCount));
    events.on("updatefindcontrolstate", ({state, matchesCount}) => {
      if (state === FindState.NOT_FOUND) {
        setText(count, "无匹配", "No matches");
      } else {
        showCount(matchesCount);
      }
    });
    document.addEventListener("keydown", (event) => {
      if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "f") {
        event.preventDefault();
        openFind(true);
      } else if (event.key === "Escape" && !find.hidden) {
        openFind(false);
      }
    });
    viewer.setDocument(documentPDF);
  }
} catch (error) {
  if (!disposed) {
    setText(message, error?.message || String(error));
    send("error", message.textContent);
  }
}
