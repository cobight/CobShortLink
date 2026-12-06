package media

import (
	"bytes"
	"fmt"
	"image"
	"io"

	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"

	_ "golang.org/x/image/webp"
)

const (
	maxPixels = 50_000_000
	// maxDimension 限制单边尺寸，避免 1x50000000 这类极端长条图
	// 在生成缩略图时占满内存。
	maxDimension = 12_000
)

// Inspect 校验图片字节并返回尺寸。拒绝 SVG，因为
// 同源提供时它可能携带脚本。
func Inspect(data []byte) (format string, cfg image.Config, err error) {
	cfg, format, err = image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return "", image.Config{}, fmt.Errorf("无法识别的图片格式")
	}
	switch format {
	case "png", "jpeg", "gif", "webp":
	default:
		return "", image.Config{}, fmt.Errorf("仅支持 PNG/JPEG/GIF/WebP 图片")
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return "", image.Config{}, fmt.Errorf("图片尺寸无效")
	}
	if cfg.Width > maxDimension || cfg.Height > maxDimension {
		return "", image.Config{}, fmt.Errorf("图片单边尺寸超过上限")
	}
	if int64(cfg.Width)*int64(cfg.Height) > maxPixels {
		return "", image.Config{}, fmt.Errorf("图片像素数超过上限")
	}
	return format, cfg, nil
}

func decode(data []byte) (image.Image, error) {
	img, _, err := image.Decode(bytes.NewReader(data))
	return img, err
}

func readAllLimit(r io.Reader, max int64) ([]byte, error) {
	lr := io.LimitReader(r, max+1)
	data, err := io.ReadAll(lr)
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > max {
		return nil, fmt.Errorf("图片超过大小上限")
	}
	return data, nil
}
