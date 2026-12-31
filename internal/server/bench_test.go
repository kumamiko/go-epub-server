package server

import (
	"context"
	"fmt"
	"go-epub/internal/epub"
	"go-epub/internal/store"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Same fixture for the baseline and candidate. No network, no actual EPUB I/O.
func BenchmarkShelf(b *testing.B) {
	for _, n := range []int{100, 1000} {
		b.Run(fmt.Sprintf("%d", n), func(b *testing.B) {
			d := b.TempDir()
			st, err := store.Open(filepath.Join(d, "shelf.db"))
			if err != nil {
				b.Fatal(err)
			}
			defer st.Close()
			s := &Server{store: st, thumbDir: d}
			var spine []epub.Chapter
			var toc []epub.TocItem
			for j := 0; j < 100; j++ {
				title := fmt.Sprintf("第 %d 章 漫长的夏日", j+1)
				spine = append(spine, epub.Chapter{Href: fmt.Sprintf("OEBPS/Text/ch%03d.xhtml", j), Title: title})
				toc = append(toc, epub.TocItem{Title: title, Chapter: j, Anchor: "section"})
			}
			for i := 0; i < n; i++ {
				p := filepath.Join(d, fmt.Sprintf("book-%05d.epub", i))
				if err := os.WriteFile(p, nil, 0600); err != nil {
					b.Fatal(err)
				}
				_, err := st.Upsert(context.Background(), &store.Book{Path: p, PathKey: p, Title: fmt.Sprintf("测试书籍 %d", i), Author: "作者", Description: strings.Repeat("书籍简介", 40), ChapterCount: 100, Spine: spine, TOC: toc})
				if err != nil {
					b.Fatal(err)
				}
			}
			r := httptest.NewRequest("GET", "/api/books", nil)
			run := func() {
				w := httptest.NewRecorder()
				s.handleListBooks(w, r)
				if w.Code != 200 || w.Body.Len() < n*100 {
					b.Fatal(w.Code, w.Body.Len())
				}
			}
			run()
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				run()
			}
		})
	}
}
