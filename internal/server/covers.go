package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"strconv"
	"time"

	"go-epub/internal/epub"
	"go-epub/internal/store"
	"go-epub/internal/thumb"
)

// 旧书仍可直接使用 v1.8 的 <id>-400.jpg；新图按版本隔离。
func (s *Server) coverPath(id int64, rev string) string {
	name := fmt.Sprintf("%d-%d", id, thumb.MaxWidth)
	if rev != "" {
		name += "-" + rev
	}
	return filepath.Join(s.thumbDir, name+".jpg")
}
func (s *Server) hasCover(id int64, rev string) bool {
	st, err := os.Stat(s.coverPath(id, rev))
	return err == nil && st.Size() > 0
}
func (s *Server) coverStatus(b *store.Book) {
	if v, known := s.noCover.Load(b.ID); known && v == b.Revision {
		b.HasCover, b.CoverPending = false, false
		return
	}
	b.HasCover = s.hasCover(b.ID, b.Revision)
	b.CoverPending = !b.HasCover && b.Available
}

// 解码串行执行，已确认没有封面的同一版本不再反复打开。
func (s *Server) buildCover(id int64, rev, p string) bool {
	s.coverMu.Lock()
	defer s.coverMu.Unlock()
	if s.hasCover(id, rev) {
		return true
	}
	if v, known := s.noCover.Load(id); known && v == rev {
		return false
	}
	data, err := thumb.FromEPUB(p)
	if err != nil {
		if errors.Is(err, epub.ErrNoCover) || errors.Is(err, thumb.ErrUnsupported) {
			s.noCover.Store(id, rev)
		}
		return false
	}
	tmp, err := os.CreateTemp(s.thumbDir, fmt.Sprintf(".%d-*.jpg", id))
	if err != nil {
		return false
	}
	name := tmp.Name()
	defer os.Remove(name)
	_, werr := tmp.Write(data)
	if err := tmp.Close(); err != nil || werr != nil {
		return false
	}
	if err := os.Rename(name, s.coverPath(id, rev)); err != nil {
		return false
	}
	s.noCover.Delete(id)
	return true
}
func (s *Server) dropCover(id int64, rev string) {
	s.coverMu.Lock()
	defer s.coverMu.Unlock()
	s.noCover.Delete(id)
	if err := os.Remove(s.coverPath(id, rev)); err != nil && !os.IsNotExist(err) {
		log.Printf("清理缩略图失败: %v", err)
	}
}

func (s *Server) handleCover(w http.ResponseWriter, r *http.Request) {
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
	p := s.coverPath(id, b.Revision)
	f, err := os.Open(p)
	if err != nil && s.buildCover(id, b.Revision, b.Path) {
		f, err = os.Open(p)
	}
	if err != nil {
		writeError(w, 404, "这本书没有封面")
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size() == 0 {
		writeError(w, 404, "封面不可用")
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Header().Set("ETag", `"`+strconv.FormatInt(st.ModTime().UnixNano(), 36)+`"`)
	http.ServeContent(w, r, filepath.Base(p), st.ModTime(), f)
}

// 一个可取消的任务处理整个书库。重复扫描至多排队一次。
func (s *Server) startCovers() {
	ctx, cancel := context.WithCancel(context.Background())
	s.stopCovers = cancel
	s.coverJobs = make(chan struct{}, 1)
	s.coverDone = make(chan struct{})
	go func() {
		defer close(s.coverDone)
		for {
			select {
			case <-ctx.Done():
				return
			case <-s.coverJobs:
				s.fillCovers(ctx)
			}
		}
	}()
	s.backfillCovers()
}
func (s *Server) backfillCovers() {
	select {
	case s.coverJobs <- struct{}{}:
	default:
	}
}

var thumbName = regexp.MustCompile(`^[0-9]+(-[0-9]+)?(-[a-z0-9]+-[a-z0-9]+)?\.jpg$`)

func (s *Server) fillCovers(ctx context.Context) {
	defer func() {
		if v := recover(); v != nil {
			log.Printf("封面任务异常: %v", v)
		}
	}()
	// 先取文件快照，再取库快照，避免误删扫描中刚新增的文件。
	old, _ := os.ReadDir(s.thumbDir)
	books, err := s.store.Sources(ctx)
	if err != nil {
		return
	}
	alive := make(map[string]bool, len(books))
	for _, b := range books {
		alive[filepath.Base(s.coverPath(b.ID, b.Revision))] = true
	}
	for _, f := range old {
		if ctx.Err() != nil {
			return
		}
		if !f.IsDir() && !alive[f.Name()] && thumbName.MatchString(f.Name()) {
			_ = os.Remove(filepath.Join(s.thumbDir, f.Name()))
		}
	}
	generated := 0
	last := time.Now()
	for _, b := range books {
		if ctx.Err() != nil {
			return
		}
		if s.hasCover(b.ID, b.Revision) {
			continue
		}
		if s.buildCover(b.ID, b.Revision, b.Path) {
			generated++
			// 仅在连续处理大批量封面时定期归还，不在每次前台导入时强制全局 GC。
			if generated >= 24 && time.Since(last) > 3*time.Second {
				debug.FreeOSMemory()
				last = time.Now()
				generated = 0
			}
		}
	}
	if generated >= 8 {
		debug.FreeOSMemory()
	}
}
