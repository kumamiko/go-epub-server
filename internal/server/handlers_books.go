package server

import (
	"encoding/json"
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
	BookID       int64          `json:"bookId"`
	Index        int            `json:"index"`
	Title        string         `json:"title"`
	ChapterCount int            `json:"chapterCount"`
	Prev         int            `json:"prev"`
	Next         int            `json:"next"`
	Blocks       []epub.Block   `json:"blocks"`
	Generated    bool           `json:"generated,omitempty"`
	Original     *epub.Original `json:"original,omitempty"`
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
		s.coverStatus(b)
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
	if info, e := os.Stat(b.Path); e == nil && info.Mode().IsRegular() {
		b.Available = true
		if changed(info, b.MTime, b.Size, b.Revision) {
			if _, _, e = s.addByPath(r, b.Path, false); e != nil {
				writeError(w, 409, "文件已变化，重新解析失败: "+e.Error())
				return
			}
			b, e = s.store.Get(r.Context(), id)
			if e != nil {
				writeError(w, 409, "书目已变更，请刷新")
				return
			}
			b.Available = true
		}
	}
	s.coverStatus(b)
	writeJSON(w, http.StatusOK, bookDetail{Book: b, Chapters: b.Spine, TOC: b.TOC})
}

// ---------------------------------------------------------------- 添加书籍

type addBookReq struct {
	Path string `json:"path"`
}

func revision(info os.FileInfo) string {
	return strconv.FormatUint(uint64(info.ModTime().UnixNano()), 36) + "-" + strconv.FormatInt(info.Size(), 36)
}
func changed(info os.FileInfo, mtime, size int64, rev string) bool {
	return info.ModTime().Unix() != mtime || info.Size() != size || (rev != "" && rev != revision(info))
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
	if !info.Mode().IsRegular() {
		return nil, false, fmt.Errorf("请选择普通 EPUB 文件: %s", p)
	}
	if !strings.EqualFold(filepath.Ext(p), ".epub") {
		return nil, false, fmt.Errorf("仅支持 .epub 文件: %s", p)
	}

	key := store.PathKey(p)
	old, err := s.store.GetByPathKey(r.Context(), key)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, false, err
	}
	existed := old != nil
	if existed {
		if !changed(info, old.MTime, old.Size, old.Revision) {
			old.Available = true
			if withCover {
				s.coverStatus(old)
			}
			return old, true, nil // 未改动，直接用库中记录
		}
	}

	parsed, err := epub.ParseFile(p)
	if err != nil {
		return nil, false, err
	}
	rec := &store.Book{
		Path:         p,
		Revision:     revision(info),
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
	rec.ID = id
	if existed {
		rec.OpenedAt, rec.AddedAt, rec.Chapter, rec.Offset, rec.Percent, rec.Finished, rec.ProgressTitle = old.OpenedAt, old.AddedAt, old.Chapter, old.Offset, old.Percent, old.Finished, old.ProgressTitle
		s.cache.removeBook(id)
		s.dropCover(id, old.Revision)
	}
	if withCover {
		s.buildCover(id, rec.Revision, p)
		s.coverStatus(rec)
	}
	return rec, existed, nil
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
	Added     int      `json:"added"`
	Existed   int      `json:"existed"`
	Failed    []string `json:"failed"`
	Found     int      `json:"found"`
	Truncated bool     `json:"truncated"`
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

	if !s.scanMu.TryLock() {
		writeError(w, 409, "已有扫描在运行")
		return
	}
	defer s.scanMu.Unlock()
	var files []string
	var truncated bool
	var failed = []string{}
	rootDepth := strings.Count(filepath.Clean(dir), string(os.PathSeparator))
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if r.Context().Err() != nil {
			return fs.SkipAll
		}
		if err != nil {
			if len(failed) < 100 {
				failed = append(failed, err.Error())
			}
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
			if len(files) >= 2000 {
				truncated = true
				return fs.SkipAll
			}
			files = append(files, p)
		}
		return nil
	})

	res := scanResult{Failed: failed, Found: len(files), Truncated: truncated}
	for _, f := range files {
		if r.Context().Err() != nil {
			return
		}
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
	source, _ := s.store.Source(r.Context(), id)
	if err := s.store.Delete(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "书籍不存在")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.dropCover(id, source.Revision)
	s.cache.removeBook(id)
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
	sources, err := s.store.Sources(r.Context())
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	revs := make(map[int64]string, len(sources))
	for _, b := range sources {
		revs[b.ID] = b.Revision
	}
	n, err := s.store.DeleteMany(r.Context(), req.IDs)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	for _, id := range req.IDs {
		s.dropCover(id, revs[id])
		s.cache.removeBook(id)
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": n})
}

func (s *Server) handleRefreshBook(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	b, err := s.store.Source(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "书籍不存在")
		return
	}
	book, _, err := s.addByPath(r, b.Path, true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"book": book})
}

func (s *Server) handleRefreshAll(w http.ResponseWriter, r *http.Request) {
	if !s.scanMu.TryLock() {
		writeError(w, 409, "已有扫描在运行")
		return
	}
	defer s.scanMu.Unlock()
	books, err := s.store.Sources(r.Context())
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	updated := 0
	missing, failed := []string{}, []string{}
	for _, b := range books {
		if r.Context().Err() != nil {
			return
		}
		info, e := os.Stat(b.Path)
		if e != nil {
			missing = append(missing, b.Path)
			continue
		}
		if !changed(info, b.MTime, b.Size, b.Revision) {
			continue
		}
		if _, _, err := s.addByPath(r, b.Path, false); err != nil {
			failed = append(failed, filepath.Base(b.Path)+"："+err.Error())
		} else {
			updated++
		}
	}
	if updated > 0 {
		s.backfillCovers()
	}
	writeJSON(w, 200, map[string]any{"updated": updated, "missing": missing, "failed": failed})
}

func (s *Server) handleChapter(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	b, err := s.store.Source(r.Context(), id)
	if err != nil {
		writeError(w, 404, "书籍不存在")
		return
	}
	q := r.URL.Query()
	idx, e := strconv.Atoi(q.Get("index"))
	if (e != nil && q.Has("index")) || idx < 0 || idx >= b.ChapterCount {
		writeError(w, 400, "章节超出范围")
		return
	}
	info, e := os.Stat(b.Path)
	if e != nil {
		writeError(w, 404, "EPUB 文件已不存在")
		return
	}
	if changed(info, b.MTime, b.Size, b.Revision) {
		writeError(w, 409, "文件已经更新，请重新打开本书")
		return
	}
	rich := q.Get("layout") == "original"
	key := fmt.Sprintf("%d:%s:%d:%t", id, revision(info), idx, rich)
	if buf, hit := s.cache.get(key); hit {
		writeJSONBytes(w, 200, buf)
		return
	}
	if rich {
		select {
		case s.formatSlots <- struct{}{}:
			defer func() { <-s.formatSlots }()
		case <-r.Context().Done():
			return
		}
		if buf, hit := s.cache.get(key); hit {
			writeJSONBytes(w, 200, buf)
			return
		}
	}
	spine, err := s.store.Spine(r.Context(), id, b.Revision)
	if err != nil || idx >= len(spine) {
		writeError(w, 409, "章节索引已改变，请重新打开本书")
		return
	}
	resp := chapterResp{BookID: id, Index: idx, ChapterCount: len(spine), Prev: idx - 1, Next: idx + 1, Title: spine[idx].Title, Blocks: []epub.Block{}}
	if resp.Next >= len(spine) {
		resp.Next = -1
	}
	if rich {
		base := fmt.Sprintf("/api/books/%d/asset?v=%s&path=", id, revision(info))
		resp.Original, err = epub.ReadOriginal(b.Path, spine, idx, base)
		if err == nil && resp.Title == "" {
			resp.Title = resp.Original.Title
		}
	} else {
		var content *epub.ChapterContent
		content, err = epub.ReadChapter(b.Path, spine[idx].Href)
		if err == nil {
			resp.Blocks = content.Blocks
			if resp.Title == "" {
				resp.Title = content.Title
			}
		}
	}
	if err != nil {
		writeError(w, 422, "解析章节失败: "+err.Error())
		return
	}
	if resp.Title == "" {
		resp.Generated = true
		resp.Title = fmt.Sprintf("第 %d 节", idx+1)
	}
	if r.Context().Err() != nil {
		return
	}
	buf, err := json.Marshal(resp)
	if err != nil {
		writeError(w, 500, "编码失败")
		return
	}
	s.cache.put(key, buf)
	writeJSONBytes(w, 200, buf)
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
	if !s.validPosition(w, r, id, req.Chapter, req.Offset, req.Percent) {
		return
	}
	req.Title = truncate(req.Title, 200)
	if err := s.store.SaveProgress(r.Context(), id, req.Chapter, req.Offset, req.Percent, req.Title, req.Finished); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, 404, "书籍不存在")
			return
		}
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
	if !s.validPosition(w, r, id, req.Chapter, req.Offset, req.Percent) {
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

func (s *Server) validPosition(w http.ResponseWriter, r *http.Request, id int64, ch int, offset, percent float64) bool {
	b, err := s.store.Source(r.Context(), id)
	if err != nil {
		writeError(w, 404, "书籍不存在")
		return false
	}
	if ch < 0 || ch >= b.ChapterCount || offset < 0 || offset > 1 || percent < 0 || percent > 1 {
		writeError(w, 400, "阅读位置超出范围")
		return false
	}
	return true
}
