package editor

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
)

const nativeMindMap = `[{"title":"First","rootTopic":{"title":"Project","children":{"attached":[{"title":"Task"}]}}},{"title":"Second","rootTopic":{"title":"Next"}}]`

const checkNativeMindMap = `
	const branch = document.querySelector('button[data-topic]');
	branch.click();
	if (branch.getAttribute('aria-expanded') !== 'false') throw new Error('branch did not collapse');
	branch.click();
	const sheet = document.getElementById('sheet');
	sheet.value = '1';
	sheet.dispatchEvent(new Event('change'));
	document.getElementById('larger').click();
	if (document.querySelector('main section:not([hidden]) .node').textContent !== 'Next' ||
		document.querySelector('output').value !== '110%') throw new Error('sheet or zoom did not change');
`

func TestNativeDocumentOutline(t *testing.T) {
	if os.Getenv("VIVA_NATIVE_SMOKE") != "1" {
		t.Skip("native document outline check is opt-in")
	}
	directory := t.TempDir()
	setNativeWebViewProfile(t, directory)
	type outlineSample struct {
		name  string
		data  []byte
		probe string
	}
	samples := []outlineSample{
		{"书签.pdf", outlinePDFFixture(false), checkPDFOutlineJS},
		{"标记标题.pdf", outlinePDFFixture(true), checkPDFOutlineJS},
		{"无大纲.pdf", previewFixturePDF(), `await waitFor(() => status.textContent === "这份 PDF 没有书签或已标记的标题。");`},
	}
	for _, sample := range samples {
		if err := os.WriteFile(filepath.Join(directory, sample.name), sample.data, 0600); err != nil {
			t.Fatal(err)
		}
	}

	m := newEditorApp()
	m.dataDirectory = directory
	var failure error
	var started time.Time
	const sampleTimeout = 30 * time.Second
	index, checking, completed := 0, false, false
	reopenStage := 0
	stop := make(chan struct{})
	defer close(stop)
	err := runNativeTestApplication(func(application *app.Application) error {
		if err := openEditorWindow(application, m); err != nil {
			return err
		}
		finish := func(err error) {
			failure, completed = err, true
			m.releaseWindowState()
			application.Quit()
		}
		go func() {
			ticker := time.NewTicker(40 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-stop:
					return
				case <-ticker.C:
					application.Post(func() {
						if completed || !m.webReady {
							return
						}
						sample := samples[index]
						path := filepath.Join(directory, sample.name)
						if started.IsZero() {
							started = time.Now()
							m.load(path)
							m.invalidator.Invalidate()
						}
						if m.showError {
							finish(fmt.Errorf("open %s: %s", sample.name, m.errorText))
							return
						}
						if m.active == nil || m.active.doc.path != path {
							if time.Since(started) > sampleTimeout {
								finish(fmt.Errorf("%s did not produce an active tab", sample.name))
							}
							return
						}
						var view *app.WebView
						var ready *bool
						var problem string
						if office := m.active.office; office != nil {
							view, ready, problem = office.view, &office.ready, office.errorText
						} else if pdf := m.active.preview; pdf != nil {
							view, ready, problem = pdf.view, &pdf.ready, pdf.issue
						}
						if ready == nil || problem != "" || time.Since(started) > sampleTimeout {
							if problem == "" && index == 0 && m.active.preview != nil {
								problem = fmt.Sprintf("last saved PDF position: %q", m.active.preview.position.PDFHash)
							}
							finish(fmt.Errorf("outline check for %s, checking=%v: %s", sample.name, checking, problem))
							return
						}
						if !*ready || view == nil {
							return
						}
						if !checking {
							checking = true
							*ready = false
							view.Eval(outlineProbeStart + sample.probe + outlineProbeEnd)
							return
						}
						if index == 0 && reopenStage == 0 {
							tab := m.active
							hash := tab.preview.position.PDFHash
							if hash != "#page=2" && !strings.HasPrefix(hash, "#page=2&") {
								return
							}
							m.newDocument()
							m.reclaimBackgroundPreviews(time.Now().Add(backgroundPreviewIdle))
							if tab.preview.view != nil || tab.preview.pdf != nil || tab.preview.server != nil {
								finish(fmt.Errorf("PDF resources remained open after reclamation"))
								return
							}
							m.activate(tab)
							reopenStage = 1
							return
						}
						if index == 0 && reopenStage == 1 {
							*ready = false
							view.Eval(`(async () => {
								const until = Date.now() + 4000;
								const page = document.querySelector("#page");
								while (page.value !== "2" && Date.now() < until) {
									await new Promise(resolve => setTimeout(resolve, 25));
								}
								const ok = page.value === "2";
								window.viva.postMessage(JSON.stringify({kind:ok ? "ready" : "error", text:"PDF reading page did not restore"}));
							})()`)
							reopenStage = 2
							return
						}
						t.Logf("native outline passed: %s", sample.name)
						index++
						started, checking = time.Time{}, false
						if index == len(samples) {
							finish(nil)
						}
					})
				}
			}
		}()
		return nil
	})
	if err != nil || failure != nil || !completed {
		t.Fatalf("native document outline: %v, %v, completed=%v", err, failure, completed)
	}
}

const outlineProbeStart = `(async () => {
	const panel = document.querySelector("#document-outline");
	const status = document.querySelector("#outline-status");
	const titles = () => [...panel.querySelectorAll(".outline-entry")];
	const waitFor = async (condition, failure = "outline wait timed out") => {
		const deadline = Date.now() + 6500;
		while (!condition()) {
			if (Date.now() >= deadline) {
				throw new Error(failure + ": " + status.textContent + " [" + titles().map(button => button.textContent).join(", ") + "]");
			}
			await new Promise(resolve => setTimeout(resolve, 25));
		}
	};
	try {
		const toggle = document.querySelector("#outline-toggle");
		if (!panel.hidden || toggle.hidden || toggle.disabled) throw new Error("incorrect outline toolbar state");
		toggle.click();
		if (panel.hidden) throw new Error("outline did not open");
`
const outlineProbeEnd = `
		window.editorxSetLanguage("en");
		await waitFor(() => document.documentElement.lang === "en" && toggle.textContent === "Outline");
		window.editorxSetLanguage("zh-CN");
		await waitFor(() => document.documentElement.lang === "zh-CN" && toggle.textContent === "标题");
		window.viva.postMessage(JSON.stringify({kind:"ready"}));
	} catch (error) {
		window.viva.postMessage(JSON.stringify({kind:"error", message:error.message, text:error.message}));
	}
})()`

const checkPDFOutlineJS = `
		await waitFor(() => titles().length === 2);
		const [first, second] = titles();
		if (first.textContent !== "Outline overview" || second.textContent !== "Outline details") {
			throw new Error("incorrect PDF title text");
		}
		const branch = first.closest("li");
		if (!branch.contains(second)) throw new Error("PDF nested headings were flat");
		const disclosure = branch.querySelector(".outline-disclosure");
		disclosure.click();
		if (!second.closest("ul").hidden || disclosure.getAttribute("aria-expanded") !== "false") {
			throw new Error("PDF outline branch did not collapse");
		}
		disclosure.click();
		second.click();
		await waitFor(() => document.querySelector("#page").value === "2" &&
			second.getAttribute("aria-current") === "location");
		const selection = getSelection();
		const range = document.createRange();
		await waitFor(() => {
			const span = document.querySelector('.page[data-page-number="2"] .textLayer span[role="presentation"]');
			if (span?.textContent !== "Outline details" || !span.getBoundingClientRect().width ||
				getComputedStyle(span).userSelect === "none") return false;
			selection.removeAllRanges();
			range.selectNodeContents(span);
			selection.addRange(range);
			return selection.toString() === "Outline details";
		}, "PDF text layer is not selectable");
		selection.removeAllRanges();
		toggle.click();
		if (!panel.hidden) throw new Error("PDF outline did not close");
`

func outlinePDFFixture(tagged bool) []byte {
	catalog := "<< /Type /Catalog /Pages 2 0 R /Outlines 8 0 R /Dests << /Details [4 0 R /Fit] >> >>"
	pages := [2]string{}
	streams := [2]string{}
	for i, title := range []string{"Outline overview", "Outline details"} {
		attributes := ""
		body := fmt.Sprintf("BT /F1 24 Tf 60 350 Td (%s) Tj ET", title)
		if tagged {
			attributes = fmt.Sprintf("/StructParents %d", i)
			body = fmt.Sprintf("/H%d <</MCID 0>> BDC %s EMC", i+1, body)
		}
		pages[i] = fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 500 420] /Resources << /Font << /F1 5 0 R >> >> /Contents %d 0 R %s >>", i+6, attributes)
		streams[i] = fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(body), body)
	}

	outline := []string{
		"<< /Type /Outlines /First 9 0 R /Last 9 0 R /Count 2 >>",
		"<< /Title (Outline overview) /Parent 8 0 R /Dest [3 0 R /Fit] /First 10 0 R /Last 10 0 R /Count 1 >>",
		"<< /Title (Outline details) /Parent 9 0 R /Dest /Details >>",
	}
	if tagged {
		catalog = "<< /Type /Catalog /Pages 2 0 R /StructTreeRoot 8 0 R /MarkInfo << /Marked true >> >>"
		outline = []string{
			"<< /Type /StructTreeRoot /K [9 0 R 10 0 R] /ParentTree 11 0 R >>",
			"<< /Type /StructElem /S /H1 /P 8 0 R /Pg 3 0 R /K 0 >>",
			"<< /Type /StructElem /S /H2 /P 8 0 R /Pg 4 0 R /K 0 >>",
			"<< /Nums [0 [9 0 R] 1 [10 0 R]] >>",
		}
	}
	return makeFixturePDF(append([]string{
		catalog, "<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>",
		pages[0], pages[1], "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>", streams[0], streams[1],
	}, outline...)...)
}
