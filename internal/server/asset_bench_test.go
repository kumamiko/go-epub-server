package server

import (
	"archive/zip"
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"go-epub/internal/store"
)

// 压缩包内的占位资源用于度量 I/O 及分配。处理器只转发资源，不解码图片。
func BenchmarkAsset(b *testing.B) {
	dir := b.TempDir()
	db, err := store.Open(filepath.Join(dir, "books.db"))
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()
	filename := filepath.Join(dir, "a.epub")
	f, err := os.Create(filename)
	if err != nil {
		b.Fatal(err)
	}
	z := zip.NewWriter(f)
	w, err := z.Create("pic.jpg")
	if err != nil {
		b.Fatal(err)
	}
	if _, err = w.Write(make([]byte, 4<<20)); err != nil {
		b.Fatal(err)
	}
	if err = z.Close(); err != nil {
		b.Fatal(err)
	}
	if err = f.Close(); err != nil {
		b.Fatal(err)
	}
	_, err = db.Upsert(context.Background(), &store.Book{Path: filename, PathKey: filename, Title: "带图书籍", ChapterCount: 1})
	if err != nil {
		b.Fatal(err)
	}
	s := &Server{store: db}
	router := &Router{}
	router.Handle("GET", "/b/{id}/asset", s.handleAsset)
	r := httptest.NewRequest("GET", "/b/1/asset?path=pic.jpg", nil)
	first := httptest.NewRecorder()
	first.Body = nil
	router.ServeHTTP(first, r)
	tag := first.Header().Get("ETag")
	if first.Code != 200 || tag == "" {
		b.Fatal(first.Code, tag)
	}
	for _, code := range []int{200, 304} {
		suffix := "full"
		if code == 304 {
			suffix = "not-modified"
		}
		b.Run(suffix, func(b *testing.B) {
			if code == 304 {
				r.Header.Set("If-None-Match", tag)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				rsp := httptest.NewRecorder()
				rsp.Body = nil // 不把响应体的副本算进服务端分配
				router.ServeHTTP(rsp, r)
				if rsp.Code != code {
					b.Fatal(rsp.Code)
				}
			}
		})
	}
}
