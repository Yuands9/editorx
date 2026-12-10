function reportDrawingError(reason) {
  window.viva?.postMessage("error:" + String(reason ?? "Excalidraw failed").slice(0, 500));
}
window.addEventListener("error", event => reportDrawingError(event.message || event.target?.src), true);
window.addEventListener("unhandledrejection", event => reportDrawingError(event.reason));
