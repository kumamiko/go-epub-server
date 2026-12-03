package epub

import (
	"archive/zip"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"
)

// buildEPUB 在临时目录里生成一个最小但完整的 EPUB3，用于回归测试
func buildEPUB(t *testing.T, files map[string]string) string {
	t.Helper()
	return buildEPUBNamed(t, "sample.epub", files)
}

func buildEPUBNamed(t *testing.T, name string, files map[string]string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	zw := zip.NewWriter(f)
	// mimetype 放在第一个条目，其余按名字排序保证可重复
	names := make([]string, 0, len(files))
	for name := range files {
		if name != "mimetype" {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	if _, ok := files["mimetype"]; ok {
		names = append([]string{"mimetype"}, names...)
	}
	for _, name := range names {
		content := files[name]
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

const (
	testContainer = `<?xml version="1.0"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
  <rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles>
</container>`

	testOPF = `<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="uid">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:title>测试之书</dc:title>
    <dc:creator>某某</dc:creator>
    <dc:language>zh-CN</dc:language>
    <dc:identifier id="uid">urn:uuid:test</dc:identifier>
    <dc:description>&lt;b&gt;简介&lt;/b&gt;文本</dc:description>
  </metadata>
  <manifest>
    <item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>
    <item id="c1" href="c1.xhtml" media-type="application/xhtml+xml"/>
    <item id="c2" href="c2.xhtml" media-type="application/xhtml+xml"/>
    <item id="img" href="cover.jpg" media-type="image/jpeg"/>
  </manifest>
  <spine>
    <itemref idref="c1"/>
    <itemref idref="c2"/>
  </spine>
</package>`

	testNav = `<?xml version="1.0" encoding="UTF-8"?>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops">
<body>
  <nav epub:type="toc"><ol>
    <li><a href="c1.xhtml">第一章 起</a>
      <ol><li><a href="c1.xhtml#s1">第一节</a></li></ol>
    </li>
    <li><a href="c2.xhtml#top">第二章 承</a></li>
  </ol></nav>
</body></html>`

	testC1 = `<?xml version="1.0" encoding="UTF-8"?>
<html xmlns="http://www.w3.org/1999/xhtml"><head><title>第一章 起</title>
<style>p{color:red}</style></head>
<body>
  <h1 id="s1">第一章 起</h1>
  <p>第一段  文字，<img src="cover.jpg" alt="图"/></p>
  <p>第二段<br/>换行</p>
  <script>var a = 1;</script>
</body></html>`

	testC2 = `<?xml version="1.0" encoding="UTF-8"?>
<html xmlns="http://www.w3.org/1999/xhtml"><head><title>第二章</title></head>
<body><h2 id="top">第二章 承</h2><p>内容</p></body></html>`
)

func TestParseEPUB3(t *testing.T) {
	p := buildEPUB(t, map[string]string{
		"mimetype":               "application/epub+zip",
		"META-INF/container.xml": testContainer,
		"OEBPS/content.opf":      testOPF,
		"OEBPS/nav.xhtml":        testNav,
		"OEBPS/c1.xhtml":         testC1,
		"OEBPS/c2.xhtml":         testC2,
	})

	book, err := ParseFile(p)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if book.Title != "测试之书" || book.Author != "某某" {
		t.Fatalf("元数据错误: %+v", book.Meta)
	}
	if book.Description != "简介文本" {
		t.Fatalf("简介应去除标签，实际: %q", book.Description)
	}
	if len(book.Chapters) != 2 {
		t.Fatalf("spine 应有 2 章，实际 %d", len(book.Chapters))
	}
	if book.Chapters[0].Href != "OEBPS/c1.xhtml" {
		t.Fatalf("章节路径错误: %s", book.Chapters[0].Href)
	}
	if len(book.TOC) != 2 || len(book.TOC[0].Children) != 1 {
		t.Fatalf("目录层级错误: %+v", book.TOC)
	}
	if book.TOC[0].Chapter != 0 || book.TOC[1].Chapter != 1 {
		t.Fatalf("目录未映射到章节: %+v", book.TOC)
	}
	if book.TOC[1].Anchor != "top" {
		t.Fatalf("锚点丢失: %q", book.TOC[1].Anchor)
	}
	if book.Chapters[0].Title != "第一章 起" {
		t.Fatalf("章节标题回填失败: %q", book.Chapters[0].Title)
	}
}

func TestExtractText(t *testing.T) {
	blocks, title, err := ExtractText(strings.NewReader(testC1), "OEBPS")
	if err != nil {
		t.Fatal(err)
	}
	if title != "第一章 起" {
		t.Fatalf("标题错误: %q", title)
	}
	if len(blocks) != 4 {
		t.Fatalf("应提取 4 个块（标题+两段+图片），实际 %d: %+v", len(blocks), blocks)
	}
	if blocks[0].Type != "h1" || blocks[0].Anchor != "s1" {
		t.Fatalf("标题块错误: %+v", blocks[0])
	}
	if blocks[1].Text != "第一段 文字，" {
		t.Fatalf("段落文本错误: %q", blocks[1].Text)
	}
	if blocks[2].Type != "img" || blocks[2].Src != "OEBPS/cover.jpg" || blocks[2].Text != "图" {
		t.Fatalf("图片块错误: %+v", blocks[2])
	}
	if blocks[3].Text != "第二段\n换行" {
		t.Fatalf("换行处理错误: %q", blocks[3].Text)
	}
	for _, b := range blocks {
		if strings.Contains(b.Text, "var a") || strings.Contains(b.Text, "color:red") {
			t.Fatalf("脚本/样式未被丢弃: %q", b.Text)
		}
	}
}

func TestReadChapter(t *testing.T) {
	p := buildEPUB(t, map[string]string{
		"mimetype":               "application/epub+zip",
		"META-INF/container.xml": testContainer,
		"OEBPS/content.opf":      testOPF,
		"OEBPS/nav.xhtml":        testNav,
		"OEBPS/c1.xhtml":         testC1,
		"OEBPS/c2.xhtml":         testC2,
	})

	content, err := ReadChapter(p, "OEBPS/c1.xhtml")
	if err != nil {
		t.Fatal(err)
	}
	if len(content.Blocks) != 4 || content.Title != "第一章 起" {
		t.Fatalf("章节内容异常: %+v", content)
	}
	if _, err := ReadChapter(p, "OEBPS/none.xhtml"); err == nil {
		t.Fatal("缺失章节应返回错误")
	}
}

func TestInvalidFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.epub")
	if err := os.WriteFile(path, []byte("not a zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseFile(path); err == nil {
		t.Fatal("非法文件应返回错误")
	}
}

const (
	testOPF2 = `<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="2.0">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:title>旧格式书</dc:title><dc:creator>作者甲</dc:creator>
  </metadata>
  <manifest>
    <item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/>
    <item id="a" href="text/a.xhtml" media-type="application/xhtml+xml"/>
    <item id="b" href="text/b.xhtml" media-type="application/xhtml+xml"/>
  </manifest>
  <spine toc="ncx"><itemref idref="a"/><itemref idref="b"/></spine>
</package>`

	testNCX = `<?xml version="1.0" encoding="UTF-8"?>
<ncx xmlns="http://www.daisy.org/z3986/2005/ncx/" version="2005-1">
  <navMap>
    <navPoint id="n1"><navLabel><text>卷一</text></navLabel>
      <content src="text/a.xhtml"/>
      <navPoint id="n1a"><navLabel><text>卷一·上</text></navLabel><content src="text/a.xhtml#p1"/></navPoint>
    </navPoint>
    <navPoint id="n2"><navLabel><text>卷二</text></navLabel><content src="text/b.xhtml"/></navPoint>
  </navMap>
</ncx>`
)

// EPUB2 + NCX 目录，且正文绝对路径含子目录
func TestEPUB2NCX(t *testing.T) {
	p := buildEPUB(t, map[string]string{
		"mimetype":               "application/epub+zip",
		"META-INF/container.xml": testContainer,
		"OEBPS/content.opf":      testOPF2,
		"OEBPS/toc.ncx":          testNCX,
		"OEBPS/text/a.xhtml":     `<html><body><h1 id="p1">卷一</h1><p>甲</p></body></html>`,
		"OEBPS/text/b.xhtml":     `<html><body><h1>卷二</h1><p>乙</p></body></html>`,
	})
	book, err := ParseFile(p)
	if err != nil {
		t.Fatalf("EPUB2 解析失败: %v", err)
	}
	if len(book.Chapters) != 2 {
		t.Fatalf("章节数错误: %d", len(book.Chapters))
	}
	if book.Chapters[0].Href != "OEBPS/text/a.xhtml" {
		t.Fatalf("子目录路径解析错误: %s", book.Chapters[0].Href)
	}
	if len(book.TOC) != 2 || len(book.TOC[0].Children) != 1 {
		t.Fatalf("NCX 目录层级错误: %+v", book.TOC)
	}
	if book.TOC[0].Chapter != 0 || book.TOC[0].Children[0].Anchor != "p1" {
		t.Fatalf("NCX 映射错误: %+v", book.TOC[0])
	}
}

// GBK 编码正文：依赖 <meta charset> 自动识别
func TestGBKContent(t *testing.T) {
	gbkHTML := `<html><head><meta charset="gb18030"><title>第一章</title></head>
<body><p>中文段落，测试编码。</p></body></html>`
	enc := simplifiedchinese.GB18030.NewEncoder()
	encoded, err := enc.String(gbkHTML)
	if err != nil {
		t.Fatal(err)
	}
	blocks, title, err := ExtractText(strings.NewReader(encoded), "")
	if err != nil {
		t.Fatal(err)
	}
	if title != "第一章" {
		t.Fatalf("GBK 标题解码错误: %q", title)
	}
	if len(blocks) != 1 || blocks[0].Text != "中文段落，测试编码。" {
		t.Fatalf("GBK 正文解码错误: %+v", blocks)
	}
}

// 缺少 dc:title 时用文件名（去扩展名）兜底
func TestTitleFallbackToFileName(t *testing.T) {
	opfNoTitle := `<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="2.0">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:creator>某人</dc:creator></metadata>
  <manifest><item id="c1" href="c1.xhtml" media-type="application/xhtml+xml"/></manifest>
  <spine><itemref idref="c1"/></spine>
</package>`

	p := buildEPUBNamed(t, "三体：黑暗森林.epub", map[string]string{
		"mimetype":               "application/epub+zip",
		"META-INF/container.xml": testContainer,
		"OEBPS/content.opf":      opfNoTitle,
		"OEBPS/c1.xhtml":         `<html><body><h2>第一章</h2><p>正文</p></body></html>`,
	})
	book, err := ParseFile(p)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if book.Title != "三体：黑暗森林" {
		t.Fatalf("应回退到文件名，实际: %q", book.Title)
	}
}

func TestTitleFromPath(t *testing.T) {
	cases := map[string]string{
		"/home/me/books/三体.epub":      "三体",
		"/home/me/books/My Book.epub": "My Book",
		"relative/no-ext":             "no-ext",
		"/srv/a.b.c.epub":             "a.b.c",
	}
	for in, want := range cases {
		if got := TitleFromPath(in); got != want {
			t.Fatalf("TitleFromPath(%q) = %q, want %q", in, got, want)
		}
	}
}

// 图片：相对路径解析、SVG 包裹的 image、外链与越界地址
func TestImageBlocks(t *testing.T) {
	html := `<html><body>
<p>前文</p>
<p><img src="../Images/Pic%201.jpg" alt="插图"/></p>
<p><img src="https://example.com/x.png" alt="外链"/></p>
<p><img src="../../../etc/passwd" alt="越界"/></p>
<svg viewBox="0 0 100 100"><image xlink:href="cover.svg"/><text>图内文字</text></svg>
<p><img src="data:image/png;base64,AAAA" alt="内联"/></p>
</body></html>`
	blocks, _, err := ExtractText(strings.NewReader(html), "OEBPS/text")
	if err != nil {
		t.Fatal(err)
	}
	var imgs []string
	for _, b := range blocks {
		if b.Type == "img" {
			imgs = append(imgs, b.Src)
		}
		if strings.Contains(b.Text, "图内文字") {
			t.Fatalf("SVG 内文字不应进正文: %+v", b)
		}
	}
	if len(imgs) != 2 {
		t.Fatalf("应只保留 2 张可解析图片，实际 %v", imgs)
	}
	if imgs[0] != "OEBPS/Images/Pic 1.jpg" {
		t.Fatalf("相对路径解析错误: %q", imgs[0])
	}
	if imgs[1] != "OEBPS/text/cover.svg" {
		t.Fatalf("SVG image 解析错误: %q", imgs[1])
	}
}

func TestResolveAsset(t *testing.T) {
	cases := []struct{ base, ref, want string }{
		{"OEBPS", "images/a.jpg", "OEBPS/images/a.jpg"},
		{"OEBPS/text", "../images/a.jpg", "OEBPS/images/a.jpg"},
		{"OEBPS", "/images/a.jpg", "images/a.jpg"},
		{"OEBPS", "a.jpg?x=1#frag", "OEBPS/a.jpg"},
		{"OEBPS", "../../a.jpg", ""},
		{"OEBPS", "http://a/b.png", ""},
		{"OEBPS", "data:image/png;base64,AAA", ""},
		{"OEBPS", "  ", ""},
	}
	for _, c := range cases {
		if got := resolveAsset(c.base, c.ref); got != c.want {
			t.Fatalf("resolveAsset(%q,%q) = %q, want %q", c.base, c.ref, got, c.want)
		}
	}
}
