package editor

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestUnavailableWordDraftIsStillExportable(t *testing.T) {
	draft := sampleDocx(t)
	office, err := restoreOffice(officeSession{Kind: "docx", Snapshot: draft, Dirty: true}, "草稿.docx")
	if err != nil {
		t.Fatal(err)
	}
	data, err := office.output()
	if err != nil || !bytes.Equal(data, draft) {
		t.Fatalf("existing Word draft bytes were lost: %v", err)
	}
}

func TestOfficeSnapshotServerReplacesOldContent(t *testing.T) {
	original := sampleWorkbook(t)
	office, err := restoreOffice(officeSession{Kind: "xlsx", Original: original}, "草稿.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	if err = office.serve("草稿.xlsx"); err != nil {
		t.Fatal(err)
	}
	defer office.close()
	book, err := office.workbook()
	if err != nil {
		t.Fatal(err)
	}
	first, err := json.Marshal(book)
	if err != nil {
		t.Fatal(err)
	}
	latest := append(bytes.Clone(first), '\n')
	post := func(revision string, body []byte) {
		t.Helper()
		request, _ := http.NewRequest("POST", office.url+"snapshot?revision="+revision, bytes.NewReader(body))
		request.Header.Set("Origin", strings.TrimSuffix(strings.Split(office.url, "/")[0]+"//"+strings.Split(office.url, "/")[2], "/"))
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusNoContent {
			t.Fatal(response.Status)
		}
	}
	post("2", latest)
	office.acceptSnapshot()
	post("1", first)
	response, err := http.Get(office.url + "document")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil || !bytes.Equal(body, latest) {
		t.Fatalf("reload did not receive latest snapshot: %v", err)
	}
	response, err = http.Get(office.url + "info")
	if err != nil {
		t.Fatal(err)
	}
	var info struct{ Revision int }
	err = json.NewDecoder(response.Body).Decode(&info)
	response.Body.Close()
	if err != nil || info.Revision != 2 {
		t.Fatalf("reload revision=%d: %v", info.Revision, err)
	}
	office.close()
	if office.serverContent != nil || office.received != nil {
		t.Fatal("closed server retained document buffers")
	}
	data, err := office.output()
	if err != nil || len(data) == 0 || !bytes.Equal(office.state.Snapshot, latest) {
		t.Fatalf("close discarded session draft: %v", err)
	}
	if response, err = http.Get(office.url + "info"); err == nil {
		response.Body.Close()
		t.Fatal("closed document still serves HTTP")
	}
}

func TestOfficeFlushTimerStopsAtCompletion(t *testing.T) {
	calls := 0
	office := &officeDocument{request: 3, pending: func(err error) {
		calls++
		if err != nil {
			t.Error(err)
		}
	}}
	timer := time.AfterFunc(time.Hour, func() {})
	office.flushTimer = timer
	office.finishFlush(2, nil)
	if calls != 0 || office.pending == nil {
		t.Fatal("stale completion consumed current request")
	}
	office.finishFlush(3, nil)
	if calls != 1 || office.pending != nil || office.flushTimer != nil || timer.Stop() {
		t.Fatal("completed request retained timer/callback")
	}
	office.finishFlush(3, nil)
	if calls != 1 {
		t.Fatal("completion called twice")
	}
	timer = time.AfterFunc(time.Hour, func() {})
	office.flushTimer, office.pending = timer, func(error) { calls++ }
	office.close()
	if office.pending != nil || office.flushTimer != nil || timer.Stop() || calls != 1 {
		t.Fatal("close retained pending request")
	}
}

func TestOfficeOpenFailureReleasesDocumentServer(t *testing.T) {
	office := &officeDocument{state: officeSession{Kind: "xlsx", Snapshot: []byte("draft")}}
	window := newEditorApp()
	window.webReady = true
	tab := &editorTab{office: office}
	for range 2 {
		window.openOffice(tab) // No native WebHost is attached.
		if office.errorText == "" || office.url == "" {
			t.Fatal("expected the web view to fail after the document server started")
		}
		if office.server != nil || office.serverContent != nil {
			office.close()
			t.Fatal("failed view retained its document server or content")
		}
		if string(office.state.Snapshot) != "draft" {
			t.Fatal("failed view discarded the draft")
		}
	}
}
