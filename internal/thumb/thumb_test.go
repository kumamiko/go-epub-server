package thumb

import (
	"archive/zip"
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"go-epub/internal/epub"
)

const testContainer = `<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`

// makeCover 生成一张纯色 JPEG 封面
func makeCover(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x % 255), G: uint8(y % 255), B: 120, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func buildEPUB(t *testing.T, files map[string][]byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "cover.epub")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	// mimetype 必须是第一个且不压缩，这里顺序按调用方给的 map 不可控，单独先写
	w, err := zw.CreateHeader(&zip.FileHeader{Name: "mimetype", Method: zip.Store})
	if err != nil {
		t.Fatal(err)
	}
	w.Write([]byte("application/epub+zip"))
	for name, data := range files {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if err != nil {
			t.Fatal(err)
		}
		w.Write(data)
	}
	zw.Close()
	f.Close()
	return path
}

func opf3(coverHref string) []byte {
	return []byte(`<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>封面测试</dc:title></metadata>
  <manifest>
    <item id="c1" href="c1.xhtml" media-type="application/xhtml+xml"/>
    <item id="cover" href="` + coverHref + `" media-type="image/jpeg" properties="cover-image"/>
  </manifest>
  <spine><itemref idref="c1"/></spine>
</package>`)
}

func opf2(coverHref string) []byte {
	return []byte(`<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="2.0">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>封面测试</dc:title>
  <meta name="cover" content="mycover"/></metadata>
  <manifest>
    <item id="c1" href="c1.xhtml" media-type="application/xhtml+xml"/>
    <item id="mycover" href="` + coverHref + `" media-type="image/jpeg"/>
  </manifest>
  <spine><itemref idref="c1"/></spine>
</package>`)
}

func TestFromEPUB3Cover(t *testing.T) {
	cover := makeCover(t, 1200, 1800)
	p := buildEPUB(t, map[string][]byte{
		"META-INF/container.xml": []byte(testContainer),
		"OEBPS/content.opf":      opf3("Images/cover.jpg"),
		"OEBPS/c1.xhtml":         []byte(`<html><body><p>正文</p></body></html>`),
		"OEBPS/Images/cover.jpg": cover,
	})

	out, err := FromEPUB(p)
	if err != nil {
		t.Fatalf("生成缩略图失败: %v", err)
	}
	img, _, err := image.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("缩略图不是合法图片: %v", err)
	}
	if w, h := img.Bounds().Dx(), img.Bounds().Dy(); w != MaxWidth || h != MaxHeight {
		t.Fatalf("2:3 封面应缩放到 %dx%d，实际 %dx%d", MaxWidth, MaxHeight, w, h)
	}
}

func TestFromEPUB2Cover(t *testing.T) {
	p := buildEPUB(t, map[string][]byte{
		"META-INF/container.xml": []byte(testContainer),
		"OEBPS/content.opf":      opf2("Images/landscape.png"),
		"OEBPS/c1.xhtml":         []byte(`<html><body><p>正文</p></body></html>`),
		"OEBPS/Images/landscape.png": func() []byte {
			// 横版 PNG：应被补成 2:3 竖版，宽度顶满 200
			img := image.NewRGBA(image.Rect(0, 0, 1600, 1000))
			for y := 0; y < 1000; y += 4 {
				for x := 0; x < 1600; x += 4 {
					img.Set(x, y, color.RGBA{R: 40, G: 70, B: 110, A: 255})
				}
			}
			var buf bytes.Buffer
			png.Encode(&buf, img)
			return buf.Bytes()
		}(),
	})

	out, err := FromEPUB(p)
	if err != nil {
		t.Fatalf("生成缩略图失败: %v", err)
	}
	img, _, err := image.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if w, h := img.Bounds().Dx(), img.Bounds().Dy(); w != MaxWidth || h != MaxHeight {
		t.Fatalf("横版封面应补成 %dx%d，实际 %dx%d", MaxWidth, MaxHeight, w, h)
	}
}

func TestNoCover(t *testing.T) {
	p := buildEPUB(t, map[string][]byte{
		"META-INF/container.xml": []byte(testContainer),
		"OEBPS/content.opf": []byte(`<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>没有封面</dc:title></metadata>
  <manifest><item id="c1" href="c1.xhtml" media-type="application/xhtml+xml"/></manifest>
  <spine><itemref idref="c1"/></spine>
</package>`),
		"OEBPS/c1.xhtml": []byte(`<html><body><p>正文</p></body></html>`),
	})

	if _, err := FromEPUB(p); !errors.Is(err, epub.ErrNoCover) {
		t.Fatalf("应返回 ErrNoCover，实际: %v", err)
	}
}

// 小于边界的小图不放大
func TestNoUpscale(t *testing.T) {
	p := buildEPUB(t, map[string][]byte{
		"META-INF/container.xml": []byte(testContainer),
		"OEBPS/content.opf":      opf3("Images/small.jpg"),
		"OEBPS/c1.xhtml":         []byte(`<html><body><p>正文</p></body></html>`),
		"OEBPS/Images/small.jpg": makeCover(t, 120, 180),
	})
	out, err := FromEPUB(p)
	if err != nil {
		t.Fatal(err)
	}
	img, _, err := image.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if w, h := img.Bounds().Dx(), img.Bounds().Dy(); w != 120 || h != 180 {
		t.Fatalf("小图不应放大，实际 %dx%d", w, h)
	}
}
