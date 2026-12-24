const editorURL = new URL(new URLSearchParams(location.search).get("editor"));
const frame = document.createElement("iframe");
frame.title = "draw.io";
frame.referrerPolicy = "no-referrer";
frame.src = editorURL.href;

const send = (message) => frame.contentWindow.postMessage(JSON.stringify(message), editorURL.origin);
const report = (message) => window.viva?.postMessage(JSON.stringify(message));

window.editorxDrawio = {
  load: ({ XML, Title }) => send({ action: "load", xml: XML, title: Title, autosave: 1, noExitBtn: 1 }),
  save: () => send({ action: "export", format: "xml", editorxSave: true }),
  saved: () => send({ action: "status", message: "", modified: false }),
};

window.addEventListener("message", (event) => {
  if (event.source !== frame.contentWindow || event.origin !== editorURL.origin || typeof event.data !== "string") return;
  let message;
  try { message = JSON.parse(event.data); } catch { return; }
  if (message?.event === "init" || message?.event === "load") {
    report({ event: message.event });
  } else if ((message?.event === "autosave" || message?.event === "save") && typeof message.xml === "string") {
    report({ event: message.event, xml: message.xml });
  } else if (message?.event === "export" && message.message?.editorxSave === true && typeof message.xml === "string") {
    report({ event: "save", xml: message.xml });
  }
});

document.body.append(frame);
