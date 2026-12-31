package epub

import (
	"strings"
	"testing"
)

func TestOriginalLayout(t *testing.T) {
	name := buildEPUB(t, map[string]string{
		"Text/ch.xhtml": `<html lang="zh"><head><title>初雪</title><link rel="stylesheet" href="../css/main.css"/><style>.head{color:#ace}</style></head>
 <body class="book"><h1 id="s">初雪</h1><p class="line"><ruby>雪<rt>ゆき</rt></ruby>与<em>山</em></p>
 <table><tr><td colspan="2">气温</td></tr></table>
 <img src="../img/snow%20day.jpg"/><a href="#s">本章</a><a href="next.xhtml#%E9%9B%AA">跨章</a></body></html>`,
		"css/main.css":  `@import url("color.css"); @font-face{font-family:"My Type";src:url('../fonts/test.woff2')} .line{background-image:url(../img/snow%20day.jpg)}`,
		"css/color.css": `@import "main.css"; .book{color:#345}`,
	})
	out, err := ReadOriginal(name, []Chapter{{Href: "Text/ch.xhtml"}, {Href: "Text/next.xhtml"}}, 0, "/asset?path=")
	if err != nil {
		t.Fatal(err)
	}
	if out.Title != "初雪" {
		t.Fatal(out.Title)
	}
	for _, want := range []string{`class="book"`, `id="s"`, "<ruby>雪<rt>ゆき</rt></ruby>", "<em>山</em>", `<td colspan="2">`, `data-chapter="0" data-anchor="s"`, `data-chapter="1" data-anchor="雪"`, `/asset?path=fonts%2Ftest.woff2`, `/asset?path=img%2Fsnow+day.jpg`, `.book{color:#345}`, `.head{color:#ace}`} {
		if !strings.Contains(out.Document, want) {
			t.Errorf("缺少 %s", want)
		}
	}
	if strings.Count(out.Document, ".book{color:#345}") != 1 {
		t.Fatal("CSS 重复导入")
	}
}
func TestOriginalOffline(t *testing.T) {
	name := buildEPUB(t, map[string]string{"a.xhtml": `<html><head><link rel="stylesheet" href="https://example.com/offline.css"/><style>p{background:url(https://example.com/bg.png)}</style></head><body><script>unused()</script><iframe></iframe><p onclick="unused()">正文</p><img src="https://example.com/image.jpg"/><a href="https://example.com">注</a></body></html>`})
	out, err := ReadOriginal(name, []Chapter{{Href: "a.xhtml"}}, 0, "/asset?path=")
	if err != nil {
		t.Fatal(err)
	}
	for _, skip := range []string{"example.com", "unused", "<iframe", "<script", "onclick"} {
		if strings.Contains(out.Document, skip) {
			t.Errorf("应被过滤: %q", skip)
		}
	}
	if !strings.Contains(out.Document, "正文") || !strings.Contains(out.Document, "default-src 'none'") {
		t.Fatal("文档缺少正文或加载策略")
	}
}
func TestLeadingContainerID(t *testing.T) {
	b, _, err := ExtractText(strings.NewReader(`<section id="ch"><h1>第一章</h1><p id="hello">第一章的开头</p><img id="pic" src="a.jpg"/></section>`), "")
	if err != nil || len(b) != 3 || b[0].Anchor != "ch" || b[1].Anchor != "hello" || b[2].Anchor != "pic" {
		t.Fatalf("丢失锚点 %#v %v", b, err)
	}
}

func TestSeveralAnchorsOnOneHeading(t *testing.T) {
	blocks, _, err := ExtractText(strings.NewReader(`<body><section id="outer"><h2 id="chapter"><a name="nav"></a>第三章</h2><p id="p">初雪</p></section></body>`), "")
	if err != nil || len(blocks) != 2 || blocks[0].Anchor != "chapter" || strings.Join(blocks[0].Aliases, ",") != "outer,nav" || blocks[1].Anchor != "p" || len(blocks[1].Aliases) != 0 {
		t.Fatalf("同一标题应支持多个入口: %#v %v", blocks, err)
	}
}

func TestLongHeadAndRuby(t *testing.T) {
	page := "<head><style>" + strings.Repeat(" ", 2050) + "</style></head><body><h1>春</h1><p><ruby>雪<rp>(</rp><rt>ゆき</rt><rp>)</rp></ruby>落了。</p></body>"
	b, title, err := ExtractText(strings.NewReader(page), "")
	if err != nil || len(b) != 2 || title != "春" || b[1].Text != "雪落了。" {
		t.Fatalf("简洁模式基文或编码错误: %#v %q %v", b, title, err)
	}
	name := buildEPUB(t, map[string]string{"a.xhtml": page})
	doc, err := ReadOriginal(name, []Chapter{{Href: "a.xhtml"}}, 0, "/asset?path=")
	if err != nil || !strings.Contains(doc.Document, "<rt>ゆき</rt>") {
		t.Fatalf("原文注音丢失: %#v %v", doc, err)
	}
}
