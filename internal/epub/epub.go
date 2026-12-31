// Package epub 实现轻量级 EPUB 解析：只读取目录结构、OPF 元数据与正文纯文本。
// 设计目标：低内存占用（zip 中央目录按需读取，正文逐章节流式解析，不构建完整 DOM）。
package epub

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

// 单文件最大读取量，防御畸形/超大 EPUB 造成的内存暴涨
const (
	maxOPFSize     = 4 << 20
	maxTOCSize     = 4 << 20
	maxChapterSize = 8 << 20
)

// Meta 书籍元数据
type Meta struct {
	Title       string `json:"title"`
	Author      string `json:"author"`
	Language    string `json:"language"`
	Publisher   string `json:"publisher"`
	Description string `json:"description"`
	Version     string `json:"version"`
	Identifier  string `json:"identifier"`
}

// Chapter 阅读顺序中的一章（对应 spine 中的一个 itemref）
type Chapter struct {
	Href  string `json:"href"`  // zip 内路径
	Title string `json:"title"` // 来自目录，可能为空
}

// TocItem 目录节点
type TocItem struct {
	Title    string    `json:"title"`
	Chapter  int       `json:"chapter"` // 对应 Chapters 下标，-1 表示未映射
	Anchor   string    `json:"anchor,omitempty"`
	Children []TocItem `json:"children,omitempty"`
}

// Book 解析结果
type Book struct {
	Meta
	Chapters []Chapter `json:"chapters"`
	TOC      []TocItem `json:"toc"`
}

// Block 正文段落
type Block struct {
	Type    string   `json:"t"`
	Text    string   `json:"x"`
	Anchor  string   `json:"a,omitempty"`       // 原文中的 id/name，用于目录锚点定位
	Aliases []string `json:"aliases,omitempty"` // 同一块上的其他锚点（容器或行内标记）
	Src     string   `json:"src,omitempty"`     // 仅 Type=img 时有效：图片在 zip 内的路径
}

// ChapterContent 章节正文
type ChapterContent struct {
	Title  string  `json:"title"`
	Blocks []Block `json:"blocks"`
}

// ErrNotEPUB 表示不是合法的 EPUB
var ErrNotEPUB = errors.New("不是有效的 EPUB 文件")

// ParseFile 解析 EPUB 的结构信息（不含正文）
func ParseFile(filePath string) (*Book, error) {
	zr, err := zip.OpenReader(filePath)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNotEPUB, err)
	}
	defer zr.Close()

	book, err := ParseZip(zr.File)
	if err != nil {
		return nil, err
	}
	// 元数据里没有 dc:title 时，用文件名（去掉扩展名）兜底
	if strings.TrimSpace(book.Title) == "" {
		book.Title = TitleFromPath(filePath)
	}
	return book, nil
}

// TitleFromPath 用文件名兜底书名：去掉扩展名，失败才用占位文案
func TitleFromPath(p string) string {
	base := filepath.Base(strings.TrimSpace(p))
	if base == "" || base == "." || base == string(os.PathSeparator) {
		return UntitledFallback
	}
	name := strings.TrimSpace(strings.TrimSuffix(base, filepath.Ext(base)))
	if name == "" {
		name = strings.TrimSpace(base)
	}
	if name == "" {
		return UntitledFallback
	}
	return name
}

// UntitledFallback 连文件名都拿不到时的最后兜底
const UntitledFallback = "未命名书籍"

// ParseZip 从已打开的 zip 文件列表中解析
func ParseZip(files []*zip.File) (*Book, error) {
	entries := entryMap(files)
	opfPath, err := findOPF(entries)
	if err != nil {
		return nil, err
	}
	opfFile, ok := entries[opfPath]
	if !ok {
		return nil, fmt.Errorf("%w: 找不到 OPF 文件 %s", ErrNotEPUB, opfPath)
	}
	raw, err := readEntry(opfFile, maxOPFSize)
	if err != nil {
		return nil, fmt.Errorf("读取 OPF 失败: %w", err)
	}
	pkg, err := decodeOPF(raw)
	if err != nil {
		return nil, fmt.Errorf("解析 OPF 失败: %w", err)
	}

	baseDir := path.Dir(opfPath)
	book := &Book{}
	book.Title = firstNonEmpty(pkg.Meta.Titles...)
	book.Author = joinLimited(pkg.Meta.Creators, " / ")
	book.Language = firstNonEmpty(pkg.Meta.Languages...)
	book.Publisher = firstNonEmpty(pkg.Meta.Publishers...)
	book.Description = stripTags(firstNonEmpty(pkg.Meta.Descriptions...))
	book.Version = strings.TrimSpace(pkg.Version)
	book.Identifier = identifier(pkg)

	// manifest: id -> item
	manifest := make(map[string]opfItem, len(pkg.Manifest.Items))
	for _, it := range pkg.Manifest.Items {
		manifest[it.ID] = it
	}

	// spine -> chapters
	index := make(map[string]int, len(pkg.Spine.ItemRefs))
	for _, ref := range pkg.Spine.ItemRefs {
		it, ok := manifest[ref.IDRef]
		if !ok {
			continue
		}
		mt := strings.ToLower(it.MediaType)
		if mt != "" && !strings.Contains(mt, "html") && !strings.Contains(mt, "xml") {
			continue // 跳过图片等非文本 spine 项
		}
		href, _ := splitHref(baseDir, it.Href)
		if _, ok := entries[href]; !ok {
			continue
		}
		if _, dup := index[href]; dup {
			continue
		}
		index[href] = len(book.Chapters)
		book.Chapters = append(book.Chapters, Chapter{Href: href})
	}

	// TOC：优先 EPUB3 nav，其次 NCX
	var rawTOC []rawToc
	if navItem, ok := findNavItem(pkg.Manifest.Items); ok {
		href, _ := splitHref(baseDir, navItem.Href)
		if f, ok := entries[href]; ok {
			if b, err := readEntry(f, maxTOCSize); err == nil {
				rawTOC = parseNavDoc(b, path.Dir(href))
			}
		}
	}
	if len(rawTOC) == 0 {
		ncxID := pkg.Spine.Toc
		ncxItem, ok := manifest[ncxID]
		if !ok {
			for _, it := range pkg.Manifest.Items {
				if strings.Contains(strings.ToLower(it.MediaType), "dtbncx") {
					ncxItem, ok = it, true
					break
				}
			}
		}
		if ok {
			href, _ := splitHref(baseDir, ncxItem.Href)
			if f, ok := entries[href]; ok {
				if b, err := readEntry(f, maxTOCSize); err == nil {
					rawTOC = parseNCX(b, path.Dir(href))
				}
			}
		}
	}

	book.TOC = resolveTOC(rawTOC, index)

	// 用目录标题回填章节标题
	walkTOC(book.TOC, func(t TocItem) {
		if t.Chapter >= 0 && t.Chapter < len(book.Chapters) && book.Chapters[t.Chapter].Title == "" && t.Title != "" {
			book.Chapters[t.Chapter].Title = t.Title
		}
	})

	if len(book.Chapters) == 0 {
		return nil, fmt.Errorf("%w: spine 为空，没有可阅读的正文", ErrNotEPUB)
	}
	return book, nil
}

// ReadChapter 读取指定章节的正文（纯文本块 + 图片引用）
func ReadChapter(filePath, href string) (*ChapterContent, error) {
	zr, err := zip.OpenReader(filePath)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNotEPUB, err)
	}
	defer zr.Close()

	f := Lookup(zr.File, href)
	if f == nil {
		return nil, fmt.Errorf("章节不存在: %s", href)
	}
	if f.UncompressedSize64 > maxChapterSize {
		return nil, fmt.Errorf("单章超过 8 MiB，请拆分后再读")
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()

	// baseDir 用于把章节内的相对图片地址解析成 zip 内绝对路径
	blocks, title, err := ExtractText(io.LimitReader(rc, maxChapterSize), path.Dir(href))
	if err != nil {
		return nil, err
	}
	return &ChapterContent{Title: title, Blocks: blocks}, nil
}

// ---------------------------------------------------------------- zip helpers

// 单项查找无需分配整个 ZIP 的索引。
func Lookup(files []*zip.File, name string) *zip.File {
	for _, f := range files {
		if f.Name == name {
			return f
		}
	}
	for _, f := range files {
		if strings.EqualFold(f.Name, name) {
			return f
		}
		if strings.Contains(f.Name, "%") {
			if u, e := url.PathUnescape(f.Name); e == nil && u == name {
				return f
			}
		}
	}
	return nil
}

func entryMap(files []*zip.File) map[string]*zip.File {
	m := make(map[string]*zip.File, len(files))
	for _, f := range files {
		if strings.HasSuffix(f.Name, "/") {
			continue
		}
		m[f.Name] = f
		if u, err := url.PathUnescape(f.Name); err == nil && u != f.Name {
			if _, ok := m[u]; !ok {
				m[u] = f
			}
		}
	}
	return m
}

func readEntry(f *zip.File, limit int64) ([]byte, error) {
	if f.UncompressedSize64 > uint64(limit) {
		return nil, fmt.Errorf("文件过大: %s", f.Name)
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, limit))
}

func findOPF(entries map[string]*zip.File) (string, error) {
	if f, ok := entries["META-INF/container.xml"]; ok {
		b, err := readEntry(f, 1<<20)
		if err == nil {
			var c struct {
				Rootfiles []struct {
					FullPath  string `xml:"full-path,attr"`
					MediaType string `xml:"media-type,attr"`
				} `xml:"rootfiles>rootfile"`
			}
			if xml.Unmarshal(b, &c) == nil {
				for _, rf := range c.Rootfiles {
					if rf.FullPath != "" {
						if _, ok := entries[rf.FullPath]; ok {
							return rf.FullPath, nil
						}
						if u, err := url.PathUnescape(rf.FullPath); err == nil {
							if _, ok := entries[u]; ok {
								return u, nil
							}
						}
					}
				}
			}
		}
	}
	// 兜底：直接找 .opf
	for name := range entries {
		if strings.HasSuffix(strings.ToLower(name), ".opf") {
			return name, nil
		}
	}
	return "", fmt.Errorf("%w: 找不到 container.xml / OPF", ErrNotEPUB)
}

// ---------------------------------------------------------------- OPF

type opfItem struct {
	ID         string `xml:"id,attr"`
	Href       string `xml:"href,attr"`
	MediaType  string `xml:"media-type,attr"`
	Properties string `xml:"properties,attr"`
}

type opfPackage struct {
	XMLName xml.Name `xml:"package"`
	Version string   `xml:"version,attr"`
	Meta    struct {
		Titles       []string `xml:"title"`
		Creators     []string `xml:"creator"`
		Languages    []string `xml:"language"`
		Publishers   []string `xml:"publisher"`
		Descriptions []string `xml:"description"`
		Identifiers  []struct {
			ID    string `xml:"id,attr"`
			Value string `xml:",chardata"`
		} `xml:"identifier"`
		// EPUB2 用 <meta name="cover" content="封面item的id"/> 指定封面
		Metas []struct {
			Name    string `xml:"name,attr"`
			Content string `xml:"content,attr"`
		} `xml:"meta"`
	} `xml:"metadata"`
	Manifest struct {
		Items []opfItem `xml:"item"`
	} `xml:"manifest"`
	Spine struct {
		Toc      string `xml:"toc,attr"`
		ItemRefs []struct {
			IDRef  string `xml:"idref,attr"`
			Linear string `xml:"linear,attr"`
		} `xml:"itemref"`
	} `xml:"spine"`
}

func decodeOPF(b []byte) (*opfPackage, error) {
	var pkg opfPackage
	d := xml.NewDecoder(bytes.NewReader(b))
	d.Strict = false
	d.CharsetReader = charset.NewReaderLabel
	d.Entity = xml.HTMLEntity
	if err := d.Decode(&pkg); err != nil {
		return nil, err
	}
	return &pkg, nil
}

func identifier(pkg *opfPackage) string {
	if len(pkg.Meta.Identifiers) == 0 {
		return ""
	}
	return strings.TrimSpace(pkg.Meta.Identifiers[0].Value)
}

func findNavItem(items []opfItem) (opfItem, bool) {
	for _, it := range items {
		for _, p := range strings.Fields(strings.ToLower(it.Properties)) {
			if p == "nav" {
				return it, true
			}
		}
	}
	return opfItem{}, false
}

// ---------------------------------------------------------------- TOC

type rawToc struct {
	Title    string
	Path     string // zip 内绝对路径
	Anchor   string
	Children []rawToc
}

func parseNCX(b []byte, baseDir string) []rawToc {
	type navPoint struct {
		Label struct {
			Text string `xml:"text"`
		} `xml:"navLabel"`
		Content struct {
			Src string `xml:"src,attr"`
		} `xml:"content"`
		Children []navPoint `xml:"navPoint"`
	}
	var doc struct {
		NavMap struct {
			Points []navPoint `xml:"navPoint"`
		} `xml:"navMap"`
	}
	d := xml.NewDecoder(bytes.NewReader(b))
	d.Strict = false
	d.CharsetReader = charset.NewReaderLabel
	d.Entity = xml.HTMLEntity
	if err := d.Decode(&doc); err != nil {
		return nil
	}
	var conv func(pts []navPoint) []rawToc
	conv = func(pts []navPoint) []rawToc {
		out := make([]rawToc, 0, len(pts))
		for _, p := range pts {
			zp, frag := splitHref(baseDir, p.Content.Src)
			t := rawToc{
				Title:    cleanText(p.Label.Text),
				Path:     zp,
				Anchor:   frag,
				Children: conv(p.Children),
			}
			out = append(out, t)
		}
		return out
	}
	return conv(doc.NavMap.Points)
}

func parseNavDoc(b []byte, baseDir string) []rawToc {
	doc, err := html.Parse(bytes.NewReader(b))
	if err != nil {
		return nil
	}
	var nav, firstNav *html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "nav" {
			if firstNav == nil {
				firstNav = n
			}
			for _, a := range n.Attr {
				v := strings.ToLower(a.Val)
				if ((a.Key == "type" || a.Key == "epub:type") && strings.Contains(v, "toc")) || (a.Key == "role" && v == "doc-toc") {
					if nav == nil {
						nav = n
					}
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	if nav == nil {
		nav = firstNav
	}
	if nav == nil {
		return nil
	}
	ol := findChild(nav, "ol")
	if ol == nil {
		return nil
	}
	return parseOL(ol, baseDir)
}

func parseOL(ol *html.Node, baseDir string) []rawToc {
	var out []rawToc
	for li := ol.FirstChild; li != nil; li = li.NextSibling {
		if li.Type != html.ElementNode || li.Data != "li" {
			continue
		}
		var a, sub *html.Node
		for c := li.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode {
				continue
			}
			switch c.Data {
			case "a", "span":
				if a == nil {
					a = c
				}
			case "ol":
				sub = c
			}
		}
		item := rawToc{}
		if a != nil {
			item.Title = cleanText(nodeText(a))
			for _, at := range a.Attr {
				if at.Key == "href" {
					item.Path, item.Anchor = splitHref(baseDir, at.Val)
				}
			}
		}
		if sub != nil {
			item.Children = parseOL(sub, baseDir)
		}
		if item.Title == "" && len(item.Children) == 0 {
			continue
		}
		out = append(out, item)
	}
	return out
}

func findChild(n *html.Node, tag string) *html.Node {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && c.Data == tag {
			return c
		}
	}
	return nil
}

func nodeText(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(x *html.Node) {
		if x.Type == html.TextNode {
			b.WriteString(x.Data)
		}
		for c := x.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return b.String()
}

func resolveTOC(raw []rawToc, index map[string]int) []TocItem {
	out := make([]TocItem, 0, len(raw))
	for _, r := range raw {
		it := TocItem{Title: r.Title, Chapter: -1}
		if r.Path != "" {
			if i, ok := index[r.Path]; ok {
				it.Chapter = i
				it.Anchor = r.Anchor
			}
		}
		it.Children = resolveTOC(r.Children, index)
		if it.Chapter < 0 && len(it.Children) > 0 {
			it.Chapter = it.Children[0].Chapter
		}
		if it.Title == "" {
			continue
		}
		out = append(out, it)
	}
	return out
}

func walkTOC(items []TocItem, fn func(TocItem)) {
	for _, it := range items {
		fn(it)
		walkTOC(it.Children, fn)
	}
}

// ---------------------------------------------------------------- href helpers

// splitHref 把 OPF 内的相对 href 解析成 zip 内绝对路径 + 锚点
func splitHref(baseDir, href string) (string, string) {
	p, frag := normalizeHref(href)
	if p == "" {
		return "", frag
	}
	full := p
	if !strings.HasPrefix(p, "/") {
		full = path.Join(baseDir, p)
	}
	return strings.TrimPrefix(path.Clean(full), "/"), frag
}

func normalizeHref(href string) (string, string) {
	href = strings.TrimSpace(href)
	frag := ""
	if i := strings.IndexByte(href, '#'); i >= 0 {
		frag = href[i+1:]
		href = href[:i]
	}
	if i := strings.IndexByte(href, '?'); i >= 0 {
		href = href[:i]
	}
	if u, err := url.PathUnescape(href); err == nil {
		href = u
	}
	if decoded, e := url.PathUnescape(frag); e == nil {
		frag = decoded
	}
	return href, frag
}

// ---------------------------------------------------------------- misc

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s = strings.TrimSpace(s); s != "" {
			return s
		}
	}
	return ""
}

func joinLimited(ss []string, sep string) string {
	out := make([]string, 0, 2)
	for _, s := range ss {
		s = strings.TrimSpace(s)
		if s == "" || len(out) >= 2 {
			continue
		}
		out = append(out, s)
	}
	return strings.Join(out, sep)
}

func cleanText(s string) string {
	s = strings.ReplaceAll(s, "\u00a0", " ")
	return strings.Join(strings.Fields(s), " ")
}

func stripTags(s string) string {
	if s == "" {
		return ""
	}
	var b strings.Builder
	depth := 0
	for _, r := range s {
		switch r {
		case '<':
			depth++
		case '>':
			if depth > 0 {
				depth--
			}
		default:
			if depth == 0 {
				b.WriteRune(r)
			}
		}
	}
	return cleanText(b.String())
}
