package editor

import (
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/gob"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const javaIndexDirectory = "java-indexes"
const javaWorkspaceCacheDirectory = "java-workspaces"
const javaIndexVersion = 2 // Bump when the cache format or declaration parser changes.
const maxJavaIndexDiskBytes = 256 << 20
const maxJavaIndexFiles = 20000

type javaIndexLimitedWriter struct {
	output    io.Writer
	remaining int
}

var errJavaIndexTooLarge = errors.New("Java index exceeds the disk cache limit")

func (writer *javaIndexLimitedWriter) Write(data []byte) (int, error) {
	if len(data) > writer.remaining {
		return 0, errJavaIndexTooLarge
	}
	written, err := writer.output.Write(data)
	writer.remaining -= written
	return written, err
}

type javaDiskHeader struct {
	Root    string
	Version int
	Files   int
}

type javaDiskParameter struct{ Name, Bound string }
type javaDiskMapping struct{ Paths, Verbs []string }
type javaDiskSpan struct{ Line, Column, Length uint32 }

type javaDiskMethod struct {
	Name, ReturnType                              string
	Parameters                                    []string
	TypeParameters                                []javaDiskParameter
	Mappings                                      []javaDiskMapping
	Offset, End                                   int
	Span                                          javaDiskSpan
	Generated, Static, Private, Varargs, Concrete bool
	JUnit                                         bool
}

type javaDiskVariable struct {
	Name, TypeName     string
	Start, End, Offset int
	Span               javaDiskSpan
}

type javaDiskType struct {
	Name, FullName, Kind   string
	Parents                []string
	TypeParameters         []javaDiskParameter
	Mappings               []javaDiskMapping
	Start, End             int
	Span                   javaDiskSpan
	Abstract, SuperBuilder bool
	Builder, BuilderOwner  int // One-based references within the same file.
	Methods                []javaDiskMethod
	Variables              []javaDiskVariable
	Spring                 []javaSpringBean
}

type javaDiskFile struct {
	Path, Package string
	Imports       []string
	Modified      int64
	Size          int64
	Digest        [32]byte // Optional in older Gob records.
	Types         []javaDiskType
}

func javaToDiskParameters(values []javaSourceParameter) []javaDiskParameter {
	if len(values) == 0 {
		return nil
	}
	items := make([]javaDiskParameter, len(values))
	for i, value := range values {
		items[i] = javaDiskParameter{value.name, value.bound}
	}
	return items
}

func javaFromDiskParameters(values []javaDiskParameter) []javaSourceParameter {
	if len(values) == 0 {
		return nil
	}
	items := make([]javaSourceParameter, len(values))
	for i, value := range values {
		items[i] = javaSourceParameter{value.Name, value.Bound}
	}
	return items
}

func javaToDiskMappings(values []javaSourceMapping) []javaDiskMapping {
	if len(values) == 0 {
		return nil
	}
	items := make([]javaDiskMapping, len(values))
	for i, value := range values {
		items[i] = javaDiskMapping{value.paths, value.verbs}
	}
	return items
}

func javaFromDiskMappings(values []javaDiskMapping) []javaSourceMapping {
	if len(values) == 0 {
		return nil
	}
	items := make([]javaSourceMapping, len(values))
	for i, value := range values {
		items[i] = javaSourceMapping{value.Paths, value.Verbs}
	}
	return items
}

func (s javaSourceSpan) disk() javaDiskSpan   { return javaDiskSpan{s.line, s.column, s.length} }
func (s javaDiskSpan) source() javaSourceSpan { return javaSourceSpan{s.Line, s.Column, s.Length} }

func (file *javaSourceFile) disk(root string) javaDiskFile {
	path, _ := filepath.Rel(root, file.path)
	record := javaDiskFile{Path: path, Package: file.packageName, Imports: file.imports,
		Modified: file.modified.UnixNano(), Size: file.size, Digest: file.digest, Types: make([]javaDiskType, len(file.types))}
	references := make(map[*javaSourceType]int, len(file.types))
	for i, typ := range file.types {
		references[typ] = i + 1
	}
	for i, typ := range file.types {
		saved := &record.Types[i]
		*saved = javaDiskType{Name: typ.name, FullName: typ.fullName, Kind: typ.kind, Parents: typ.parents,
			TypeParameters: javaToDiskParameters(typ.typeParameters), Mappings: javaToDiskMappings(typ.mappings),
			Start: typ.start, End: typ.end, Span: typ.location.disk(), Abstract: typ.abstract,
			SuperBuilder: typ.superBuilder, Builder: references[typ.builder], BuilderOwner: references[typ.builderOwner],
			Methods: make([]javaDiskMethod, len(typ.methods)), Variables: make([]javaDiskVariable, len(typ.variables))}
		if typ.spring != nil {
			saved.Spring = typ.spring.beans
		}
		for j, method := range typ.methods {
			saved.Methods[j] = javaDiskMethod{Name: method.name, ReturnType: method.returnType, Parameters: method.parameters,
				TypeParameters: javaToDiskParameters(method.typeParameters), Mappings: javaToDiskMappings(method.mappings),
				Offset: method.offset, End: method.end, Span: method.location.disk(), Generated: method.generated,
				Static: method.static, Private: method.private, Varargs: method.varargs, Concrete: method.concrete, JUnit: method.junit}
		}
		for j, variable := range typ.variables {
			saved.Variables[j] = javaDiskVariable{variable.name, variable.typeName, variable.start, variable.end, variable.offset, variable.location.disk()}
		}
	}
	return record
}

func (record javaDiskFile) source(root string) (*javaSourceFile, error) {
	if !filepath.IsLocal(record.Path) || !strings.EqualFold(filepath.Ext(record.Path), ".java") || record.Size < 0 || record.Size > 4<<20 {
		return nil, errors.New("invalid Java index record")
	}
	path := filepath.Join(root, record.Path)
	file := &javaSourceFile{path: path, uri: lspFileURI(path), packageName: record.Package, imports: record.Imports,
		modified: time.Unix(0, record.Modified), size: record.Size, digest: record.Digest, types: make([]*javaSourceType, len(record.Types))}
	for i, saved := range record.Types {
		file.types[i] = &javaSourceType{name: saved.Name, fullName: saved.FullName, kind: saved.Kind, parents: saved.Parents,
			typeParameters: javaFromDiskParameters(saved.TypeParameters), mappings: javaFromDiskMappings(saved.Mappings),
			start: saved.Start, end: saved.End, location: saved.Span.source(), abstract: saved.Abstract, superBuilder: saved.SuperBuilder,
			file: file, methods: make([]javaSourceMethod, len(saved.Methods)), variables: make([]javaSourceVariable, len(saved.Variables))}
		typ := file.types[i]
		if len(saved.Spring) != 0 {
			typ.spring = &javaSpringMetadata{beans: saved.Spring}
		}
		for j, method := range saved.Methods {
			typ.methods[j] = javaSourceMethod{name: method.Name, returnType: method.ReturnType, parameters: method.Parameters,
				typeParameters: javaFromDiskParameters(method.TypeParameters), mappings: javaFromDiskMappings(method.Mappings),
				offset: method.Offset, end: method.End, location: method.Span.source(), generated: method.Generated,
				static: method.Static, private: method.Private, varargs: method.Varargs, concrete: method.Concrete, junit: method.JUnit}
		}
		for j, variable := range saved.Variables {
			typ.variables[j] = javaSourceVariable{location: variable.Span.source(), name: variable.Name, typeName: variable.TypeName,
				start: variable.Start, end: variable.End, offset: variable.Offset}
		}
	}
	for i, saved := range record.Types {
		if saved.Builder < 0 || saved.Builder > len(file.types) || saved.BuilderOwner < 0 || saved.BuilderOwner > len(file.types) {
			return nil, errors.New("invalid Java builder reference")
		}
		if saved.Builder > 0 {
			file.types[i].builder = file.types[saved.Builder-1]
		}
		if saved.BuilderOwner > 0 {
			file.types[i].builderOwner = file.types[saved.BuilderOwner-1]
		}
	}
	file.shareNames(false)
	return file, nil
}

func ideIndexCacheDirectory(data string) string {
	override := os.Getenv("EDITORX_INDEX_CACHE")
	if filepath.IsAbs(override) && (data == "" || !gitPathWithin(data, override)) {
		return filepath.Clean(override)
	}
	base, err := os.UserCacheDir()
	if err == nil {
		cache := filepath.Join(base, "EditorX", "Cache", "ide")
		if data == "" || !gitPathWithin(data, cache) {
			return cache
		}
	}
	return ""
}

func javaIndexCachePath(directory, root string) string {
	key := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(root))))
	return filepath.Join(directory, javaIndexDirectory, fmt.Sprintf("%x.gob", key))
}

// Serialize writes and removals. A cleanup racing an indexing job invalidates
// that job's write ticket so the cache cannot immediately reappear.
var javaDiskCache = struct {
	sync.Mutex
	write   sync.Mutex
	epochs  map[string]uint64
	written map[string]uint64
	ticket  uint64
}{epochs: make(map[string]uint64), written: make(map[string]uint64)}

type javaIndexCacheWrite struct {
	path          string
	index         *javaSourceIndex
	epoch, ticket uint64
}

func removeJavaDiskIndex(path string) error {
	javaDiskCache.write.Lock()
	defer javaDiskCache.write.Unlock()
	javaDiskCache.Lock()
	javaDiskCache.epochs[path]++
	delete(javaDiskCache.written, path)
	javaDiskCache.Unlock()
	root, err := os.OpenRoot(filepath.Dir(filepath.Dir(path)))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	err = root.Remove(filepath.Join(javaIndexDirectory, filepath.Base(path)))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func decodeJavaIndexHeader(decoder *gob.Decoder) (javaDiskHeader, error) {
	var header javaDiskHeader
	err := decoder.Decode(&header)
	if err == nil && (!filepath.IsAbs(header.Root) || header.Files < 0 || header.Files > maxJavaIndexFiles) {
		err = errors.New("invalid Java index header")
	}
	return header, err
}

func openJavaIndex(input io.Reader) (io.ReadCloser, bool, error) {
	buffer := bufio.NewReader(input)
	signature, err := buffer.Peek(2)
	if err != nil {
		return nil, false, err
	}
	if signature[0] == 0x1f && signature[1] == 0x8b {
		reader, err := gzip.NewReader(buffer)
		return reader, false, err
	}
	return io.NopCloser(buffer), true, nil
}

func readJavaIndexHeader(input io.Reader) (javaDiskHeader, error) {
	reader, _, err := openJavaIndex(input)
	if err != nil {
		return javaDiskHeader{}, err
	}
	defer reader.Close()
	return decodeJavaIndexHeader(gob.NewDecoder(io.LimitReader(reader, 64<<10)))
}

func loadJavaDiskIndex(ctx context.Context, path, root string) (*javaSourceIndex, bool) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxJavaIndexDiskBytes {
		return nil, false
	}
	input, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer input.Close()
	reader, legacy, err := openJavaIndex(input)
	if err != nil {
		return nil, false
	}
	defer reader.Close()
	limited := &io.LimitedReader{R: reader, N: maxJavaIndexDiskBytes + 1}
	decoder := gob.NewDecoder(bufio.NewReaderSize(limited, 64<<10))
	header, err := decodeJavaIndexHeader(decoder)
	if err != nil || header.Version != javaIndexVersion || !strings.EqualFold(header.Root, root) {
		return nil, false
	}
	index := &javaSourceIndex{root: root, files: make(map[string]*javaSourceFile, header.Files)}
	for range header.Files {
		if ctx.Err() != nil {
			return nil, false
		}
		var record javaDiskFile
		if decoder.Decode(&record) != nil {
			return nil, false
		}
		file, err := record.source(root)
		if err != nil {
			return nil, false
		}
		index.files[strings.ToLower(file.path)] = file
	}
	// Read through the gzip trailer and reject extra records or outsize data.
	if len(index.files) != header.Files || decoder.Decode(nil) != io.EOF || limited.N == 0 {
		return nil, false
	}
	return index, legacy
}

func (pending *javaIndexCacheWrite) save(ctx context.Context) error {
	path, index := pending.path, pending.index
	if len(index.files) > maxJavaIndexFiles {
		return errJavaIndexTooLarge
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	javaDiskCache.write.Lock()
	defer javaDiskCache.write.Unlock()
	javaDiskCache.Lock()
	stale := javaDiskCache.epochs[path] != pending.epoch || javaDiskCache.written[path] > pending.ticket
	javaDiskCache.Unlock()
	if stale || ctx.Err() != nil {
		return ctx.Err()
	}
	err := writeFileAtomically(path, func(output io.Writer) error {
		compressed, err := gzip.NewWriterLevel(&javaIndexLimitedWriter{output: output, remaining: maxJavaIndexDiskBytes}, gzip.BestSpeed)
		if err != nil {
			return err
		}
		encoder := gob.NewEncoder(&javaIndexLimitedWriter{output: compressed, remaining: maxJavaIndexDiskBytes})
		if err := encoder.Encode(javaDiskHeader{index.root, javaIndexVersion, len(index.files)}); err != nil {
			return err
		}
		for _, file := range index.files {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := encoder.Encode(file.disk(index.root)); err != nil {
				return err
			}
		}
		return compressed.Close()
	})
	if err == nil {
		javaDiskCache.Lock()
		javaDiskCache.written[path] = pending.ticket
		javaDiskCache.Unlock()
	}
	return err
}

func refreshIDEJavaIndex(ctx context.Context, directory, root string, previous *javaSourceIndex, buffers map[string]string, progress func(int, int)) (*javaSourceIndex, error, error) {
	return refreshIDEJavaProjectIndex(ctx, directory, root, previous, buffers, progress, nil)
}

func refreshIDEJavaProjectIndex(ctx context.Context, directory, root string, previous *javaSourceIndex, buffers map[string]string, progress func(int, int), catalog *projectFileCatalog) (*javaSourceIndex, error, error) {
	index, pending, err := prepareIDEJavaProjectIndex(ctx, directory, root, previous, buffers, progress, catalog)
	if pending == nil {
		return index, nil, err
	}
	return index, pending.save(ctx), err
}

func prepareIDEJavaProjectIndex(ctx context.Context, directory, root string, previous *javaSourceIndex, buffers map[string]string, progress func(int, int), catalog *projectFileCatalog) (*javaSourceIndex, *javaIndexCacheWrite, error) {
	var pending *javaIndexCacheWrite
	var legacy bool
	if directory != "" {
		path := javaIndexCachePath(directory, root)
		javaDiskCache.Lock()
		javaDiskCache.ticket++
		pending = &javaIndexCacheWrite{path: path, epoch: javaDiskCache.epochs[path], ticket: javaDiskCache.ticket}
		javaDiskCache.Unlock()
		if previous == nil || !strings.EqualFold(previous.root, root) {
			previous, legacy = loadJavaDiskIndex(ctx, path, root)
		}
	}
	var files *projectFileSnapshot
	if catalog != nil {
		snapshot, err := catalog.current(ctx)
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		if err == nil && !snapshot.partial {
			files = snapshot
		}
	}
	index, changed, err := refreshJavaSourceIndexFromFiles(ctx, root, previous, buffers, progress, files)
	if err != nil || !(changed || legacy) || pending == nil || len(buffers) != 0 || len(index.files) == 0 && previous == nil {
		return index, nil, err
	}
	pending.index = index
	return index, pending, nil
}
