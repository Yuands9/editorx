package editor

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/xuri/excelize/v2"
)

func TestNativeOfficeEditing(t *testing.T) {
	if os.Getenv("VIVA_NATIVE_SMOKE") != "1" {
		t.Skip("native Office integration is opt-in")
	}
	directory := t.TempDir()
	setNativeWebViewProfile(t, directory)
	store, err := openSessionStore(filepath.Join(directory, "data"))
	if err != nil {
		t.Fatal(err)
	}
	sheetPath := filepath.Join(directory, "中文.xlsx")
	originalSheet := sampleWorkbook(t)
	if err := os.WriteFile(sheetPath, originalSheet, 0600); err != nil {
		t.Fatal(err)
	}
	m := newEditorApp()
	store.attach(m)
	m.load(sheetPath)
	sheetTab := m.active
	var failure error
	completed := false
	phase := 0
	var background *editorTab
	stop := make(chan struct{})
	defer close(stop)
	err = runNativeTestApplication(func(application *app.Application) error {
		if err := openEditorWindow(application, m); err != nil {
			return err
		}
		finish := func(err error) {
			if completed {
				return
			}
			completed = true
			failure = err
			sheetTab.office.close()
			application.Quit()
		}
		flushUnchanged := func(office *officeDocument, next func()) {
			office.mu.Lock()
			previous := office.received
			office.mu.Unlock()
			office.flush(func(err error) {
				if err != nil {
					finish(err)
					return
				}
				office.mu.Lock()
				current := office.received
				office.mu.Unlock()
				if len(current) != len(previous) || (len(current) > 0 && &current[0] != &previous[0]) {
					finish(fmt.Errorf("unchanged Office flush exported a duplicate document"))
					return
				}
				if office.pending != nil || office.flushTimer != nil {
					finish(fmt.Errorf("Office flush retained its completion timer"))
					return
				}
				next()
			})
		}
		deadline := time.Now().Add(80 * time.Second)
		go func() {
			ticker := time.NewTicker(100 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-stop:
					return
				case <-ticker.C:
					application.Post(func() {
						if completed {
							return
						}
						if time.Now().After(deadline) {
							finish(fmt.Errorf("Office timeout phase=%d, sheet=%s", phase, sheetTab.office.errorText))
							return
						}
						if m.showError && phase != 10 {
							finish(fmt.Errorf("Office error: %s", m.errorText))
							return
						}
						switch phase {
						case 0:
							if !sheetTab.office.ready {
								return
							}
							phase = 11
							flushUnchanged(sheetTab.office, func() {
								phase = 10
								sheetTab.office.view.Eval("document.dispatchEvent(new CompositionEvent('compositionstart',{data:'zhong'}));window.viva.postMessage(JSON.stringify({kind:'save'}))")
							})
						case 10:
							if !m.showError {
								return
							}
							if !strings.Contains(m.errorText, "中文选词") {
								finish(fmt.Errorf("composition save guard failed: %s", m.errorText))
								return
							}
							m.showError = false
							phase = 1
							sheetTab.office.view.Eval("document.dispatchEvent(new CompositionEvent('compositionend',{data:'中文'}))")
							sheetTab.office.view.Eval(`try { const sheet=window.office.workbook.getActiveSheet();sheet.getRange('A2').setValue(25);sheet.getRange('C2').setValue('=A2*B2'); }catch(e){window.viva.postMessage(JSON.stringify({kind:'error',message:String(e)}))}`)
						case 1:
							if !sheetTab.modified() {
								return
							}
							background = m.addTab(document{saved: "next tab"}, "notes.txt")
							m.activate(background)
							m.reclaimBackgroundPreviews(time.Now().Add(backgroundPreviewIdle))
							phase = 14
						case 14:
							if sheetTab.office.view != nil {
								return
							}
							disk, err := os.ReadFile(sheetPath)
							if err != nil || !bytes.Equal(disk, originalSheet) || sheetTab.office.server != nil ||
								!sheetTab.modified() || len(sheetTab.office.state.Snapshot) == 0 {
								finish(fmt.Errorf("reclaim must release the renderer and preserve unsaved changes: %v", err))
								return
							}
							m.activate(sheetTab)
							phase = 15
						case 15:
							if !sheetTab.office.ready {
								return
							}
							t.Log("reclaimed the hidden Office renderer and restored its unsaved workbook")
							phase = 2
							m.saveOfficeTab(sheetTab, false, func(saved bool) {
								if !saved {
									finish(fmt.Errorf("Excel save failed: %s", m.errorText))
									return
								}
								data, e := os.ReadFile(sheetPath)
								if e != nil {
									finish(e)
									return
								}
								book, e := excelize.OpenReader(bytes.NewReader(data))
								if e != nil {
									finish(e)
									return
								}
								defer book.Close()
								value, e := book.CalcCellValue("Sheet1", "C2")
								if e != nil || value != "75" {
									finish(fmt.Errorf("native formula %q: %v", value, e))
									return
								}
								finish(nil)
							})
						}
					})
				}
			}
		}()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !completed {
		t.Fatal("native loop stopped early")
	}
	if failure != nil {
		t.Fatal(failure)
	}
	t.Log("内嵌网页编辑器：XLSX 公式保存、中文输入保护、回收恢复和重复导出保护通过。")
}
