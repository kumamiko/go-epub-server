package server

import (
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type fsEntry struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	IsDir   bool   `json:"isDir"`
	Size    int64  `json:"size"`
	IsEPUB  bool   `json:"isEpub"`
	ModTime int64  `json:"mtime"`
}

type fsListing struct {
	Path      string    `json:"path"`
	Parent    string    `json:"parent"`
	Entries   []fsEntry `json:"entries"`
	Roots     []fsEntry `json:"roots"`
	IsWindows bool      `json:"isWindows"`
	Home      string    `json:"home"`
}

func isWindows() bool { return os.PathSeparator == '\\' }

// systemRoots 返回可用的根节点：Windows 枚举盘符，Unix 列出常见挂载点
func systemRoots() []fsEntry {
	var roots []fsEntry
	if isWindows() {
		for c := 'C'; c <= 'Z'; c++ {
			p := string(c) + ":\\"
			if info, err := os.Stat(p); err == nil && info.IsDir() {
				roots = append(roots, fsEntry{Name: string(c) + ":", Path: p, IsDir: true})
			}
		}
		return roots
	}
	roots = append(roots, fsEntry{Name: "/", Path: "/", IsDir: true})
	seen := map[string]bool{"/": true}
	for _, p := range []string{"/home", "/mnt", "/media", "/data", "/srv", "/opt", "/root"} {
		if info, err := os.Stat(p); err == nil && info.IsDir() && !seen[p] {
			roots = append(roots, fsEntry{Name: p, Path: p, IsDir: true})
			seen[p] = true
		}
	}
	if home, err := os.UserHomeDir(); err == nil && !seen[home] {
		roots = append([]fsEntry{{Name: "~ " + home, Path: home, IsDir: true}}, roots...)
	}
	return roots
}

// handleFSList 浏览服务器文件系统，仅返回目录与 EPUB 文件
func (s *Server) handleFSList(w http.ResponseWriter, r *http.Request) {
	home, _ := os.UserHomeDir()
	raw := strings.TrimSpace(r.URL.Query().Get("path"))
	out := fsListing{Roots: systemRoots(), IsWindows: isWindows(), Home: home, Entries: []fsEntry{}}

	if raw == "" {
		raw = home
		if raw == "" {
			raw = "/"
		}
	}
	p, err := normalizeBookPath(raw)
	if err != nil {
		writeError(w, http.StatusBadRequest, "路径无效")
		return
	}
	info, err := os.Stat(p)
	if err != nil {
		writeError(w, http.StatusNotFound, "目录不存在: "+p)
		return
	}
	if !info.IsDir() {
		p = filepath.Dir(p)
	}

	out.Path = p
	if parent := filepath.Dir(p); parent != p {
		out.Parent = parent
	}

	dirEntries, err := os.ReadDir(p)
	if err != nil {
		writeError(w, http.StatusForbidden, "无法读取目录: "+err.Error())
		return
	}

	const limit = 3000
	for _, de := range dirEntries {
		if len(out.Entries) >= limit {
			break
		}
		name := de.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		full := filepath.Join(p, name)
		if de.IsDir() {
			out.Entries = append(out.Entries, fsEntry{Name: name, Path: full, IsDir: true})
			continue
		}
		if strings.EqualFold(filepath.Ext(name), ".epub") {
			e := fsEntry{Name: name, Path: full, IsEPUB: true}
			if fi, err := de.Info(); err == nil {
				e.Size = fi.Size()
				e.ModTime = fi.ModTime().Unix()
			}
			out.Entries = append(out.Entries, e)
		}
	}

	sort.SliceStable(out.Entries, func(i, j int) bool {
		a, b := out.Entries[i], out.Entries[j]
		if a.IsDir != b.IsDir {
			return a.IsDir
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})

	writeJSON(w, http.StatusOK, out)
}
