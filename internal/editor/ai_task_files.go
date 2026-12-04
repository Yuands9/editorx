package editor

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	aiTaskPageBytes = 4096
	aiTaskFileLimit = 4 << 20
)

var errAITaskFileLimit = errors.New("附件超过本次读取的大小上限")
var errAITaskFileChanged = errors.New("附件内容已变更，请从 offset 0 重新读取")

type aiTaskFile struct {
	target   aiTarget
	root     *os.Root
	relative string
	loaded   bool
}

type aiTaskFiles struct {
	partial bool
	initial []aiTarget
	entries []aiTaskFile
	roots   []*os.Root
	// A replacement requires consecutive pages of the same text, starting at zero.
	progress map[int]aiTaskReadProgress
}

type aiTaskReadProgress struct {
	hash [32]byte
	end  int
}

func (files *aiTaskFiles) count() int { return len(files.entries) }

func (files *aiTaskFiles) close() {
	for _, root := range files.roots {
		root.Close()
	}
}

// Implicit project access skips hidden paths and common credential files. Users can still attach a specific file explicitly.
func aiWorkspaceFile(relative string) bool {
	for _, part := range strings.Split(filepath.ToSlash(relative), "/") {
		name := strings.ToLower(part)
		if strings.HasPrefix(name, ".") || javaSourceDirectoryExcluded(name) || name == "secrets" || name == "credentials" {
			return false
		}
	}
	name := strings.ToLower(filepath.Base(relative))
	switch filepath.Ext(name) {
	case ".pem", ".key", ".pfx", ".p12", ".jks", ".keystore", ".kdbx":
		return false
	}
	return !strings.HasPrefix(name, "credentials.") && !strings.HasPrefix(name, "secrets.")
}

// The caller closes the directory handles after the last turn of this task.
func (snapshot aiRequestContext) taskFiles(ctx context.Context) (_ *aiTaskFiles, err error) {
	files := &aiTaskFiles{}
	defer func() {
		if err != nil {
			files.close()
		}
	}()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	folders := snapshot.contentFolders()
	seen := make(map[string]bool)
	tabs := make(map[int]bool)
	for _, target := range snapshot.files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		key := strings.ToLower(filepath.Clean(target.path))
		if target.path != "" && seen[key] || target.file.ID != 0 && tabs[target.file.ID] {
			continue
		}
		if target.file.ID == 0 {
			entry := aiTaskFile{target: aiTarget{path: target.path, file: aiFileContext{ID: -files.count() - 1}}}
			target, err = entry.load(ctx, directorySearchFileLimit)
			if err != nil {
				if errors.Is(err, errAITaskFileLimit) {
					err = errors.New(uiText("文件超过 64 MiB"))
				}
				return nil, fmt.Errorf(uiText("无法读取附件 %s：%w"), aiPathName(entry.target.path), err)
			}
		}
		for _, folder := range folders {
			if relative, inside := aiRelativeTo(folder, target.path); inside {
				target.file.Path = filepath.ToSlash(filepath.Join(aiPathName(folder), relative))
				break
			}
		}
		files.initial = append(files.initial, target)
		files.entries = append(files.entries, aiTaskFile{target: target, loaded: true})
		seen[key], tabs[target.file.ID] = true, true
	}
	for _, folder := range folders {
		implicit := strings.EqualFold(folder, snapshot.project)
		root, err := os.OpenRoot(folder)
		if err != nil {
			return nil, fmt.Errorf(uiText("无法读取附件文件夹 %s：%w"), aiPathName(folder), err)
		}
		files.roots = append(files.roots, root)
		add := func(path, relative string) error {
			key := strings.ToLower(path)
			if seen[key] || !aiTextPath(path) || implicit && !aiWorkspaceFile(relative) {
				return nil
			}
			if files.count() >= projectCatalogLimit {
				return errors.New(uiText("附件目录过大，请选择具体子目录"))
			}
			target, open := snapshot.drafts[key]
			if !open {
				target = aiTarget{path: path, file: aiFileContext{
					ID: -files.count() - 1, Name: filepath.Base(path), Format: documentFormat(path), Scope: "整份文件",
				}}
			}
			target.file.Path = filepath.ToSlash(filepath.Join(aiPathName(folder), relative))
			files.entries = append(files.entries, aiTaskFile{target: target, root: root, relative: filepath.ToSlash(relative), loaded: open})
			seen[key] = true
			return nil
		}
		if implicit {
			listing := readPaletteProject(ctx, paletteProjectSource{
				root: folder, catalog: snapshot.projectCatalog, repositories: snapshot.projectRepositories,
			})
			files.partial = listing.partial
			if snapshot.activeFile != "" {
				active := filepath.Join(folder, filepath.FromSlash(snapshot.activeFile))
				if slices.Contains(listing.paths, active) {
					if err := add(active, snapshot.activeFile); err != nil {
						return nil, err
					}
				}
			}
			for _, path := range listing.paths {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				if files.count() >= paletteFileLimit {
					files.partial = true
					break
				}
				if relative, inside := aiRelativeTo(folder, path); inside {
					if err := add(path, relative); err != nil {
						return nil, err
					}
				}
			}
			continue
		}
		err = fs.WalkDir(root.FS(), ".", func(relative string, entry fs.DirEntry, walkErr error) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() && relative != "." && javaSourceDirectoryExcluded(entry.Name()) {
				return fs.SkipDir
			}
			if !entry.Type().IsRegular() {
				return nil
			}
			return add(filepath.Join(folder, filepath.FromSlash(relative)), relative)
		})
		if err != nil {
			return nil, fmt.Errorf(uiText("无法读取附件文件夹 %s：%w"), aiPathName(folder), err)
		}
	}
	return files, nil
}

func (entry aiTaskFile) load(ctx context.Context, limit int) (aiTarget, error) {
	target := entry.target
	if err := ctx.Err(); err != nil {
		return aiTarget{}, err
	}
	if entry.loaded {
		if len(target.file.Text) > limit {
			return aiTarget{}, errAITaskFileLimit
		}
		return target, nil
	}
	if !aiTextPath(target.path) {
		return aiTarget{}, errAINonTextFile
	}
	var file *os.File
	var err error
	if entry.root == nil {
		file, err = os.Open(target.path)
	} else {
		file, err = entry.root.Open(filepath.FromSlash(entry.relative))
	}
	if err != nil {
		return aiTarget{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return aiTarget{}, err
	}
	if !info.Mode().IsRegular() {
		return aiTarget{}, errAINonTextFile
	}
	if info.Size() > int64(limit) {
		return aiTarget{}, errAITaskFileLimit
	}
	reader := largeEditContextReader{ctx: ctx, Reader: file}
	data, err := io.ReadAll(io.LimitReader(reader, int64(limit)+1))
	if err != nil {
		return aiTarget{}, err
	}
	if len(data) > limit {
		return aiTarget{}, errAITaskFileLimit
	}
	doc, err := decodeDocument(target.path, data)
	if err != nil {
		return aiTarget{}, err
	}
	if len(doc.saved) > limit {
		return aiTarget{}, errAITaskFileLimit
	}
	target.file.Name, target.file.Format, target.file.Scope = filepath.Base(target.path), documentFormat(target.path), "整份文件"
	target.file.Text, target.base, target.end = doc.saved, doc.saved, len(doc.saved)
	return target, nil
}

// A few small neighbors can be included directly, preserving the existing one-call interaction.
func (files *aiTaskFiles) smallTargets(ctx context.Context, maxBytes int) ([]aiTarget, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if files.count() == len(files.initial) {
		return files.initial, true, nil
	}
	entries := files.entries[len(files.initial):]
	if len(entries) > 4 {
		return nil, false, nil
	}
	targets := slices.Clone(files.initial)
	for _, entry := range entries {
		target, err := entry.load(ctx, maxBytes)
		if errors.Is(err, errTextEncoding) || errors.Is(err, errTextPE) || errors.Is(err, errTextHasNUL) ||
			errors.Is(err, errFileProtected) || errors.Is(err, errAINonTextFile) {
			continue
		}
		if err != nil {
			// A missing, locked or oversized neighbor must not block reading other attachments.
			return nil, false, ctx.Err()
		}
		if target.file.ID < 0 {
			target.file.ID = -len(targets) - 1
		}
		targets = append(targets, target)
		maxBytes -= len(target.file.Text)
	}
	return targets, true, nil
}

type aiTaskFileHit struct {
	ID          int    `json:"id"`
	Path        string `json:"path"`
	MatchOffset *int   `json:"match_offset,omitempty"`
	Excerpt     string `json:"excerpt,omitempty"`
}

type aiTaskFilePage struct {
	Files      []aiTaskFileHit `json:"files,omitempty"`
	ID         int             `json:"id,omitempty"`
	Text       *string         `json:"text,omitempty"`
	NextOffset *int            `json:"next_offset,omitempty"`
	Skipped    int             `json:"skipped,omitempty"`
}

// Trim bounded text only at UTF-8 boundaries. Offsets in read/search results are byte offsets.
func aiTaskTextEnd(value string, end int) int {
	end = min(end, len(value))
	for end > 0 && end < len(value) && !utf8.RuneStart(value[end]) {
		end--
	}
	return end
}

func (files *aiTaskFiles) tool(ctx context.Context, call aiTaskCall) (string, []aiTarget, error) {
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	if call.Offset < 0 {
		return "", nil, errors.New("offset 必须为非负整数")
	}
	var page aiTaskFilePage
	var editable []aiTarget
	switch call.Tool {
	case "list", "search":
		if call.Offset > files.count() {
			return "", nil, errors.New("offset 超出附件目录范围")
		}
		search := call.Tool == "search"
		if len(call.Query) > 512 || search && strings.TrimSpace(call.Query) == "" {
			return "", nil, errors.New("搜索内容不能为空且不得超过 512 字节")
		}
		end := files.count()
		if search {
			end = call.Offset + min(32, end-call.Offset)
		}
		pathQuery := strings.ToLower(call.Query)
		for index := call.Offset; index < end; index++ {
			if err := ctx.Err(); err != nil {
				return "", nil, err
			}
			entry := files.entries[index]
			path := entry.target.file.Path
			if path == "" {
				path = entry.target.file.Name
			}
			if !search && pathQuery != "" && !strings.Contains(strings.ToLower(path), pathQuery) {
				continue
			}
			hit := aiTaskFileHit{ID: entry.target.file.ID, Path: path[:aiTaskTextEnd(path, 512)]}
			if search {
				target, err := entry.load(ctx, aiTaskFileLimit)
				if err := ctx.Err(); err != nil {
					return "", nil, err
				}
				if err != nil {
					page.Skipped++
					continue
				}
				value := target.file.Text
				at := strings.Index(value, call.Query)
				if at < 0 && !strings.Contains(path, call.Query) {
					continue
				}
				if at >= 0 {
					hit.MatchOffset = &at
					hit.Excerpt = value[at:aiTaskTextEnd(value, at+240)]
				}
			}
			page.Files = append(page.Files, hit)
			if len(page.Files) == 32 {
				end = index + 1
				break
			}
		}
		if end < files.count() {
			page.NextOffset = &end
		}
	case "read":
		index := slices.IndexFunc(files.entries, func(entry aiTaskFile) bool { return entry.target.file.ID == call.ID })
		if index < 0 {
			return "", nil, errors.New("附件 ID 不在本任务范围内")
		}
		progress, previouslyRead := files.progress[call.ID]
		target, err := files.entries[index].load(ctx, aiTaskFileLimit)
		if err != nil {
			if previouslyRead && ctx.Err() == nil {
				return "", nil, errAITaskFileChanged
			}
			return "", nil, err
		}
		value := target.file.Text
		hash := sha256.Sum256([]byte(value))
		if previouslyRead && progress.hash != hash {
			delete(files.progress, call.ID)
			return "", nil, errAITaskFileChanged
		}
		if call.Offset > len(value) || call.Offset < len(value) && !utf8.RuneStart(value[call.Offset]) {
			return "", nil, errors.New("offset 超出文本范围或不在 UTF-8 字符边界")
		}
		end := aiTaskTextEnd(value, call.Offset+aiTaskPageBytes)
		part := value[call.Offset:end]
		page.ID, page.Text = call.ID, &part
		if end < len(value) {
			page.NextOffset = &end
		}
		if call.Offset == 0 || call.Offset == progress.end {
			progress.end = end
			if end == len(value) {
				editable = []aiTarget{target}
			}
		}
		if files.progress == nil {
			files.progress = make(map[int]aiTaskReadProgress)
		}
		progress.hash = hash
		files.progress[call.ID] = progress
	default:
		return "", nil, errors.New("未知的附件工具")
	}
	data, err := json.Marshal(page)
	return string(data), editable, err
}
