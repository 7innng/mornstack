package planner

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/7innng/mornstack/internal/model"
)

const (
	maxProjectEntries = 20000
	maxSourceBytes    = 512 << 10
	maxSearchBytes    = 8 << 20
)

var excludedProjectDirs = map[string]bool{
	"node_modules": true, "vendor": true, "dist": true, "build": true, "out": true,
	"target": true, "coverage": true, "bin": true, "obj": true, "packages": true,
	"__pycache__": true, "pods": true, "wailsjs": true, "x64": true, "x86": true,
}

var projectTextExtensions = map[string]bool{
	".c": true, ".cc": true, ".cpp": true, ".h": true, ".hh": true, ".hpp": true, ".rc": true,
	".cs": true, ".xaml": true, ".sln": true, ".vcxproj": true, ".csproj": true, ".props": true,
	".go": true, ".rs": true, ".swift": true, ".java": true, ".kt": true, ".py": true, ".php": true,
	".rb": true, ".js": true, ".jsx": true, ".ts": true, ".tsx": true, ".mjs": true, ".cjs": true,
	".vue": true, ".svelte": true, ".html": true, ".css": true, ".scss": true, ".json": true,
	".xml": true, ".yml": true, ".yaml": true, ".toml": true, ".md": true, ".txt": true,
	".sql": true, ".prisma": true, ".graphql": true, ".proto": true, ".dart": true, ".sh": true,
	".ps1": true, ".cmake": true, ".gradle": true, ".ui": true, ".resx": true, ".ipynb": true,
}

type projectReader struct {
	root      *os.Root
	paths     []string
	inventory map[string]bool
	observed  map[string]bool
	remaining int
	limited   bool
}

type fileList struct {
	Paths     []string `json:"paths"`
	Next      int      `json:"nextOffset"`
	Truncated bool     `json:"indexLimited"`
}

type fileExcerpt struct {
	Path      string `json:"path"`
	StartLine int    `json:"startLine"`
	Lines     string `json:"text"`
	NextLine  int    `json:"nextLine"`
}

type lineMatch struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Text string `json:"text"`
}

func openProjectReader(ctx context.Context, directory string) (*projectReader, error) {
	rootPath, err := canonicalDir(directory)
	if err != nil || rootPath != directory || strings.HasPrefix(rootPath, `\\`) {
		return nil, model.NewError(model.InvalidInput, "项目目录不可读，请重新选择本机目录。")
	}
	root, err := openProjectRoot(rootPath)
	if err != nil {
		return nil, model.NewError(model.InvalidInput, "项目目录不可读，请检查文件权限。")
	}
	reader := &projectReader{root: root, inventory: make(map[string]bool), observed: make(map[string]bool), remaining: maxProjectEntries}
	if err := reader.index(ctx, root, "", 0); err != nil {
		root.Close()
		if ctx.Err() != nil {
			return nil, contextError(ctx.Err())
		}
		return nil, model.NewError(model.InvalidInput, "无法读取项目目录，请检查文件权限。")
	}
	slices.Sort(reader.paths)
	return reader, nil
}

func openProjectRoot(directory string) (*os.Root, error) {
	volume := filepath.VolumeName(directory) + string(filepath.Separator)
	if !localProjectVolume(volume) {
		return nil, fs.ErrPermission
	}
	root, err := os.OpenRoot(volume)
	if err != nil {
		return nil, err
	}
	relative, err := filepath.Rel(volume, directory)
	if err != nil {
		root.Close()
		return nil, err
	}
	if relative == "." {
		return root, nil
	}
	for _, part := range strings.Split(filepath.ToSlash(relative), "/") {
		child, err := projectSubdir(root, part)
		root.Close()
		if err != nil {
			return nil, err
		}
		root = child
	}
	return root, nil
}

func (r *projectReader) index(ctx context.Context, root *os.Root, prefix string, depth int) error {
	dir, err := root.Open(".")
	if err != nil {
		return err
	}
	defer dir.Close()
	for r.remaining > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		entries, err := dir.ReadDir(min(128, r.remaining))
		for _, entry := range entries {
			r.remaining--
			name := entry.Name()
			if excludedProjectName(name) {
				continue
			}
			rel := path.Join(prefix, name)
			if len(rel) > 512 {
				r.limited = true
				continue
			}
			if entry.IsDir() {
				if excludedProjectDirs[strings.ToLower(name)] {
					continue
				}
				if depth >= 12 {
					r.limited = true
					continue
				}
				child, err := projectSubdir(root, name)
				if err != nil {
					continue
				}
				_ = r.index(ctx, child, rel, depth+1)
				child.Close()
				if r.remaining == 0 {
					break
				}
			} else if entry.Type().IsRegular() && projectTextName(name) {
				r.paths = append(r.paths, rel)
				r.inventory[rel] = true
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
	r.limited = true
	return nil
}

func excludedProjectName(name string) bool {
	lower := strings.ToLower(name)
	if strings.HasPrefix(lower, ".") || !filepath.IsLocal(name) || strings.ContainsAny(name, "\\:\r\n\t") {
		return true
	}
	for _, part := range []string{".env", "secret", "credential", "id_rsa", "id_ed25519", "private_key"} {
		if strings.Contains(lower, part) {
			return true
		}
	}
	return lower == "package-lock.json" || lower == "go.sum" || lower == "composer.lock"
}

func projectTextName(name string) bool {
	lower := strings.ToLower(name)
	return projectTextExtensions[path.Ext(lower)] || lower == "makefile" || lower == "dockerfile" || lower == "go.mod"
}

func projectSubdir(parent *os.Root, name string) (*os.Root, error) {
	before, err := parent.Lstat(name)
	if err != nil || !before.IsDir() || !plainProjectEntry(before) {
		return nil, fs.ErrPermission
	}
	child, err := parent.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	after, err := child.Stat(".")
	if err != nil || !plainProjectEntry(after) || !os.SameFile(before, after) {
		child.Close()
		return nil, fs.ErrPermission
	}
	return child, nil
}

func (r *projectReader) source(rel string, limit int) ([]byte, int, error) {
	// Only exact names enumerated under the selected root are accepted.
	if !r.inventory[rel] {
		return nil, 0, fs.ErrPermission
	}
	root := r.root
	parts := strings.Split(rel, "/")
	for _, part := range parts[:len(parts)-1] {
		child, err := projectSubdir(root, part)
		if err != nil {
			return nil, 0, err
		}
		defer child.Close()
		root = child
	}
	name := parts[len(parts)-1]
	before, err := root.Lstat(name)
	if err != nil || !before.Mode().IsRegular() || !plainProjectEntry(before) || before.Size() > int64(limit) {
		return nil, 0, fs.ErrPermission
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, 0, err
	}
	defer file.Close()
	after, err := file.Stat()
	if err != nil || !after.Mode().IsRegular() || !plainProjectEntry(after) || !os.SameFile(before, after) || !singleProjectLink(file, after) {
		return nil, 0, fs.ErrPermission
	}
	data, err := io.ReadAll(io.LimitReader(file, int64(limit)+1))
	bytesRead := len(data)
	if err != nil || bytesRead > limit {
		return nil, bytesRead, fs.ErrPermission
	}
	if len(data) >= 2 && (bytes.HasPrefix(data, []byte{0xff, 0xfe}) || bytes.HasPrefix(data, []byte{0xfe, 0xff})) {
		var order binary.ByteOrder = binary.LittleEndian
		if data[0] == 0xfe {
			order = binary.BigEndian
		}
		units := make([]uint16, (len(data)-2)/2)
		for i := range units {
			units[i] = order.Uint16(data[2+i*2:])
		}
		data = []byte(string(utf16.Decode(units)))
	}
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) != -1 {
		return nil, bytesRead, fs.ErrPermission
	}
	return data, bytesRead, nil
}

func projectPrefix(dir string) (string, bool) {
	if dir == "." {
		return "", true
	}
	if !fs.ValidPath(dir) || strings.ContainsAny(dir, "\\:") {
		return "", false
	}
	return dir + "/", true
}

func (r *projectReader) list(dir string, offset int) (fileList, error) {
	prefix, ok := projectPrefix(dir)
	if !ok || offset < 0 {
		return fileList{}, fs.ErrInvalid
	}
	out := fileList{Paths: []string{}, Truncated: r.limited}
	matched := 0
	for _, rel := range r.paths {
		if !strings.HasPrefix(rel, prefix) {
			continue
		}
		matched++
		if matched <= offset {
			continue
		}
		if len(out.Paths) == 80 {
			out.Next = offset + len(out.Paths)
			break
		}
		out.Paths = append(out.Paths, rel)
	}
	return out, nil
}

func (r *projectReader) read(rel string, start, count int) (fileExcerpt, error) {
	if start < 1 || count < 1 {
		return fileExcerpt{}, fs.ErrInvalid
	}
	data, _, err := r.source(rel, maxSourceBytes)
	if err != nil {
		return fileExcerpt{}, err
	}
	lines := strings.Split(string(data), "\n")
	if start > len(lines) {
		return fileExcerpt{}, fs.ErrInvalid
	}
	end := min(len(lines), start-1+min(count, 90))
	var result strings.Builder
	line := start - 1
	for ; line < end; line++ {
		text := strings.TrimSuffix(lines[line], "\r")
		if len(text) > 1600 {
			text = truncateUTF8(text, 1597) + "…"
		}
		if result.Len()+len(text)+1 > 12<<10 {
			break
		}
		result.WriteString(text)
		result.WriteByte('\n')
	}
	excerpt := fileExcerpt{Path: rel, StartLine: start, Lines: result.String()}
	if line < len(lines) {
		excerpt.NextLine = line + 1
	}
	return excerpt, nil
}

func (r *projectReader) search(ctx context.Context, dir, query string) ([]lineMatch, bool, error) {
	prefix, ok := projectPrefix(dir)
	query = strings.ToLower(strings.TrimSpace(query))
	if !ok || query == "" || len(query) > 160 {
		return nil, false, fs.ErrInvalid
	}
	matches := []lineMatch{}
	budget := maxSearchBytes
	files := 0
	for _, rel := range r.paths {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		if !strings.HasPrefix(rel, prefix) {
			continue
		}
		if budget < maxSourceBytes || files == 500 || len(matches) == 24 {
			return matches, true, nil
		}
		files++
		data, bytesRead, err := r.source(rel, maxSourceBytes)
		budget -= bytesRead
		if err != nil {
			continue
		}
		line := 0
		for value := range strings.SplitSeq(string(data), "\n") {
			line++
			if !strings.Contains(strings.ToLower(value), query) {
				continue
			}
			matches = append(matches, lineMatch{Path: rel, Line: line, Text: truncateUTF8(strings.TrimSpace(value), 500)})
			if len(matches) == 24 {
				return matches, true, nil
			}
		}
	}
	return matches, r.limited, nil
}
