package epub

import (
	"bufio"
	"bytes"
	"io"
	"net/url"
	"path"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

// blockTag 决定一个 HTML 标签在正文中对应哪种块类型
var blockTag = map[string]string{
	"p":          "p",
	"div":        "p",
	"section":    "p",
	"article":    "p",
	"main":       "p",
	"header":     "p",
	"footer":     "p",
	"aside":      "p",
	"figure":     "p",
	"center":     "p",
	"address":    "p",
	"dd":         "p",
	"dt":         "p",
	"td":         "p",
	"th":         "p",
	"caption":    "p",
	"li":         "li",
	"blockquote": "quote",
	"pre":        "pre",
	"h1":         "h1",
	"h2":         "h2",
	"h3":         "h3",
	"h4":         "h4",
	"h5":         "h5",
	"h6":         "h6",
}

// skipTag 这些标签的内容直接丢弃（脚本、多媒体等）
var skipTag = map[string]bool{
	"script":   true,
	"style":    true,
	"math":     true,
	"iframe":   true,
	"object":   true,
	"embed":    true,
	"video":    true,
	"audio":    true,
	"canvas":   true,
	"noscript": true,
	"head":     true,
	"rt":       true, // 简洁排版只保留 ruby 基文
	"rp":       true,
}

// EPUB 章节无编码声明时按 UTF-8 读取。长篇 ASCII 样式表可能占满编码探测的前 1024 字节。
func markupReader(r io.Reader) io.Reader {
	br := bufio.NewReader(r)
	prefix, _ := br.Peek(1024)
	_, name, certain := charset.DetermineEncoding(prefix, "")
	if !certain && name == "windows-1252" && !bytes.Contains(bytes.ToLower(prefix), []byte("charset")) {
		return br
	}
	if name == "utf-8" {
		return br
	}
	decoded, err := charset.NewReaderLabel(name, br)
	if err != nil {
		return br
	}
	return decoded
}

// ExtractText 从 XHTML 中流式抽取正文块（文本段 + 图片引用），非文本资源不入内存。
// baseDir 是当前 XHTML 在 zip 内的目录，用于把 <img src> 解析成绝对路径。
// 返回块列表与章节标题（<title> 或首个标题段落）。
func ExtractText(r io.Reader, baseDir string) ([]Block, string, error) {
	z := html.NewTokenizer(markupReader(r))

	var (
		blocks    []Block
		cur       *strings.Builder
		curType   string
		anchor    string
		aliases   []string
		titleBuf  strings.Builder
		inTitle   bool
		svgDepth  int
		skipStack []string

		// <figcaption> 的文本回填到紧邻的图片块，避免与 alt 重复成两行
		captionBuf strings.Builder
		inCaption  bool
	)

	// 空容器、标题及标题内的 <a name> 可能各有独立目录入口，全部关联到同一个可见块。
	addAnchor := func(id string, primary bool) {
		if id == "" || id == anchor {
			return
		}
		if anchor == "" {
			anchor = id
			return
		}
		if primary {
			anchor, id = id, anchor
		}
		aliases = append(aliases, id)
	}
	push := func(b Block) {
		b.Anchor, b.Aliases = anchor, aliases
		blocks = append(blocks, b)
		anchor, aliases = "", nil
	}
	flush := func() {
		if cur == nil {
			return
		}
		text := normalizeBlockText(cur.String())
		if text != "" {
			if curType == "" {
				curType = "p"
			}
			push(Block{Type: curType, Text: text})
		}
		cur = nil
		curType = ""
	}
	startBlock := func(t string) {
		flush()
		curType = t
		cur = &strings.Builder{}
	}
	appendText := func(s string) {
		if s == "" {
			return
		}
		if cur == nil {
			cur = &strings.Builder{}
			curType = "p"
		}
		cur.WriteString(s)
	}

	for {
		tt := z.Next()
		switch tt {
		case html.ErrorToken:
			if e := z.Err(); e != nil && e != io.EOF {
				return nil, "", e
			}
			flush()
			title := cleanText(titleBuf.String())
			if title == "" {
				title = firstHeading(blocks)
			}
			return trimBlocks(blocks), title, nil

		case html.TextToken:
			if inTitle {
				titleBuf.Write(z.Text())
				continue
			}
			if len(skipStack) > 0 || svgDepth > 0 {
				continue
			}
			if inCaption {
				captionBuf.Write(z.Text())
				continue
			}
			appendText(string(z.Text()))

		case html.StartTagToken, html.SelfClosingTagToken:
			nb, _ := z.TagName()
			name := strings.ToLower(string(nb))
			if name == "title" {
				if svgDepth > 0 {
					continue
				}
				if tt == html.StartTagToken {
					skipStack = append(skipStack, name)
					inTitle = true
				}
				continue
			}
			if name == "embed" {
				continue
			}
			if skipTag[name] {
				if tt == html.StartTagToken {
					skipStack = append(skipStack, name)
				}
				continue
			}
			if len(skipStack) > 0 {
				continue
			}
			at := readAttrs(z)
			if name == "figcaption" {
				flush()
				inCaption = true
				captionBuf.Reset()
				continue
			}
			if name == "svg" {
				addAnchor(at.id, false)
				// SVG 内部只认 <image>，path/text 等不进正文
				if tt == html.StartTagToken {
					svgDepth++
				}
				continue
			}
			if name == "img" || name == "image" {
				// 图片单独成块，先收尾当前段落
				if src := resolveAsset(baseDir, at.src); src != "" {
					flush()
					addAnchor(at.id, true)
					push(Block{Type: "img", Src: src, Text: cleanText(at.alt)})
					cur = nil
				}
				continue
			}
			if svgDepth > 0 {
				continue
			}
			switch name {
			case "br":
				appendText("\n")
			case "hr":
				flush()
				addAnchor(at.id, true)
				push(Block{Type: "hr"})
			default:
				if bt, ok := blockTag[name]; ok {
					startBlock(bt)
					addAnchor(at.id, true)
				} else {
					addAnchor(at.id, false)
				}
			}

		case html.EndTagToken:
			nb, _ := z.TagName()
			name := strings.ToLower(string(nb))
			if name == "figcaption" {
				if inCaption {
					inCaption = false
					fillCaption(blocks, cleanText(captionBuf.String()))
				}
				continue
			}
			if name == "svg" {
				if svgDepth > 0 {
					svgDepth--
				}
				continue
			}
			if n := len(skipStack); n > 0 && skipStack[n-1] == name {
				skipStack = skipStack[:n-1]
				if name == "title" {
					inTitle = false
				}
				continue
			}
			if len(skipStack) > 0 || svgDepth > 0 {
				continue
			}
			if _, ok := blockTag[name]; ok {
				flush()
			}
		}
	}
}

// tagAttr 只保留正文关心的几个属性，避免给每个标签建 map 带来额外分配
type tagAttr struct {
	id  string
	src string
	alt string
}

// readAttrs 读取当前标签的属性（id/name、src/href、alt）
func readAttrs(z *html.Tokenizer) tagAttr {
	var a tagAttr
	for {
		k, v, more := z.TagAttr()
		switch string(k) {
		case "id", "name":
			if a.id == "" && len(v) > 0 {
				a.id = string(v)
			}
		case "src", "href", "xlink:href":
			if a.src == "" && len(v) > 0 {
				a.src = string(v)
			}
		case "alt":
			a.alt = string(v)
		}
		if !more {
			return a
		}
	}
}

// resolveAsset 把 XHTML 里的相对资源地址解析成 zip 内绝对路径。
// 外链、内联 data: 与越出压缩包根目录的地址一律返回空串（不加载）。
func resolveAsset(baseDir, ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	// 去掉查询串与锚点
	if i := strings.IndexAny(ref, "?#"); i >= 0 {
		ref = ref[:i]
	}
	if ref == "" {
		return ""
	}
	low := strings.ToLower(ref)
	if strings.HasPrefix(low, "data:") || strings.HasPrefix(low, "//") || strings.Contains(low, "://") {
		return ""
	}
	if u, err := url.PathUnescape(ref); err == nil {
		ref = u
	}
	// 以 / 开头表示压缩包根目录，否则相对当前章节所在目录
	var joined string
	if strings.HasPrefix(ref, "/") {
		joined = ref
	} else {
		joined = path.Join(baseDir, ref)
	}
	p := strings.TrimPrefix(path.Clean(joined), "/")
	if p == "" || p == "." || p == ".." || strings.HasPrefix(p, "../") {
		return ""
	}
	return p
}

// fillCaption 把图注写回最近的图片块（就近 3 个块内查找）
func fillCaption(blocks []Block, text string) {
	if text == "" {
		return
	}
	for i := len(blocks) - 1; i >= 0 && i >= len(blocks)-3; i-- {
		if blocks[i].Type == "img" {
			blocks[i].Text = text
			return
		}
	}
}

func firstHeading(blocks []Block) string {
	for _, b := range blocks {
		switch b.Type {
		case "h1", "h2", "h3":
			return b.Text
		}
	}
	return ""
}

// normalizeBlockText 折叠空白，但保留 <br> 产生的换行
func normalizeBlockText(s string) string {
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	pendingSpace := false
	hasContent := false
	lastNewline := false
	for _, r := range s {
		switch r {
		case ' ', '\t', '\v', '\f', '\r', '\u00a0', '\u3000':
			pendingSpace = true
		case '\n':
			if hasContent && !lastNewline {
				b.WriteByte('\n')
				lastNewline = true
			}
			pendingSpace = false
		default:
			if pendingSpace && hasContent && !lastNewline {
				b.WriteByte(' ')
			}
			pendingSpace = false
			b.WriteRune(r)
			hasContent = true
			lastNewline = false
		}
	}
	return strings.Trim(strings.TrimSuffix(b.String(), " \n"), " \n")
}

func trimBlocks(blocks []Block) []Block {
	if len(blocks) == 0 {
		return []Block{}
	}
	return blocks
}
