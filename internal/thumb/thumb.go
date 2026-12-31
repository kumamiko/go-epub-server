// Package thumb 从 EPUB 中提取封面并生成书架缩略图。
//
// 只做一件事：解出一张不超过 400×600 的 JPEG。原图不落盘，解码后的位图用完即弃。
package thumb

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif" // 注册 GIF 解码器
	"image/jpeg"
	_ "image/png" // 注册 PNG 解码器
	"math"
	"strings"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"go-epub/internal/epub"
)

const (
	// MaxWidth / MaxHeight 缩略图边界（等比缩放，不放大）。
	// 400×600 在 2x 屏的书架卡片上仍然清晰，单张 JPEG 约 30–60 KB。
	MaxWidth  = 400
	MaxHeight = 600
	// Quality JPEG 质量：封面缩略图 82 在体积与观感之间比较平衡
	Quality = 82

	// 原图像素上限：YCbCr 解码约 1.5 字节/像素，2500 万像素 ≈ 37MB，再大就放弃
	maxSourcePixels = 25 << 20

	// shrinkStep 每一级缩小的倍数。
	// 2 倍最细腻但中间图大（3000px 的图要留一张 12MB 的 RGBA），3 倍质量几乎无差、
	// 中间图只有 5MB，实测峰值 RSS 从 70MB 降到 53MB、耗时从 124ms 降到 51ms。
	shrinkStep = 3
)

// ErrUnsupported 表示封面格式无法处理（目前是 SVG）
var ErrUnsupported = errors.New("不支持的封面格式")

// FromEPUB 提取封面并生成缩略图，返回 JPEG 字节。
func FromEPUB(filePath string) ([]byte, error) {
	raw, mime, err := epub.ReadCover(filePath)
	if err != nil {
		return nil, err
	}
	if strings.Contains(strings.ToLower(mime), "svg") || strings.HasPrefix(strings.ToLower(strings.TrimSpace(string(raw[:min(len(raw), 120)]))), "<?xml") {
		return nil, ErrUnsupported
	}

	// 先读尺寸头，超大图直接放弃，不解码成位图
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("无法识别封面图片: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, errors.New("封面尺寸异常")
	}
	if cfg.Width*cfg.Height > maxSourcePixels {
		return nil, fmt.Errorf("封面过大: %dx%d", cfg.Width, cfg.Height)
	}

	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("解码封面失败: %w", err)
	}

	dst := fit(src)

	var buf bytes.Buffer
	buf.Grow(64 << 10)
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: Quality}); err != nil {
		return nil, fmt.Errorf("编码缩略图失败: %w", err)
	}
	return buf.Bytes(), nil
}

// fit 等比缩放到 MaxWidth×MaxHeight 以内；比边界小的图保持原样。
//
// 缩小时逐级递减再精修：从 3000px 一步采到 200px，CatmullRom 要遍历全部源像素
// （实测 350ms、峰值 108MB），逐级 ApproxBiLinear 只要 1/7 的时间，内存也只有一半。
func fit(src image.Image) image.Image {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 {
		return src
	}
	scale := math.Min(float64(MaxWidth)/float64(sw), float64(MaxHeight)/float64(sh))
	if scale >= 1 {
		if _, ok := src.(*image.YCbCr); ok && sw <= sh {
			return src
		}
		dst := image.NewRGBA(image.Rect(0, 0, sw, sh))
		draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src)
		draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Over)
		return padToPortrait(dst)
	}
	dw := max(1, int(math.Round(float64(sw)*scale)))
	dh := max(1, int(math.Round(float64(sh)*scale)))

	cur := src
	for i := 0; i < 8; i++ {
		cb := cur.Bounds()
		cw, ch := cb.Dx(), cb.Dy()
		if cw <= dw*2 && ch <= dh*2 {
			break
		}
		step := image.NewRGBA(image.Rect(0, 0, max(dw, cw/shrinkStep), max(dh, ch/shrinkStep)))
		draw.ApproxBiLinear.Scale(step, step.Bounds(), cur, cb, draw.Src, nil)
		cur = step
	}

	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	// 先铺白底：PNG 的透明区域直接转 JPEG 会变成黑色
	draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src)
	draw.CatmullRom.Scale(dst, dst.Bounds(), cur, cur.Bounds(), draw.Over, nil)
	return padToPortrait(dst)
}

// padToPortrait 把横版封面补成 2:3 竖版画布。
// 书架卡片是竖版、按 object-cover 裁切，横图直接放进去两边会被切掉大半；
// 补边用封面自身的平均色，比白边更不打断视觉。
func padToPortrait(img *image.RGBA) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= h {
		return img
	}
	canvas := image.NewRGBA(image.Rect(0, 0, w, w*3/2))
	draw.Draw(canvas, canvas.Bounds(), &image.Uniform{C: dominantColor(img)}, image.Point{}, draw.Src)
	top := (canvas.Bounds().Dy() - h) / 2
	draw.Draw(canvas, image.Rect(0, top, w, top+h), img, b.Min, draw.Src)
	return canvas
}

// dominantColor 取平均色，用来给补边填底色
func dominantColor(img *image.RGBA) color.RGBA {
	b := img.Bounds()
	step := max(1, b.Dx()/40)
	var r, g, bl, n uint64
	for y := b.Min.Y; y < b.Max.Y; y += step {
		for x := b.Min.X; x < b.Max.X; x += step {
			c := img.RGBAAt(x, y)
			r += uint64(c.R)
			g += uint64(c.G)
			bl += uint64(c.B)
			n++
		}
	}
	if n == 0 {
		return color.RGBA{R: 255, G: 255, B: 255, A: 255}
	}
	return color.RGBA{R: uint8(r / n), G: uint8(g / n), B: uint8(bl / n), A: 255}
}
