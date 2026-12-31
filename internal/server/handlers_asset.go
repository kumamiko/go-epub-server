package server

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"strings"
	"time"

	"go-epub/internal/epub"
)

const maxAssetSize = 24 << 20

var assetMIME = map[string]string{
	".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".jpe": "image/jpeg", ".png": "image/png",
	".webp": "image/webp", ".avif": "image/avif", ".bmp": "image/bmp", ".gif": "image/gif",
	".svg": "image/svg+xml", ".tif": "image/tiff", ".tiff": "image/tiff",
	".woff": "font/woff", ".woff2": "font/woff2", ".ttf": "font/ttf", ".otf": "font/otf",
}

// 只让浏览器访问图像与字体。样式由原书解析器从压缩包读出并重写。
func (s *Server) handleAsset(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	name := path.Clean(strings.TrimSpace(r.URL.Query().Get("path")))
	if name == "." || name == ".." || strings.HasPrefix(name, "../") || strings.HasPrefix(name, "/") {
		writeError(w, 400, "非法的资源路径")
		return
	}
	ct := assetMIME[strings.ToLower(path.Ext(name))]
	if ct == "" {
		writeError(w, 415, "不支持的资源格式")
		return
	}
	b, err := s.store.Source(r.Context(), id)
	if err != nil {
		writeError(w, 404, "书籍不存在")
		return
	}
	zr, err := zip.OpenReader(b.Path)
	if err != nil {
		writeError(w, 404, "无法打开 EPUB")
		return
	}
	defer zr.Close()
	f := epub.Lookup(zr.File, name)
	if f == nil {
		writeError(w, 404, "资源不存在")
		return
	}
	if f.UncompressedSize64 > maxAssetSize {
		writeError(w, 413, "资源超过 24 MiB")
		return
	}
	h := w.Header()
	h.Set("Content-Type", ct)
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Cache-Control", "private, max-age=604800")
	h.Set("ETag", fmt.Sprintf(`"%x-%x-%x"`, f.CRC32, f.UncompressedSize64, b.MTime))
	stream := &zipStream{f: f}
	defer stream.Close()
	// 多段范围退回整张，避免压缩数据被反复定位。
	if strings.Contains(r.Header.Get("Range"), ",") {
		r = r.Clone(r.Context())
		r.Header.Del("Range")
	}
	http.ServeContent(w, r, path.Base(name), time.Unix(b.MTime, 0), stream)
}

// ServeContent 先查询长度，再决定是否需要正文。延迟到第一次 Read 才打开解压流。
type zipStream struct {
	f   *zip.File
	r   io.ReadCloser
	pos int64
}

func (z *zipStream) Close() {
	if z.r != nil {
		_ = z.r.Close()
		z.r = nil
	}
}
func (z *zipStream) Seek(off int64, whence int) (int64, error) {
	size := int64(z.f.UncompressedSize64)
	switch whence {
	case io.SeekStart:
	case io.SeekCurrent:
		off += z.pos
	case io.SeekEnd:
		off += size
	default:
		return 0, errors.New("无效的 whence")
	}
	if off < 0 || off > size {
		return 0, errors.New("资源位置越界")
	}
	if off != z.pos {
		z.Close()
		z.pos = off
	}
	return off, nil
}
func (z *zipStream) Read(p []byte) (int, error) {
	if z.r == nil {
		r, err := z.f.Open()
		if err != nil {
			return 0, err
		}
		z.r = r
		if z.pos > 0 {
			if _, err := io.CopyN(io.Discard, r, z.pos); err != nil {
				return 0, err
			}
		}
	}
	n, err := z.r.Read(p)
	z.pos += int64(n)
	return n, err
}
