package epub

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
)

// ErrNoCover 表示 EPUB 里没有可用的封面图
var ErrNoCover = errors.New("没有封面图")

// 封面原图上限，防御超大扫描件
const maxCoverSize = 16 << 20

// ReadCover 读取封面图的原始字节与 media-type。
// 查找顺序：EPUB3 properties="cover-image" → EPUB2 <meta name="cover"> → 名称含 cover 的图片。
func ReadCover(filePath string) ([]byte, string, error) {
	zr, err := zip.OpenReader(filePath)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %v", ErrNotEPUB, err)
	}
	defer zr.Close()

	entries := entryMap(zr.File)
	href, mime, err := coverPath(entries)
	if err != nil {
		return nil, "", err
	}
	f := entries[href]
	if f == nil {
		return nil, "", ErrNoCover
	}
	if f.UncompressedSize64 > maxCoverSize {
		return nil, "", fmt.Errorf("封面图过大（%d KB）", f.UncompressedSize64>>10)
	}
	rc, err := f.Open()
	if err != nil {
		return nil, "", err
	}
	defer rc.Close()

	data, err := io.ReadAll(io.LimitReader(rc, maxCoverSize))
	if err != nil {
		return nil, "", err
	}
	return data, mime, nil
}

// coverPath 在压缩包内定位封面图
func coverPath(entries map[string]*zip.File) (string, string, error) {
	opfPath, err := findOPF(entries)
	if err != nil {
		return "", "", err
	}
	raw, err := readEntry(entries[opfPath], maxOPFSize)
	if err != nil {
		return "", "", err
	}
	pkg, err := decodeOPF(raw)
	if err != nil {
		return "", "", err
	}
	baseDir := path.Dir(opfPath)

	// 路径必须真的存在于压缩包里，否则继续找下一个候选
	pick := func(it opfItem) (string, string, bool) {
		p := resolveAsset(baseDir, it.Href)
		if p == "" {
			return "", "", false
		}
		if _, ok := entries[p]; !ok {
			return "", "", false
		}
		return p, it.MediaType, true
	}

	// EPUB3：manifest 上用 properties="cover-image" 标记
	for _, it := range pkg.Manifest.Items {
		if strings.Contains(strings.ToLower(it.Properties), "cover-image") {
			if p, mt, ok := pick(it); ok {
				return p, mt, nil
			}
		}
	}

	// EPUB2：<meta name="cover" content="item-id"/>
	for _, m := range pkg.Meta.Metas {
		if !strings.EqualFold(strings.TrimSpace(m.Name), "cover") {
			continue
		}
		id := strings.TrimSpace(m.Content)
		for _, it := range pkg.Manifest.Items {
			if it.ID == id {
				if p, mt, ok := pick(it); ok {
					return p, mt, nil
				}
			}
		}
	}

	// 兜底：id 或文件名里带 cover 的图片
	for _, it := range pkg.Manifest.Items {
		if !strings.HasPrefix(strings.ToLower(it.MediaType), "image/") {
			continue
		}
		if strings.Contains(strings.ToLower(it.ID+" "+it.Href), "cover") {
			if p, mt, ok := pick(it); ok {
				return p, mt, nil
			}
		}
	}

	return "", "", ErrNoCover
}
