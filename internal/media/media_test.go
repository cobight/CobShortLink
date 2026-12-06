package media

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/cobight/CobShortLink/internal/model"
)

func pngBytes(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 8, 6))
	for x := 0; x < 8; x++ {
		for y := 0; y < 6; y++ {
			img.Set(x, y, color.RGBA{R: 10, G: 20, B: 30, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestInspect(t *testing.T) {
	format, cfg, err := Inspect(pngBytes(t))
	if err != nil {
		t.Fatal(err)
	}
	if format != "png" || cfg.Width != 8 || cfg.Height != 6 {
		t.Fatalf("format=%s %dx%d", format, cfg.Width, cfg.Height)
	}
	if _, _, err := Inspect([]byte("<svg xmlns=\"http://www.w3.org/2000/svg\"></svg>")); err == nil {
		t.Fatal("SVG must be rejected")
	}
	if _, _, err := Inspect([]byte("not an image")); err == nil {
		t.Fatal("text must be rejected")
	}
}

// TestInspectRejectsExtremeDimension 验证极端长条图会被拒绝，
// 避免缩略图生成时按原始高度分配超大内存。
func TestInspectRejectsExtremeDimension(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1, maxDimension+1))
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Inspect(buf.Bytes()); err == nil {
		t.Fatal("单边超限的图片必须被拒绝")
	}
}

func TestMakeThumb(t *testing.T) {
	img, err := decode(pngBytes(t))
	if err != nil {
		t.Fatal(err)
	}
	out, err := makeThumb(img, 4, 80)
	if err != nil {
		t.Fatal(err)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(out))
	if err != nil || format != "jpeg" {
		t.Fatalf("thumb decode: %v %s", err, format)
	}
	if cfg.Width != 4 || cfg.Height != 3 {
		t.Fatalf("thumb size %dx%d", cfg.Width, cfg.Height)
	}
}

// TestMakeThumbTall 验证极端长条图的缩略图高度受上限约束。
func TestMakeThumbTall(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 10, 5000))
	out, err := makeThumb(img, 480, 80)
	if err != nil {
		t.Fatal(err)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Height > 2048 || cfg.Width > 480 {
		t.Fatalf("缩略图尺寸超限: %dx%d", cfg.Width, cfg.Height)
	}
}

func TestOpenRejectsTraversal(t *testing.T) {
	root := t.TempDir()
	svc := &Service{Root: root}
	outside := root + "-outside"
	if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(outside)
	if _, err := svc.Open(&model.Media{RelPath: "../" + filepath.Base(outside)}, false); err == nil {
		t.Fatal("path traversal outside media root must be rejected")
	}
	if _, err := svc.Open(&model.Media{RelPath: "ok.txt"}, false); err == nil {
		t.Fatal("missing file must fail")
	}
}

func TestReadAllLimit(t *testing.T) {
	if _, err := readAllLimit(bytes.NewReader(make([]byte, 11)), 10); err == nil {
		t.Fatal("over limit must fail")
	}
	data, err := readAllLimit(bytes.NewReader(make([]byte, 10)), 10)
	if err != nil || len(data) != 10 {
		t.Fatalf("len=%d err=%v", len(data), err)
	}
}

func TestUploadLimiter(t *testing.T) {
	now := time.Now()
	lim := newUploadLimiter(2)
	lim.now = func() time.Time { return now }
	if !lim.allow(1) || !lim.allow(1) {
		t.Fatal("前两次应允许")
	}
	if lim.allow(1) {
		t.Fatal("超过每小时上限应拒绝")
	}
	lim.refund(1)
	if !lim.allow(1) {
		t.Fatal("失败归还后应恢复配额")
	}
	now = now.Add(61 * time.Minute)
	if !lim.allow(1) {
		t.Fatal("窗口过期后应恢复配额")
	}
	if !newUploadLimiter(0).allow(1) {
		t.Fatal("0 表示不限")
	}
}

func TestMediaURLSignature(t *testing.T) {
	svc := &Service{signingKey: []byte("0123456789abcdef"), urlTTL: time.Hour}
	m := &model.Media{PublicID: "AbC123"}
	svc.Decorate(m)

	u, err := url.Parse(m.PreviewURL)
	if err != nil {
		t.Fatal(err)
	}
	exp, err := strconv.ParseInt(u.Query().Get("exp"), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	sig := u.Query().Get("sig")
	if !svc.VerifyMediaURL("AbC123", false, exp, sig) {
		t.Fatal("合法签名应通过")
	}
	if svc.VerifyMediaURL("Other", false, exp, sig) {
		t.Fatal("篡改 publicID 应失败")
	}
	if svc.VerifyMediaURL("AbC123", true, exp, sig) {
		t.Fatal("缩略图与原图签名不应混用")
	}
	if svc.VerifyMediaURL("AbC123", false, exp+1, sig) {
		t.Fatal("篡改过期时间应失败")
	}

	thumb, _ := url.Parse(m.ThumbURL)
	thumbExp, _ := strconv.ParseInt(thumb.Query().Get("exp"), 10, 64)
	if !svc.VerifyMediaURL("AbC123", true, thumbExp, thumb.Query().Get("sig")) {
		t.Fatal("缩略图合法签名应通过")
	}

	expired := time.Now().Add(-time.Minute).Unix()
	if svc.VerifyMediaURL("AbC123", false, expired, svc.signature("AbC123", false, expired)) {
		t.Fatal("过期签名应被拒绝")
	}
}
