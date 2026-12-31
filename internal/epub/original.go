package epub

import (
	"archive/zip"
	"errors"
	"fmt"
	stdhtml "html"
	"io"
	"net/url"
	"path"
	"strconv"
	"strings"

	"github.com/tdewolff/parse/v2"
	"github.com/tdewolff/parse/v2/css"
	"golang.org/x/net/html"
)

// Original 是仅供 sandbox iframe 使用的独立文档，不允许插入应用 DOM。
type Original struct {
	Title    string `json:"title"`
	Document string `json:"document"`
}

type bookPage struct {
	files                 map[string]*zip.File
	chapters              map[string]int
	current, base, assets string
	used                  map[string]bool
	budget                int
}

const maxStyleBytes = 2 << 20
const maxOriginalBytes = 16 << 20

func ReadOriginal(filename string, spine []Chapter, index int, assets string) (*Original, error) {
	if index < 0 || index >= len(spine) {
		return nil, errors.New("章节不存在")
	}
	zr, err := zip.OpenReader(filename)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	current := spine[index].Href
	p := &bookPage{files: entryMap(zr.File), chapters: make(map[string]int, len(spine)), current: current, base: path.Dir(current), assets: assets, used: map[string]bool{}, budget: maxStyleBytes}
	for i, c := range spine {
		p.chapters[c.Href] = i
	}
	f := p.files[current]
	if f == nil {
		return nil, errors.New("找不到原书章节")
	}
	if f.UncompressedSize64 > maxChapterSize {
		return nil, errors.New("单章超过 8 MiB")
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return p.render(markupReader(io.LimitReader(rc, maxChapterSize)))
}

func localPath(dir, raw string) string {
	raw = strings.TrimSpace(raw)
	if strings.Contains(raw, `\`) || strings.Contains(raw, ":") || strings.HasPrefix(raw, "//") {
		return ""
	}
	return resolveAsset(dir, raw)
}
func (p *bookPage) asset(dir, raw string) string {
	name := localPath(dir, raw)
	if name == "" {
		return ""
	}
	return p.assets + url.QueryEscape(name)
}

// CSS 使用词法分析，避免替换注释、字符串里的 url()，相对路径以样式表目录为基准。
func cssValue(v string) string {
	v = strings.TrimSpace(v)
	if i := strings.IndexByte(v, '('); i >= 0 && strings.EqualFold(v[:i], "url") {
		v = strings.TrimSpace(strings.TrimSuffix(v[i+1:], ")"))
	}
	if len(v) > 1 && (v[0] == '\'' || v[0] == '"') && v[0] == v[len(v)-1] {
		v = v[1 : len(v)-1]
	}
	return v
}
func (p *bookPage) sheet(dir, raw string) string {
	name := localPath(dir, raw)
	if name == "" || !strings.EqualFold(path.Ext(name), ".css") || p.used[name] || len(p.used) >= 32 {
		return ""
	}
	f := p.files[name]
	if f == nil || f.UncompressedSize64 > uint64(p.budget) {
		return ""
	}
	p.used[name] = true
	b, err := readEntry(f, int64(p.budget))
	if err != nil {
		return ""
	}
	p.budget -= len(b)
	return p.rewriteCSS(path.Dir(name), strings.TrimPrefix(string(b), "\uFEFF"), true)
}
func (p *bookPage) rewriteCSS(dir, s string, imports bool) string {
	var out strings.Builder
	lex := css.NewLexer(parse.NewInputString(s))
	for {
		tt, b := lex.Next()
		if tt == css.ErrorToken {
			break
		}
		if tt == css.AtKeywordToken && strings.EqualFold(string(b), "@import") {
			var src string
			var media strings.Builder
			for {
				t, x := lex.Next()
				if t == css.SemicolonToken || t == css.ErrorToken {
					break
				}
				if src == "" && (t == css.StringToken || t == css.URLToken) {
					src = cssValue(string(x))
				} else {
					media.Write(x)
				}
			}
			if imports && src != "" {
				part := p.sheet(dir, src)
				if m := strings.TrimSpace(media.String()); m != "" {
					part = "@media " + m + "{" + part + "}"
				}
				out.WriteString(part)
			}
		} else if tt == css.URLToken {
			raw := cssValue(string(b))
			if strings.HasPrefix(raw, "#") {
				out.Write(b)
			} else {
				ref := p.asset(dir, raw)
				if ref == "" {
					out.WriteString("none")
				} else {
					out.WriteString(`url("` + ref + `")`)
				}
			}
		} else if tt == css.BadURLToken {
			out.WriteString("none")
		} else {
			out.Write(b)
		}
		if out.Len() > maxStyleBytes*2 {
			return ""
		}
	}
	return out.String()
}

func names(list string) map[string]bool {
	set := map[string]bool{}
	for _, s := range strings.Fields(list) {
		set[s] = true
	}
	return set
}

var bookTags = names(`p div span article section header footer main aside address center h1 h2 h3 h4 h5 h6
  nav figure figcaption img a abbr acronym b bdi bdo big blockquote br cite code dd del dfn dl dt em
  hr i ins kbd li mark ol pre q ruby rt rp rb rtc s samp small strong sub sup time u ul var wbr
  table caption thead tbody tfoot tr td th colgroup col details summary strike tt font
  svg g image path rect circle ellipse polygon polyline line text tspan defs lineargradient radialgradient stop
  math mrow mi mn mo mfrac msqrt mroot msub msup msubsup mtext mtable mtr mtd mover munder`)
var bookAttrs = names(`id class lang xml:lang dir title name role epub:type aria-label aria-hidden
 alt width height colspan rowspan scope align valign start value reversed type open hidden
 border cellspacing cellpadding color face size bgcolor
 viewbox preserveaspectratio x y x1 y1 x2 y2 cx cy rx ry r d transform points opacity fill fill-rule
 stroke stroke-width stroke-linecap stroke-linejoin offset stop-color text-anchor font-size display`)
var voidTags = names("hr img br col wbr")
var removed = names("script noscript iframe object audio video canvas template textarea select button style title")

func attr(t html.Token, key string) string {
	for _, a := range t.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}
func quoted(name, v string) string { return " " + name + `="` + stdhtml.EscapeString(v) + `"` }
func (p *bookPage) attrs(t html.Token) string {
	var buf strings.Builder
	for _, a := range t.Attr {
		k, v := a.Key, a.Val
		if k == "style" {
			if len(v) > p.budget {
				continue
			}
			p.budget -= len(v)
			v = p.rewriteCSS(p.base, v, false)
		} else if !bookAttrs[k] {
			continue
		}
		if k == "viewbox" {
			k = "viewBox"
		}
		if k == "preserveaspectratio" {
			k = "preserveAspectRatio"
		}
		buf.WriteString(quoted(k, v))
	}
	if t.Data == "img" || t.Data == "image" {
		raw := firstNonEmpty(attr(t, "src"), attr(t, "href"), attr(t, "xlink:href"))
		ref := p.asset(p.base, raw)
		if ref != "" {
			if t.Data == "img" {
				buf.WriteString(quoted("src", ref) + ` loading="lazy" decoding="async"`)
			} else {
				buf.WriteString(quoted("href", ref))
			}
		}
	}
	if t.Data == "a" {
		raw := strings.TrimSpace(attr(t, "href"))
		if raw != "" && !strings.Contains(raw, ":") && !strings.HasPrefix(raw, "//") {
			name, frag := splitHref(p.base, raw)
			if strings.HasPrefix(raw, "#") {
				name = p.current
			}
			if n, ok := p.chapters[name]; ok {
				buf.WriteString(` href="#"` + quoted("data-chapter", strconv.Itoa(n)) + quoted("data-anchor", frag))
			}
		}
	}
	return buf.String()
}

const bookPolicy = `<head><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src 'self'; font-src 'self'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'; object-src 'none'"><meta name="referrer" content="no-referrer"><style>
:where(html){color:var(--paper-ink,#262522);background:var(--paper-bg,transparent);overflow-wrap:anywhere;line-height:1.75;font-size:var(--book-size,18px);font-family:var(--epub-user-font,serif)}
:where(body){margin:0}
:where(img,svg){height:auto}
:where(img){cursor:zoom-in}
:where(a[href]){color:inherit;text-decoration:underline;text-underline-offset:.2em}
:where(table){border-collapse:collapse}
:where(th,td){padding:.3em .55em}
:where(pre){white-space:pre-wrap}
:where(rt){font-size:.55em}
</style>`
const bookGuard = `<style>
html{box-sizing:border-box!important;overflow:auto!important;max-width:100%!important;scrollbar-width:none!important;scroll-behavior:auto!important;overscroll-behavior:none}
html::-webkit-scrollbar,body::-webkit-scrollbar{display:none!important;width:0!important;height:0!important}
body{scrollbar-width:none!important}
body{max-width:100%!important;box-sizing:border-box!important;overflow:visible!important}
img,svg,video,table{max-width:100%!important}
img{object-fit:contain}
html[data-paged]{width:100%!important;height:100%!important;overflow:hidden!important;max-height:100%!important}
html[data-paged] body{
 display:block!important;margin:0!important;padding:0!important;border:0!important;
 width:100%!important;height:100%!important;min-width:0!important;min-height:0!important;max-height:100%!important;
 column-width:auto!important;column-count:1!important;column-fill:auto!important;column-gap:0!important;
 overflow:hidden!important;scroll-behavior:auto!important;overflow-anchor:none;touch-action:pan-y pinch-zoom
}
html[data-paged] :where(h1,h2,h3,h4,h5,h6){break-after:avoid}
html[data-paged] :where(p,li){orphans:2;widows:2}
html[data-paged] :where(figure,tr,ruby){break-inside:avoid}
html[data-paged] :is(img,svg){max-height:var(--epub-page-height)!important;object-fit:contain}
html[data-paged] pre{white-space:pre-wrap;overflow-wrap:anywhere}
html[data-paged] table{overflow-wrap:anywhere}
html[data-night],html[data-night] body{background:var(--paper-bg)!important;color:var(--paper-ink)!important}
html[data-night] body :where(:not(svg,svg *)){color:var(--paper-ink)!important;background-color:transparent!important}
html[data-night] body a[href]{color:#dcae78!important}
*:not(details){animation:none!important;transition:none!important}
</style></head>`

func (p *bookPage) render(r io.Reader) (*Original, error) {
	z := html.NewTokenizer(r)
	var htmlAttrs, bodyAttrs, title, skip string
	var styles, body strings.Builder
	inHead := false
	for {
		kind := z.Next()
		if kind == html.ErrorToken {
			if err := z.Err(); err != nil && err != io.EOF {
				return nil, err
			}
			break
		}
		if body.Len() > maxOriginalBytes || styles.Len() > maxStyleBytes*2 {
			return nil, errors.New("章节排版过大，请切换简洁模式")
		}
		if kind == html.TextToken {
			if skip == "style" {
				raw := string(z.Text())
				if len(raw) <= p.budget {
					p.budget -= len(raw)
					styles.WriteString(p.rewriteCSS(p.base, raw, true) + "\n")
				}
			} else if skip == "title" && title == "" {
				title = cleanText(string(z.Text()))
			} else if !inHead && skip == "" {
				body.WriteString(stdhtml.EscapeString(string(z.Text())))
			}
			continue
		}
		if kind != html.StartTagToken && kind != html.SelfClosingTagToken && kind != html.EndTagToken {
			continue
		}
		t := z.Token()
		tag := t.Data
		if skip != "" {
			if tag == skip && kind == html.EndTagToken {
				skip = ""
			}
			continue
		}
		if kind == html.EndTagToken {
			if tag == "head" {
				inHead = false
			}
			if !inHead && bookTags[tag] && !voidTags[tag] {
				body.WriteString("</" + tag + ">")
			}
			continue
		}
		if removed[tag] {
			if kind == html.StartTagToken {
				skip = tag
			}
			continue
		}
		switch tag {
		case "html":
			htmlAttrs = p.attrs(t)
		case "head":
			inHead = true
		case "body":
			inHead = false
			bodyAttrs = p.attrs(t)
		case "link":
			if strings.Contains(strings.ToLower(attr(t, "rel")), "stylesheet") {
				css := p.sheet(p.base, attr(t, "href"))
				if media := attr(t, "media"); media != "" {
					css = "@media " + media + "{" + css + "}"
				}
				styles.WriteString(css + "\n")
			}
		default:
			if inHead || !bookTags[tag] {
				continue
			}
			body.WriteString("<" + tag + p.attrs(t) + ">")
			if kind == html.SelfClosingTagToken && !voidTags[tag] {
				body.WriteString("</" + tag + ">")
			}
		}
	}
	if strings.TrimSpace(body.String()) == "" {
		return nil, errors.New("本章没有可显示的原书内容")
	}
	var doc strings.Builder
	doc.Grow(body.Len() + styles.Len() + 2048)
	fmt.Fprintf(&doc, "<!doctype html><html%s>%s<style>", htmlAttrs, bookPolicy)
	// 样式不能闭合宿主 style 标签。HTML 文本和属性分别在写入时转义。
	doc.WriteString(strings.ReplaceAll(styles.String(), "<", `\3c `))
	doc.WriteString("</style>" + bookGuard + "<body" + bodyAttrs + ">")
	doc.WriteString(body.String())
	doc.WriteString("</body></html>")
	return &Original{Title: title, Document: doc.String()}, nil
}
