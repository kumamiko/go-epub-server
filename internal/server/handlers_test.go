package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go-epub/internal/store"
)

func testBook(t *testing.T, path, title string, ink color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 24, 30))
	for y := 0; y < 30; y++ {
		for x := 0; x < 24; x++ {
			img.Set(x, y, ink)
		}
	}
	var pic bytes.Buffer
	if err := png.Encode(&pic, img); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	for n, data := range map[string]string{
		"book.opf":  `<package><metadata><title>` + title + `</title></metadata><manifest><item id="c" href="c.xhtml" media-type="application/xhtml+xml"/><item id="pic" href="cover.png" properties="cover-image" media-type="image/png"/></manifest><spine><itemref idref="c"/></spine></package>`,
		"c.xhtml":   "<html><head><title>" + title + "</title></head><body><h1>" + title + "</h1><p>内容</p></body></html>",
		"cover.png": pic.String()} {
		w, err := z.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return pic.Bytes()
}

func TestReadRefreshAndProgress(t *testing.T) {
	d := t.TempDir()
	db, err := store.Open(filepath.Join(d, "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := &Server{store: db, thumbDir: d, cache: newChapterCache(1 << 20), formatSlots: make(chan struct{}, 2)}
	router := &Router{}
	router.Handle("GET", "/b/{id}/chapter", s.handleChapter)
	router.Handle("GET", "/b/{id}/cover", s.handleCover)
	router.Handle("GET", "/b/{id}/asset", s.handleAsset)
	router.Handle("POST", "/b/{id}/progress", s.handleSaveProgress)
	router.Handle("GET", "/b/{id}", s.handleGetBook)
	run := func(method, url, body string, h map[string]string, code int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, url, strings.NewReader(body))
		for k, v := range h {
			req.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != code {
			t.Fatalf("%s 状态 %d: %s", url, w.Code, w.Body.String())
		}
		return w
	}
	path := filepath.Join(d, "book.epub")
	pic := testBook(t, path, "初版", color.RGBA{R: 180, A: 255})
	b, _, err := s.addByPath(httptest.NewRequest(http.MethodGet, "/", nil), path, true)
	if err != nil || b.ID != 1 || !b.HasCover {
		t.Fatal("导入失败", b, err)
	}
	first := run("GET", "/b/1/cover", "", nil, 200).Body.Bytes()
	for _, q := range []string{"", "&layout=original", "&layout=original", ""} {
		rsp := run("GET", "/b/1/chapter?index=0"+q, "", nil, 200)
		var doc chapterResp
		if e := json.Unmarshal(rsp.Body.Bytes(), &doc); e != nil || (q != "") != (doc.Original != nil) || doc.Title != "初版" {
			t.Fatal(q, e, doc)
		}
	}
	if len(s.cache.items) != 2 {
		t.Fatal("排版缓存未分离")
	}
	res := run("GET", "/b/1/asset?path=cover.png", "", nil, 200)
	if !bytes.Equal(res.Body.Bytes(), pic) {
		t.Fatal("资源损坏")
	}
	partial := run("GET", "/b/1/asset?path=cover.png", "", map[string]string{"Range": "bytes=2-8"}, 206)
	if !bytes.Equal(partial.Body.Bytes(), pic[2:9]) {
		t.Fatal("Range 结果错误")
	}
	run("GET", "/b/1/asset?path=cover.png", "", map[string]string{"If-None-Match": res.Header().Get("ETag")}, 304)
	run("GET", "/b/1/asset?path=c.xhtml", "", nil, 415)
	run("GET", "/b/1/chapter?index=NaN", "", nil, 400)
	run("POST", "/b/1/progress", `{"chapter":2}`, nil, 400)
	run("POST", "/b/1/progress", `{"offset":0.5,"percent":0.5,"title":"`+strings.Repeat("雪", 100)+`"}`, nil, 200)
	run("POST", "/b/40/progress", `{}`, nil, 404)
	testBook(t, path, "再版", color.RGBA{G: 180, A: 255})
	stamp := time.Now().Add(3 * time.Second)
	if e := os.Chtimes(path, stamp, stamp); e != nil {
		t.Fatal(e)
	}
	run("GET", "/b/1/chapter?index=0", "", nil, 409)
	resp := run("GET", "/b/1", "", nil, 200)
	if !strings.Contains(resp.Body.String(), "再版") || !strings.Contains(resp.Body.String(), strings.Repeat("雪", 100)) {
		t.Fatal(resp.Body.String())
	}
	if len(s.cache.items) != 0 {
		t.Fatal("没有清理旧版本缓存")
	}
	next := run("GET", "/b/1/cover", "", nil, 200).Body.Bytes()
	if bytes.Equal(first, next) {
		t.Fatal("旧图未失效")
	}
}
func TestCacheBudget(t *testing.T) {
	c := newChapterCache(1000)
	c.put("1:a", make([]byte, 305))
	c.put("2:a", make([]byte, 305))
	c.put("3:a", make([]byte, 305))
	if _, ok := c.get("1:a"); ok || c.size > 1000 {
		t.Fatal("LRU 淘汰失败")
	}
	c.removeBook(2)
	if _, ok := c.get("3:a"); !ok {
		t.Fatal("不应清除其他书")
	}
	c.put("4:a", make([]byte, 501))
	if _, ok := c.get("4:a"); ok {
		t.Fatal("超大项目不应被缓存")
	}
}
