import React from "react";
import { createRoot } from "react-dom/client";
 import "@excalidraw/excalidraw/index.css";

const params = new URLSearchParams(location.search);
const theme = params.get("theme") === "dark" ? "dark" : "light";
const english = params.get("lang") === "en";
const notice = document.getElementById("notice");
document.body.classList.toggle("dark", theme === "dark");
document.documentElement.lang = english ? "en" : "zh-CN";
window.EXCALIDRAW_ASSET_PATH = new URL("./", location.href).href;

let loaded = false;
let latest = "";
let saved = "";
let timer;
let pending;
const sceneURL = "scene.json";

function report(error) {
  notice.textContent = error ? (english ? "Could not save the drawing." : "白板保存失败") : "";
}

async function loadScene() {
  const response = await fetch(sceneURL);
  if (!response.ok) throw new Error("Couldn't open the saved drawing");
  const scene = await response.json();
  loaded = true;
  return { ...scene, scrollToContent: true };
}

async function saveScene() {
  clearTimeout(timer);
  if (pending) await pending;
  if (!loaded || latest === saved) return;
  const value = latest;
  pending = (async () => {
    const response = await fetch(sceneURL, {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: value,
    });
    if (!response.ok) throw new Error("Couldn't save the drawing");
    saved = value;
    report(null);
  })();
  try {
    await pending;
  } finally {
    pending = null;
  }
}

window.editorxCloseBoard = async () => {
  try {
    do {
      await saveScene();
    } while (loaded && latest !== saved);
    window.viva?.postMessage("saved");
  } catch (error) {
    report(error);
    window.viva?.postMessage("save-failed");
  }
};

try {
  const [{ Excalidraw, serializeAsJSON }, initialData] = await Promise.all([
    import("@excalidraw/excalidraw"),
    loadScene(),
  ]);
  createRoot(document.getElementById("root")).render(React.createElement(Excalidraw, {
    initialData,
    theme,
    langCode: english ? "en" : "zh-CN",
    excalidrawAPI(api) {
      window.editorxDrawing = api;
      window.viva?.postMessage("ready");
    },
    onChange(elements, appState, files) {
      const value = serializeAsJSON(elements, appState, files, "local");
      if (value === latest) return;
      latest = value;
      clearTimeout(timer);
      timer = setTimeout(() => saveScene().catch(report), 350);
    },
  }));
} catch {
  window.viva?.postMessage("load-failed");
  notice.textContent = english ? "Could not open the saved drawing." : "无法打开已保存的白板";
}
