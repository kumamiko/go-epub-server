package server

import (
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"go-epub/internal/epub"
	"go-epub/internal/store"
)

type bookDetail struct {
	*store.Book
	Chapters []epub.Chapter `json:"chapters"`
	TOC      []epub.TocItem `json:"toc"`
}

type chapterResp struct {
	BookID       int64        `json:"bookId"`
	Index        int          `json:"index"`
	Title        string       `json:"title"`
	ChapterCount int          `json:"chapterCount"`
	Prev         int          `json:"prev"`
	Next         int          `json:"next"`
	Blocks       []epub.Block `json:"blocks"`
}

func parseID(r *http.Request, name string) (int64, error) {
	raw := Param(r, name)
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, errors.New("无效的 ID")
	}
	return id, nil
}

// ---------------------------------------------------------------- 列表 / 详情

func (s *Server) handleListBooks(w http.ResponseWriter, r *http.Request) {
	books, err := s.store.List(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	for _, b := range books {
		b.Available = fileExists(b.Path)
		b.Spine = nil
		b.TOC = nil
		b.Description = "" // 列表页用不到简介，省掉这部分传输
		b.HasCover = s.hasCover(b.ID)
	}
	writeJSON(w, http.StatusOK, map[string]any{"books": books})
}

func (s *Server) handleGetBook(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	b, err := s.store.Get(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "书籍不存在")
		return
	}
	b.Available = fileExists(b.Path)
	b.HasCover = s.hasCover(b.ID)
	writeJSON(w, http.StatusOK, bookDetail{Book: b, Chapters: b.Spine, TOC: b.TOC})
}

// ---------------------------------------------------------------- 添加书籍

type addBookReq struct {
	Path string `json:"path"`
}

// addByPath 解析并登记一本 EPUB，返回书籍与是否已存在。
// withCover=false 用于批量扫描：缩略图生成要解码整张封面（几十到几百毫秒），
// 几十本书串起来会把扫描拖慢，改由扫描结束后后台补齐。
func (s *Server) addByPath(r *http.Request, rawPath string, withCover bool) (*store.Book, bool, error) {
	p, err := normalizeBookPath(rawPath)
	if err != nil {
		return nil, false, err
	}
	info, err := os.Stat(p)
	if err != nil {
		return nil, false, fmt.Errorf("文件不存在或无法访问: %s", p)
	}
	if info.IsDir() {
		return nil, false, fmt.Errorf("这是一个目录，不是 EPUB 文件: %s", p)
	}
	if !strings.EqualFold(filepath.Ext(p), ".epub") {
		return nil, false, fmt.Errorf("仅支持 .epub 文件: %s", p)
	}

	key := store.PathKey(p)
	existed := false
	if old, err := s.store.GetByPathKey(r.Context(), key); err == nil {
		existed = true
		if old.MTime == info.ModTime().Unix() && old.Size == info.Size() {
			old.Available = true
			return old, true, nil // 未改动，直接用库中记录
		}
	}

	parsed, err := epub.ParseFile(p)
	if err != nil {
		return nil, false, err
	}
	rec := &store.Book{
		Path:         p,
		PathKey:      key,
		Title:        parsed.Title,
		Author:       parsed.Author,
		Publisher:    parsed.Publisher,
		Language:     parsed.Language,
		Description:  parsed.Description,
		Version:      parsed.Version,
		Size:         info.Size(),
		MTime:        info.ModTime().Unix(),
		ChapterCount: len(parsed.Chapters),
		Spine:        parsed.Chapters,
		TOC:          parsed.TOC,
		AddedAt:      time.Now().Unix(),
		Available:    true,
	}
	id, err := s.store.Upsert(r.Context(), rec)
	if err != nil {
		return nil, false, fmt.Errorf("保存书籍记录失败: %w", err)
	}
	saved, err := s.store.Get(r.Context(), id)
	if err != nil {
		return nil, false, err
	}
	saved.Available = true
	if withCover {
		// 单本导入时同步生成，用户加完立刻能在书架上看到封面。
		// 这本书若原本没有封面，旧图也要清掉，避免换书后还挂着上一张。
		if !s.buildCover(id, p) {
			s.dropCover(id)
		}
		saved.HasCover = s.hasCover(id)
	}
	return saved, existed, nil
}

func (s *Server) handleAddBook(w http.ResponseWriter, r *http.Request) {
	var req addBookReq
	if err := decodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数错误")
		return
	}
	book, existed, err := s.addByPath(r, req.Path, true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	status := http.StatusCreated
	if existed {
		status = http.StatusOK
	}
	writeJSON(w, status, map[string]any{"book": book, "existed": existed})
}

// 扫描目录：批量登记已存在的 EPUB（只记录路径，不复制文件）
type scanReq struct {
	Dir       string `json:"dir"`
	Recursive bool   `json:"recursive"`
}

type scanResult struct {
	Added   int      `json:"added"`
	Existed int      `json:"existed"`
	Failed  []string `json:"failed"`
	Found   int      `json:"found"`
}

func (s *Server) handleScanDir(w http.ResponseWriter, r *http.Request) {
	var req scanReq
	if err := decodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数错误")
		return
	}
	dir, err := normalizeBookPath(req.Dir)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		writeError(w, http.StatusBadRequest, "目录不存在: "+dir)
		return
	}

	var files []string
	rootDepth := strings.Count(filepath.Clean(dir), string(os.PathSeparator))
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if p != dir && (strings.HasPrefix(name, ".") || name == "node_modules") {
				return fs.SkipDir
			}
			if !req.Recursive && p != dir {
				return fs.SkipDir
			}
			if strings.Count(filepath.Clean(p), string(os.PathSeparator))-rootDepth > 6 {
				return fs.SkipDir
			}
			return nil
		}
		if strings.EqualFold(filepath.Ext(p), ".epub") {
			files = append(files, p)
			if len(files) >= 2000 {
				return fs.SkipAll
			}
		}
		return nil
	})

	res := scanResult{Failed: []string{}, Found: len(files)}
	for _, f := range files {
		_, existed, err := s.addByPath(r, f, false)
		if err != nil {
			res.Failed = append(res.Failed, fmt.Sprintf("%s：%v", filepath.Base(f), err))
			continue
		}
		if existed {
			res.Existed++
		} else {
			res.Added++
		}
	}
	s.backfillCovers() // 后台生成缩略图，不阻塞扫描返回
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDeleteBook(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.store.Delete(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "书籍不存在")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.dropCover(id)
	s.cache.flush()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type batchDeleteReq struct {
	IDs []int64 `json:"ids"`
}

// handleBatchDelete 批量移除登记信息（不动原文件）
func (s *Server) handleBatchDelete(w http.ResponseWriter, r *http.Request) {
	var req batchDeleteReq
	if err := decodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数错误")
		return
	}
	if len(req.IDs) == 0 {
		writeError(w, http.StatusBadRequest, "未选择任何书籍")
		return
	}
	if len(req.IDs) > 5000 {
		writeError(w, http.StatusBadRequest, "单次最多删除 5000 本")
		return
	}
	n, err := s.store.DeleteMany(r.Context(), req.IDs)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	for _, id := range req.IDs {
		s.dropCover(id)
	}
	s.cache.flush()
	writeJSON(w, http.StatusOK, map[string]any{"deleted": n})
}

func (s *Server) handleRefreshBook(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	b, err := s.store.Get(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "书籍不存在")
		return
	}
	book, _, err := s.addByPath(r, b.Path, true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.cache.flush()
	writeJSON(w, http.StatusOK, map[string]any{"book": book})
}

func (s *Server) handleRefreshAll(w http.ResponseWriter, r *http.Request) {
	books, err := s.store.List(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	updated, missing := 0, []string{}
	for _, b := range books {
		info, statErr := os.Stat(b.Path)
		if statErr != nil {
			missing = append(missing, b.Path)
			continue
		}
		if info.ModTime().Unix() == b.MTime && info.Size() == b.Size {
			continue
		}
		if _, _, err := s.addByPath(r, b.Path, false); err == nil {
			updated++
		}
	}
	s.cache.flush()
	s.backfillCovers()
	writeJSON(w, http.StatusOK, map[string]any{"updated": updated, "missing": missing})
}

// ---------------------------------------------------------------- 正文

func (s *Server) handleChapter(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	b, err := s.store.Get(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "书籍不存在")
		return
	}
	idx, _ := strconv.Atoi(r.URL.Query().Get("index"))
	if idx < 0 {
		idx = 0
	}
	if idx >= len(b.Spine) {
		writeError(w, http.StatusBadRequest, "章节超出范围")
		return
	}
	if _, err := os.Stat(b.Path); err != nil {
		writeError(w, http.StatusNotFound, "EPUB 文件已不存在: "+b.Path)
		return
	}

	key := fmt.Sprintf("%d:%d:%d", b.ID, b.MTime, idx)
	content, ok := s.cache.get(key)
	if !ok {
		content, err = epub.ReadChapter(b.Path, b.Spine[idx].Href)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "解析章节失败: "+err.Error())
			return
		}
		s.cache.put(key, content, estimateSize(content))
	}

	title := b.Spine[idx].Title
	if title == "" {
		title = content.Title
	}
	if title == "" {
		title = fmt.Sprintf("第 %d 节", idx+1)
	}
	resp := chapterResp{
		BookID:       b.ID,
		Index:        idx,
		Title:        title,
		ChapterCount: len(b.Spine),
		Prev:         idx - 1,
		Next:         idx + 1,
		Blocks:       content.Blocks,
	}
	if resp.Next >= len(b.Spine) {
		resp.Next = -1
	}
	writeJSON(w, http.StatusOK, resp)
}

func estimateSize(c *epub.ChapterContent) int {
	n := 128
	for _, b := range c.Blocks {
		n += len(b.Text) + 16 + len(b.Type)
	}
	return n
}

type progressReq struct {
	Chapter  int     `json:"chapter"`
	Offset   float64 `json:"offset"`  // 本章滚动位置 0~1
	Percent  float64 `json:"percent"` // 全书进度 0~1
	Title    string  `json:"title"`
	Finished bool    `json:"finished"`
}

func (s *Server) handleSaveProgress(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var req progressReq
	if err := decodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数错误")
		return
	}
	if req.Chapter < 0 {
		req.Chapter = 0
	}
	if req.Offset < 0 {
		req.Offset = 0
	}
	if req.Offset > 1 {
		req.Offset = 1
	}
	if req.Percent < 0 {
		req.Percent = 0
	}
	if req.Percent > 1 {
		req.Percent = 1
	}
	if len(req.Title) > 200 {
		req.Title = req.Title[:200]
	}
	if err := s.store.SaveProgress(r.Context(), id, req.Chapter, req.Offset, req.Percent, req.Title, req.Finished); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---------------------------------------------------------------- 书签

func (s *Server) handleListBookmarks(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	list, err := s.store.ListBookmarks(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"bookmarks": list})
}

type bookmarkReq struct {
	Chapter int     `json:"chapter"`
	Offset  float64 `json:"offset"`
	Percent float64 `json:"percent"`
	Title   string  `json:"title"`
	Snippet string  `json:"snippet"`
}

func (s *Server) handleAddBookmark(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var req bookmarkReq
	if err := decodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数错误")
		return
	}
	bm := &store.Bookmark{
		BookID:    id,
		Chapter:   req.Chapter,
		Offset:    req.Offset,
		Percent:   req.Percent,
		Title:     truncate(req.Title, 200),
		Snippet:   truncate(req.Snippet, 300),
		CreatedAt: time.Now().Unix(),
	}
	newID, err := s.store.AddBookmark(r.Context(), bm)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	bm.ID = newID
	writeJSON(w, http.StatusCreated, bm)
}

func (s *Server) handleDeleteBookmark(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.store.DeleteBookmark(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "书签不存在")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---------------------------------------------------------------- helpers

func normalizeBookPath(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", errors.New("路径不能为空")
	}
	// 去掉可能的引号（从资源管理器复制路径常见）
	p = strings.Trim(p, `"'`)
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, p[1:])
		}
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	return filepath.Clean(abs), nil
}

func fileExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

func truncate(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	// 按 rune 截断，避免破坏 UTF-8
	rs := []rune(s)
	if len(rs) <= n {
		return s
	}
	return string(rs[:n])
}
