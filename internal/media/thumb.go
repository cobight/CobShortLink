package media

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"

	"golang.org/x/image/draw"
)

// makeThumb 将图片缩放到配置宽度，保持宽高比
// 且不放大。输出 JPEG，以获得可预期的小体积。
// 最长边同时受 maxThumbSide 限制，避免极端长条图生成超大缩略图。
func makeThumb(img image.Image, width, quality int) ([]byte, error) {
	const maxThumbSide = 2048
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("图片尺寸无效")
	}
	if width <= 0 {
		width = 480
	}
	scale := float64(width) / float64(w)
	if heightLimit := float64(maxThumbSide); float64(h)*scale > heightLimit {
		scale = heightLimit / float64(h)
	}
	if scale > 1 {
		scale = 1
	}
	dstW := int(float64(w) * scale)
	dstH := int(float64(h) * scale)
	if dstW < 1 {
		dstW = 1
	}
	if dstH < 1 {
		dstH = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Over, nil)
	if quality <= 0 || quality > 100 {
		quality = 85
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
