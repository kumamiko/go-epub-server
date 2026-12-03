package server

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"net/http"
	"path"
	"strings"
	"time"
)

// 单张资源上限：超过直接拒绝，避免畸形 EPUB 把内存吃穿
const maxAssetSize = 24 << 20

// assetMIME 常见资源类型；未命中时退回内容嗅探
var assetMIME = map[string]string{
	".jpg":   "image/jpeg",
	".jpeg":  "image/jpeg",
	".jpe":   "image/jpeg",
	".png":   "image/png",
	".gif":   "image/gif",
	".webp":  "image/webp",
	".avif":  "image/avif",
	".bmp":   "image/bmp",
	".svg":   "image/svg+xml",
	".tif":   "image/tiff",
	".tiff":  "image/tiff",
	".woff":  "font/woff",
	".woff2": "font/woff2",
	".ttf":   "font/ttf",
	".otf":   "font/otf",
	".css":   "text/css; charset=utf-8",
}

// handleAsset 从 EPUB 压缩包里按需取出图片等资源。
// 不做服务端缓存：图片体积大且浏览器已有 HTTP 缓存，缓存反而吃常驻内存。
func (s *Server) handleAsset(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	name := strings.TrimSpace(r.URL.Query().Get("path"))
	if name == "" {
		writeError(w, http.StatusBadRequest, "缺少 path 参数")
		return
	}
	// 归一化并挡住路径穿越（只可能命中压缩包内的条目）
	name = strings.TrimPrefix(path.Clean("/"+name), "/")
	if name == "" || name == "." || strings.HasPrefix(name, "..") {
		writeError(w, http.StatusBadRequest, "非法的资源路径")
		return
	}

	b, err := s.store.Get(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "书籍不存在")
		return
	}

	zr, err := zip.OpenReader(b.Path)
	if err != nil {
		writeError(w, http.StatusNotFound, "EPUB 文件已不存在或无法读取")
		return
	}
	defer zr.Close()

	f := findAsset(zr.File, name)
	if f == nil {
		writeError(w, http.StatusNotFound, "资源不存在: "+name)
		return
	}
	if f.UncompressedSize64 > maxAssetSize {
		writeError(w, http.StatusRequestEntityTooLarge, "资源过大，已跳过")
		return
	}
	rc, err := f.Open()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取资源失败")
		return
	}
	defer rc.Close()

	// 解压到内存再交给 ServeContent，才能支持 Range / 304。
	// 单张图片通常几百 KB，请求结束即可回收，不会常驻。
	data, err := io.ReadAll(io.LimitReader(rc, maxAssetSize))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取资源失败")
		return
	}

	ct := assetMIME[strings.ToLower(path.Ext(name))]
	if ct == "" {
		ct = http.DetectContentType(data)
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "private, max-age=604800")
	// 内容变化（换书、同名文件）时 CRC 与大小会变，ETag 保证不会拿旧图
	w.Header().Set("ETag", fmt.Sprintf(`"%x-%x-%x"`, f.CRC32, f.UncompressedSize64, b.MTime))
	http.ServeContent(w, r, path.Base(name), time.Unix(b.MTime, 0), bytes.NewReader(data))
}

// findAsset 在压缩包里找资源：先精确匹配，再退回大小写不敏感匹配
// （Windows 上打包的 EPUB 常见 href 与实际文件名大小写不一致）
func findAsset(files []*zip.File, name string) *zip.File {
	lower := strings.ToLower(name)
	var ci *zip.File
	for _, f := range files {
		if f.Name == name {
			return f
		}
		if ci == nil && strings.ToLower(f.Name) == lower {
			ci = f
		}
	}
	return ci
}
