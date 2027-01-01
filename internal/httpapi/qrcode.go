package httpapi

import (
	"net/http"

	qrcode "github.com/skip2/go-qrcode"
)

// normalizeQRSize 将二维码尺寸限制在 128-1024，默认 512。
func normalizeQRSize(size int) int {
	if size <= 0 {
		return 512
	}
	if size < 128 {
		return 128
	}
	if size > 1024 {
		return 1024
	}
	return size
}

// writeQRCodePNG 生成并写入二维码 PNG，统一链接与表单二维码响应风格。
func writeQRCodePNG(w http.ResponseWriter, content, filename string, size int) error {
	png, err := qrcode.Encode(content, qrcode.Medium, normalizeQRSize(size))
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Content-Disposition", "inline; filename=\""+filename+"\"")
	w.Header().Set("Cache-Control", "private, max-age=60")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(png)
	return nil
}
