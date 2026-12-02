package editor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
)

func TestIDETestSourceResolvedOnDemand(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "src", "test", "java", "demo", "Outer.java")
	report := filepath.Join(root, "target", "surefire-reports", "TEST-demo.Outer.xml")
	for path, content := range map[string]string{
		source: "package demo;\nclass Outer {\n  void duplicate() {}\n  class Inner {\n    void duplicate() {}\n  }\n}\n",
		report: `<testsuite><testcase name="duplicate" classname="demo.Outer$Inner"><failure message="expected">No source frame</failure></testcase></testsuite>`,
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var results mavenTestResults
	readMavenTestResults(context.Background(), []ideBuildTarget{{root, "Maven"}}, nil, "", &results)
	if len(results.cases) != 1 || results.cases[0].source != "" {
		t.Fatalf("reading the report should leave source discovery to navigation: %+v", results.cases)
	}
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	s := openTestSession(t, m)
	m.openIDETestSource(results.cases[0])
	if err := s.WaitFor(func(app.Snapshot) bool {
		return m.active != nil && m.active.doc.path == source
	}, 5*time.Second); err != nil {
		t.Fatalf("%v (status %q, error %q)", err, m.status, m.errorText)
	}
	editor := m.active.source.text
	if line := lspPositionAt(editor.CommittedString(), editor.ByteOffset(editor.Caret())).Line; line != 4 {
		t.Fatalf("expected the nested test method on line 5, landed on %d", line+1)
	}
}

func TestIDETestFailureDetailLimits(t *testing.T) {
	test := mavenTestCase{outcome: mavenTestFailed}
	test.recordFailure("short message", strings.Repeat("测", testFailureDetailLimit))
	if len(test.failureDetail) > testFailureDetailLimit || !utf8.ValidString(test.failureDetail) || !test.failureTruncated {
		t.Fatalf("incorrect per-case detail limit: %d bytes, truncated=%t", len(test.failureDetail), test.failureTruncated)
	}
	var results mavenTestResults
	for range testRunDetailLimit/testFailureDetailLimit + 2 {
		results.add(test)
	}
	if results.detailBytes > testRunDetailLimit || results.cases[len(results.cases)-1].failureDetail != "" ||
		!results.cases[len(results.cases)-1].failureTruncated || results.failures[0].failureDetail != "" {
		t.Fatalf("incorrect test-run detail limit: %d bytes", results.detailBytes)
	}

	m := newIDEEditorApp()
	for run := range 2 {
		var report mavenTestResults
		for index := range testRunDetailLimit / testFailureDetailLimit {
			test.name = fmt.Sprintf("test-%d-%d", run, index)
			report.add(test)
		}
		m.rememberIDETests(report)
	}
	older := m.ide.tests.results[ideTestResultKey(mavenTestCase{name: "test-0-0"})]
	recent := m.ide.tests.results[ideTestResultKey(test)]
	if older.outcome != mavenTestFailed || older.message != "short message" || older.failureDetail != "" || recent.failureDetail == "" {
		t.Fatal("the test explorer should retain old results and prioritize recent details")
	}
}
