package editor

import (
	"bufio"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	coverageReportLimit = 32 << 20
	coverageLinesLimit  = 2 << 20
	coverageFileLimit   = 5000
	coverageMissed      = 1
	coveragePartial     = 2
	coverageCovered     = 3
)

type ideCoverageFile struct {
	lines  []byte
	digest [32]byte
}

type ideCoverageReport struct {
	root, path string
	files      map[string]*ideCoverageFile
}

type ideCoverageState struct {
	report  ideCoverageReport
	job     *ui.EffectState[ideCoverageReport, int]
	problem string
}

func readIDECoverage(ctx context.Context, root, path string) (ideCoverageReport, error) {
	input, err := os.Open(path)
	if err != nil {
		return ideCoverageReport{}, err
	}
	defer input.Close()
	info, err := input.Stat()
	if err != nil {
		return ideCoverageReport{}, err
	}
	if !info.Mode().IsRegular() || info.Size() > coverageReportLimit {
		return ideCoverageReport{}, errors.New(uiText("覆盖率报告必须是 32 MiB 以内的文件"))
	}
	report := ideCoverageReport{root: root, path: path, files: make(map[string]*ideCoverageFile)}
	budget := coverageLinesLimit
	var reportErr error
	mark := func(file *ideCoverageFile, line int, state byte) {
		if file == nil || line < 1 || reportErr != nil {
			return
		}
		if extra := line - len(file.lines); extra > 0 {
			if extra > budget {
				reportErr = errors.New(uiText("覆盖率报告包含过多源码行"))
				return
			}
			budget -= extra
			file.lines = append(file.lines, make([]byte, extra)...)
		}
		file.lines[line-1] = max(file.lines[line-1], state)
	}
	reader := &io.LimitedReader{R: input, N: coverageReportLimit + 1}
	if strings.EqualFold(filepath.Ext(path), ".xml") {
		err = readJaCoCoCoverage(ctx, reader, root, path, func(path string) *ideCoverageFile {
			return report.source(path, info.ModTime())
		}, mark)
	} else {
		err = readLCOVCoverage(ctx, reader, func(path string) *ideCoverageFile {
			if !filepath.IsAbs(path) {
				path = filepath.Join(root, filepath.FromSlash(path))
			}
			return report.source(path, info.ModTime())
		}, mark)
	}
	if err != nil {
		return ideCoverageReport{}, err
	}
	if reportErr != nil {
		return ideCoverageReport{}, reportErr
	}
	if len(report.files) > coverageFileLimit {
		return ideCoverageReport{}, errors.New(uiText("覆盖率报告包含过多源码文件"))
	}
	if reader.N < 1 {
		return ideCoverageReport{}, errors.New(uiText("覆盖率报告必须是 32 MiB 以内的文件"))
	}
	for key, file := range report.files {
		if len(file.lines) == 0 {
			delete(report.files, key)
		}
	}
	if len(report.files) == 0 {
		return ideCoverageReport{}, errors.New(uiText("报告没有匹配当前项目的有效源码行"))
	}
	return report, nil
}

func (report *ideCoverageReport) source(path string, reportTime time.Time) *ideCoverageFile {
	if !gitPathWithin(report.root, path) {
		return nil
	}
	key := strings.ToLower(filepath.Clean(path))
	if file := report.files[key]; file != nil {
		return file
	}
	if len(report.files) > coverageFileLimit {
		return nil
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.ModTime().After(reportTime) {
		return nil
	}
	file := &ideCoverageFile{}
	report.files[key] = file
	return file
}

func readLCOVCoverage(ctx context.Context, input io.Reader, open func(string) *ideCoverageFile, mark func(*ideCoverageFile, int, byte)) error {
	lines := bufio.NewScanner(input)
	lines.Buffer(make([]byte, 4096), 1<<20)
	var file *ideCoverageFile
	for lines.Scan() {
		if err := ctx.Err(); err != nil {
			return err
		}
		prefix, value, _ := strings.Cut(lines.Text(), ":")
		switch prefix {
		case "SF":
			file = open(value)
		case "end_of_record":
			file = nil
		case "DA":
			row, counts, _ := strings.Cut(value, ",")
			hits, _, _ := strings.Cut(counts, ",")
			line, lineErr := strconv.Atoi(row)
			count, countErr := strconv.ParseUint(hits, 10, 64)
			if lineErr != nil || countErr != nil {
				continue
			}
			state := byte(coverageMissed)
			if count > 0 {
				state = coverageCovered
			}
			mark(file, line, state)
		}
	}
	return lines.Err()
}

func readJaCoCoCoverage(ctx context.Context, input io.Reader, root, reportPath string, open func(string) *ideCoverageFile, mark func(*ideCoverageFile, int, byte)) error {
	decoder := xml.NewDecoder(input)
	var packagePath string
	var file *ideCoverageFile
	seenReport := false
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		switch tag := token.(type) {
		case xml.StartElement:
			switch tag.Name.Local {
			case "report":
				seenReport = true
			case "package":
				packagePath = xmlCoverageAttr(tag, "name")
			case "sourcefile":
				name := xmlCoverageAttr(tag, "name")
				relative := filepath.FromSlash(strings.TrimPrefix(packagePath+"/"+name, "/"))
				file = nil
				if filepath.IsLocal(relative) && filepath.Base(name) == name {
					for dir := filepath.Dir(reportPath); gitPathWithin(root, dir); dir = filepath.Dir(dir) {
						file = open(filepath.Join(dir, "src", "main", "java", relative))
						if file == nil {
							file = open(filepath.Join(dir, "src", "test", "java", relative))
						}
						if file != nil || strings.EqualFold(dir, root) || filepath.Dir(dir) == dir {
							break
						}
					}
					if file == nil {
						file = open(filepath.Join(root, "src", "main", "java", relative))
						if file == nil {
							file = open(filepath.Join(root, "src", "test", "java", relative))
						}
					}
				}
			case "line":
				if file == nil {
					continue
				}
				line, _ := strconv.Atoi(xmlCoverageAttr(tag, "nr"))
				missed, _ := strconv.Atoi(xmlCoverageAttr(tag, "mi"))
				covered, _ := strconv.Atoi(xmlCoverageAttr(tag, "ci"))
				missedBranches, _ := strconv.Atoi(xmlCoverageAttr(tag, "mb"))
				state := byte(coverageMissed)
				if covered > 0 {
					state = coverageCovered
					if missed > 0 || missedBranches > 0 {
						state = coveragePartial
					}
				}
				if missed > 0 || covered > 0 {
					mark(file, line, state)
				}
			}
		case xml.EndElement:
			if tag.Name.Local == "sourcefile" {
				file = nil
			}
		}
	}
	if !seenReport {
		return errors.New(uiText("请选择 JaCoCo XML 或 LCOV 报告"))
	}
	return nil
}

func xmlCoverageAttr(element xml.StartElement, name string) string {
	for _, attribute := range element.Attr {
		if attribute.Name.Local == name {
			return attribute.Value
		}
	}
	return ""
}

func (m *editorApp) importIDECoverage() {
	root := m.currentToolbarProject()
	if root == "" {
		return
	}
	paths, err := app.OpenFiles(app.OpenFileOptions{Title: uiText("导入测试覆盖率…"), Filters: []app.FileFilter{
		{Name: "JaCoCo / LCOV", Pattern: "*.xml;*.info;*.lcov"},
	}})
	if err != nil {
		m.fail(err)
		return
	}
	if len(paths) != 0 {
		m.loadIDECoverage(root, paths[0])
	}
}

func (m *editorApp) loadIDECoverage(root, path string) {
	state := &m.ide.coverage
	state.problem = ""
	state.job = ui.NewEffect[ideCoverageReport, int](func(ctx context.Context) (ideCoverageReport, error) {
		return readIDECoverage(ctx, root, path)
	})
	m.invalidator.Invalidate()
}

func (m *editorApp) clearIDECoverage() {
	m.ide.coverage = ideCoverageState{}
	for _, tab := range m.tabs {
		tab.source.view.Snapshot.LineNumberAccents = nil
	}
}

func (m *editorApp) updateIDECoverage(c ui.C) {
	state := &m.ide.coverage
	if state.job == nil {
		return
	}
	ui.Effect(c, state.job, 0)
	report, err, ready := state.job.Take()
	if !ready {
		return
	}
	state.job = nil
	if err != nil {
		state.problem = err.Error()
		return
	}
	if slices.ContainsFunc(m.projectDirectories(), func(path string) bool { return strings.EqualFold(path, report.root) }) {
		m.clearIDECoverage()
		state.report = report
	}
}

func (m *editorApp) markIDECoverage(tab *editorTab) {
	snapshot := &tab.source.view.Snapshot
	snapshot.LineNumberAccents = nil
	if tab.largeText != nil || tab.doc.path == "" || m.ide.coverage.report.files == nil {
		return
	}
	file := m.ide.coverage.report.files[strings.ToLower(filepath.Clean(tab.doc.path))]
	if file == nil || tab.modified() {
		return
	}
	if file.digest == ([32]byte{}) {
		file.digest = tab.doc.diskHash
	}
	if file.digest == tab.doc.diskHash {
		snapshot.LineNumberAccents = file.lines
		snapshot.LineNumberAccentColors = [4]gfx.Color{{}, m.theme.Danger, gfx.RGB(205, 151, 45), m.theme.Success}
	}
}

func (m *editorApp) coverageToolbar(c ui.C, blocked bool) {
	state := &m.ide.coverage
	ui.Row(c).Gap(5).FillWidth().Items(ui.Center).Children(func() {
		if ui.Button(c.Part("import"), uiText("导入测试覆盖率…")).Ghost().Height(26).
			Disabled(blocked || state.job != nil || m.currentToolbarProject() == "").Clicked() {
			c.After(m.importIDECoverage)
		}
		if state.report.path != "" || state.job != nil {
			if ui.Button(c.Part("clear"), uiText("清除覆盖率")).Ghost().Height(26).Disabled(blocked).Clicked() {
				c.After(m.clearIDECoverage)
			}
		}
	})
	switch {
	case state.job != nil:
		ui.Text(c, uiText("正在读取覆盖率…")).Muted().FontSize(11)
	case state.problem != "":
		ui.Wrap(c, state.problem).Muted().FontSize(11)
	case state.report.path != "":
		ui.Text(c, fmt.Sprintf(uiText("覆盖率 · %s · %d 个文件"), filepath.Base(state.report.path), len(state.report.files))).
			Muted().Ellipsis().FontSize(11)
		ui.Text(c, uiText("绿色已覆盖，黄色部分覆盖，红色未覆盖")).Muted().Ellipsis().FontSize(11)
	}
}
