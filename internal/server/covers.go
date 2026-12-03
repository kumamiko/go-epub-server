package server

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"time"

	"go-epub/internal/thumb"
)

// 封面缩略图放在 data/thumbnail/<book-id>.jpg，删除书籍时一并清理。

// coverPath 缩略图文件路径。
// 文件名带上目标宽度：改了缩略图尺寸后，旧规格的文件会被启动时的孤儿清理自动删掉，
// 不需要额外的迁移逻辑。
func (s *Server) coverPath(id int64) string {
	return filepath.Join(s.thumbDir, fmt.Sprintf("%d-%d.jpg", id, thumb.MaxWidth))
}

func (s *Server) hasCover(id int64) bool {
	st, err := os.Stat(s.coverPath(id))
	return err == nil && st.Size() > 0
}

// buildCover 生成缩略图并落盘；已存在则跳过。
// 生成是 CPU 活（解码 + 重采样），用全局锁串行，避免大书库首屏并发解码把内存打满。
func (s *Server) buildCover(id int64, epubPath string) bool {
	if s.hasCover(id) {
		return true
	}
	s.coverMu.Lock()
	defer s.coverMu.Unlock()
	if s.hasCover(id) { // 双检：等锁期间可能已被别的请求生成
		return true
	}
	if _, err := os.Stat(epubPath); err != nil {
		return false
	}

	data, err := thumb.FromEPUB(epubPath)
	if err != nil {
		return false // 没有封面 / 格式不支持，静默跳过，前端回退到 CSS 封面
	}

	// 先写临时文件再改名，避免读到写了一半的图
	tmp, err := os.CreateTemp(s.thumbDir, fmt.Sprintf(".%d-*.jpg", id))
	if err != nil {
		return false
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return false
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return false
	}
	if err := os.Rename(tmpName, s.coverPath(id)); err != nil {
		os.Remove(tmpName)
		return false
	}
	// 解码一张 3000×4000 的封面会临时吃掉几十 MB（YCbCr 位图 + 中间缩放图），
	// Go 默认只会把空闲内存留在堆里，几十本书跑下来 RSS 会一直停在峰值。
	// 每张图生成完立刻归还一次，代价是几毫秒，换回的是稳态内存降回基线。
	debug.FreeOSMemory()
	return true
}

// dropCover 删除缩略图（书籍被移除时调用）
func (s *Server) dropCover(id int64) {
	if err := os.Remove(s.coverPath(id)); err != nil && !os.IsNotExist(err) {
		log.Printf("清理缩略图失败 id=%d: %v", id, err)
	}
}

// handleCover 输出封面缩略图；缺失时现场生成一次
func (s *Server) handleCover(w http.ResponseWriter, r *http.Request) {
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
	if !s.hasCover(id) {
		s.buildCover(id, b.Path)
	}

	f, err := os.Open(s.coverPath(id))
	if err != nil {
		writeError(w, http.StatusNotFound, "这本书没有封面")
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size() == 0 {
		writeError(w, http.StatusNotFound, "这本书没有封面")
		return
	}

	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	// 文件名固定，用 mtime 做 ETag，换书后浏览器能拿到新封面
	w.Header().Set("ETag", `"`+strconv.FormatInt(b.MTime, 36)+`-`+strconv.FormatInt(st.ModTime().UnixNano(), 36)+`"`)
	http.ServeContent(w, r, filepath.Base(s.coverPath(id)), st.ModTime(), f)
}

// backfillCovers 启动后异步补齐历史书籍的缩略图，并清理已删书籍留下的孤儿文件。
// 放后台跑：几百本书的封面解码需要几秒，不能拖慢启动。
func (s *Server) backfillCovers() {
	go func() {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("补齐封面异常: %v", rec)
			}
		}()

		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		books, err := s.store.List(ctx)
		if err != nil {
			return
		}
		alive := make(map[string]bool, len(books))
		for _, b := range books {
			alive[filepath.Base(s.coverPath(b.ID))] = true
			if s.hasCover(b.ID) {
				continue
			}
			s.buildCover(b.ID, b.Path)
		}

		// 清理孤儿：DB 里已经没有对应书籍的缩略图
		entries, err := os.ReadDir(s.thumbDir)
		if err != nil {
			return
		}
		for _, e := range entries {
			name := e.Name()
			if alive[name] || name[0] == '.' {
				continue
			}
			os.Remove(filepath.Join(s.thumbDir, name))
		}
	}()
}
