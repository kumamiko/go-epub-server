package server

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"net/http"
	"path"
	"strconv"
	"strings"
)

// asset 内存中的静态资源：预压缩，避免每次请求重复压缩
type asset struct {
	data      []byte
	gz        []byte
	ct        string
	etag      string
	immutable bool
}

// loadAssets 启动时一次性载入前端产物（通常 < 1MB），换取运行时零 IO
func loadAssets(fsys fs.FS) (map[string]*asset, error) {
	assets := make(map[string]*asset, 32)
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		data, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		ct := contentType(p)
		sum := sha256.Sum256(data)
		a := &asset{
			data:      data,
			ct:        ct,
			etag:      `"` + hex.EncodeToString(sum[:8]) + `"`,
			immutable: strings.HasPrefix(p, "assets/"),
		}
		if len(data) > 1024 && compressible(ct) {
			var buf bytes.Buffer
			buf.Grow(len(data) / 3)
			zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
			if _, err := zw.Write(data); err == nil && zw.Close() == nil && buf.Len() < len(data) {
				a.gz = buf.Bytes()
			}
		}
		assets[p] = a
		return nil
	})
	return assets, err
}

func contentType(p string) string {
	switch strings.ToLower(path.Ext(p)) {
	case ".html":
		return "text/html; charset=utf-8"
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".json":
		return "application/json; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".ico":
		return "image/x-icon"
	case ".png":
		return "image/png"
	case ".woff2":
		return "font/woff2"
	case ".woff":
		return "font/woff"
	case ".txt", ".map":
		return "text/plain; charset=utf-8"
	default:
		return "application/octet-stream"
	}
}

func compressible(ct string) bool {
	return strings.HasPrefix(ct, "text/") || strings.Contains(ct, "json") ||
		strings.Contains(ct, "javascript") || strings.Contains(ct, "svg")
}

func acceptsGzip(r *http.Request) bool {
	return strings.Contains(r.Header.Get("Accept-Encoding"), "gzip")
}

// serveStatic 提供内嵌前端资源，未知路径回退到 index.html（SPA 路由）
func (s *Server) serveStatic(w http.ResponseWriter, r *http.Request) {
	upath := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if upath == "" {
		upath = "index.html"
	}

	a := s.assets[upath]
	if a == nil {
		a = s.assets["index.html"]
	}
	if a == nil {
		http.Error(w, "前端资源未打包", http.StatusNotFound)
		return
	}

	h := w.Header()
	h.Set("ETag", a.etag)
	h.Set("Content-Type", a.ct)
	h.Set("Vary", "Accept-Encoding")
	if a.immutable {
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		h.Set("Cache-Control", "no-cache")
	}

	if r.Header.Get("If-None-Match") == a.etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	body := a.data
	if a.gz != nil && acceptsGzip(r) {
		h.Set("Content-Encoding", "gzip")
		h.Set("Content-Length", strconv.Itoa(len(a.gz)))
		body = a.gz
	} else {
		h.Set("Content-Length", strconv.Itoa(len(a.data)))
	}

	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	// 静态资源体积小，直接写出，避免 ServeContent 的额外分配
	_, _ = w.Write(body)
}
