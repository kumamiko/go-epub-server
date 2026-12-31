package server

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"go-epub/internal/epub"
	"go-epub/internal/store"
)

// Options 服务启动配置
type Options struct {
	DataDir string
	Assets  embed.FS
	Version string
	// CacheBytes 章节缓存上限（字节）
	CacheBytes int
}

// Server HTTP 服务
type Server struct {
	store    *store.Store
	dataDir  string
	thumbDir string
	version  string
	assets   map[string]*asset
	cache    *chapterCache
	api      *Router
	started  time.Time

	// coverMu 串行化缩略图生成：解码一张大图瞬时占用几十 MB
	coverMu    sync.Mutex
	noCover    sync.Map
	coverJobs  chan struct{}
	coverDone  chan struct{}
	stopCovers context.CancelFunc
	scanMu     sync.Mutex
	// 同一时间最多两份原书文档在解析。
	formatSlots chan struct{}
}

// New 初始化服务
func New(opts Options) (*Server, error) {
	if err := os.MkdirAll(opts.DataDir, 0o755); err != nil {
		return nil, fmt.Errorf("创建数据目录失败: %w", err)
	}
	db, err := store.Open(filepath.Join(opts.DataDir, "go-epub.db"))
	if err != nil {
		return nil, err
	}
	if opts.CacheBytes < 0 {
		opts.CacheBytes = 12 << 20
	}

	sub, err := fs.Sub(opts.Assets, "web/dist")
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("前端资源缺失: %w", err)
	}
	assets, err := loadAssets(sub)
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("载入前端资源失败: %w", err)
	}

	thumbDir := filepath.Join(opts.DataDir, "thumbnail")
	if err := os.MkdirAll(thumbDir, 0o755); err != nil {
		db.Close()
		return nil, fmt.Errorf("创建缩略图目录失败: %w", err)
	}

	s := &Server{
		store:       db,
		dataDir:     opts.DataDir,
		thumbDir:    thumbDir,
		version:     opts.Version,
		assets:      assets,
		cache:       newChapterCache(opts.CacheBytes),
		formatSlots: make(chan struct{}, 2),
		started:     time.Now(),
	}

	s.backfillTitles()

	r := &Router{}
	r.Handle(http.MethodGet, "/api/meta", s.handleMeta)
	r.Handle(http.MethodGet, "/api/stats", s.handleStats)
	r.Handle(http.MethodGet, "/api/books", s.handleListBooks)
	r.Handle(http.MethodPost, "/api/books", s.handleAddBook)
	r.Handle(http.MethodPost, "/api/books/scan", s.handleScanDir)
	r.Handle(http.MethodPost, "/api/books/refresh", s.handleRefreshAll)
	r.Handle(http.MethodGet, "/api/books/{id}", s.handleGetBook)
	r.Handle(http.MethodPost, "/api/books/batch-delete", s.handleBatchDelete)
	r.Handle(http.MethodDelete, "/api/books/{id}", s.handleDeleteBook)
	r.Handle(http.MethodPost, "/api/books/{id}/refresh", s.handleRefreshBook)
	r.Handle(http.MethodGet, "/api/books/{id}/chapter", s.handleChapter)
	r.Handle(http.MethodGet, "/api/books/{id}/asset", s.handleAsset)
	r.Handle(http.MethodGet, "/api/books/{id}/cover", s.handleCover)
	r.Handle(http.MethodPut, "/api/books/{id}/progress", s.handleSaveProgress)
	// 浏览器关闭页面时用 sendBeacon（POST）兜底保存进度
	r.Handle(http.MethodPost, "/api/books/{id}/progress", s.handleSaveProgress)
	r.Handle(http.MethodGet, "/api/books/{id}/bookmarks", s.handleListBookmarks)
	r.Handle(http.MethodPost, "/api/books/{id}/bookmarks", s.handleAddBookmark)
	r.Handle(http.MethodDelete, "/api/bookmarks/{id}", s.handleDeleteBookmark)
	r.Handle(http.MethodGet, "/api/fs", s.handleFSList)
	s.api = r
	s.startCovers()
	return s, nil
}

// Close 释放资源
func (s *Server) Close() error {
	if s.stopCovers != nil {
		s.stopCovers()
		<-s.coverDone
	}
	return s.store.Close()
}

// Handler 返回带中间件的根 handler
func (s *Server) Handler() http.Handler {
	return http.NewCrossOriginProtection().Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("panic: %v\n%s", rec, debug.Stack())
				writeError(w, http.StatusInternalServerError, "服务器内部错误")
			}
		}()
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		h.Set("Referrer-Policy", "same-origin")

		if strings.HasPrefix(r.URL.Path, "/api/") {
			s.api.ServeHTTP(w, r)
			return
		}
		s.serveStatic(w, r)
	}))
}

// ---------------------------------------------------------------- JSON 辅助

func writeJSON(w http.ResponseWriter, status int, v any) {
	buf, err := json.Marshal(v)
	if err != nil {
		http.Error(w, `{"error":"编码失败"}`, http.StatusInternalServerError)
		return
	}
	writeJSONBytes(w, status, buf)
}

func writeJSONBytes(w http.ResponseWriter, status int, buf []byte) {
	h := w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(buf)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func decodeBody(r *http.Request, v any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	return dec.Decode(v)
}

// memInfo 运行内存信息（用于验证内存占用）
type memInfo struct {
	HeapAllocMB float64 `json:"heapAllocMB"`
	HeapInuseMB float64 `json:"heapInuseMB"`
	SysMB       float64 `json:"sysMB"`
	NumGC       uint32  `json:"numGC"`
	Goroutines  int     `json:"goroutines"`
	GoVersion   string  `json:"goVersion"`
}

func currentMem() memInfo {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	const mb = 1024 * 1024
	return memInfo{
		HeapAllocMB: float64(m.HeapAlloc) / mb,
		HeapInuseMB: float64(m.HeapInuse) / mb,
		SysMB:       float64(m.Sys) / mb,
		NumGC:       m.NumGC,
		Goroutines:  runtime.NumGoroutine(),
		GoVersion:   runtime.Version(),
	}
}

// backfillTitles 历史数据里标题为空/占位文案的，改用文件名（去扩展名）显示
func (s *Server) backfillTitles() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	items, err := s.store.UntitledBooks(ctx, epub.UntitledFallback)
	if err != nil || len(items) == 0 {
		return
	}
	for _, it := range items {
		title := epub.TitleFromPath(it.Path)
		if title == "" || title == epub.UntitledFallback {
			continue
		}
		_ = s.store.UpdateTitle(ctx, it.ID, title)
	}
}

func (s *Server) handleMeta(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"name":      "go-epub",
		"version":   s.version,
		"dataDir":   s.dataDir,
		"dbPath":    filepath.Join(s.dataDir, "go-epub.db"),
		"uptimeSec": int(time.Since(s.started).Seconds()),
		"memory":    currentMem(),
	})
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	st, err := s.store.Stats(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"stats":  st,
		"memory": currentMem(),
	})
}
