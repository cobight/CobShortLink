//go:build ignore

// gen-favicon 生成 CobShortLink 的网站图标。
// 用法：go run scripts/gen-favicon.go [-preview path]
// 默认输出 web/public/favicon.ico，包含 16/32/48/64 四个尺寸的 32 位 BMP 帧。
package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"

	"golang.org/x/image/vector"
)

// 图标配色：与后台主色协调的蓝紫渐变。
var (
	bgStart = color.RGBA{R: 0x25, G: 0x63, B: 0xeb, A: 0xff}
	bgEnd   = color.RGBA{R: 0x4f, G: 0x46, B: 0xe5, A: 0xff}
	white   = color.RGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
)

// 图标尺寸列表（ICO 内按升序排列）。
var icoSizes = []int{16, 32, 48, 64}

func main() {
	out := flag.String("out", filepath.Join("web", "public", "favicon.ico"), "ICO 输出路径")
	preview := flag.String("preview", "", "可选 PNG 预览输出路径（256 像素）")
	flag.Parse()

	sizes := make([]int, len(icoSizes))
	copy(sizes, icoSizes)
	var frames [][]byte
	for _, s := range sizes {
		img := render(s)
		frames = append(frames, encodeDIB(img))
	}
	ico := encodeICO(sizes, frames)
	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
		fatal(err)
	}
	if err := os.WriteFile(*out, ico, 0o644); err != nil {
		fatal(err)
	}
	if *preview != "" {
		if err := os.MkdirAll(filepath.Dir(*preview), 0o755); err != nil {
			fatal(err)
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, render(256)); err != nil {
			fatal(err)
		}
		if err := os.WriteFile(*preview, buf.Bytes(), 0o644); err != nil {
			fatal(err)
		}
	}
}

// render 按给定尺寸绘制图标：圆角渐变背景 + 白色链环。
func render(size int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	scale := float32(size) / 64

	// 背景：先绘制圆角矩形遮罩，再叠加对角线性渐变。
	bgMask := vector.NewRasterizer(size, size)
	addRoundedRect(bgMask, 0, 0, 64, 64, 15, true, scale, 0)
	bgMask.ClosePath()
	bgMask.Draw(dst, dst.Bounds(), gradient(size), image.Point{})

	// 前景：两个相互扣合的胶囊形链环，整体倾斜形成链环识别感，
	// 使用相反方向的内轮廓挖空。
	const foregroundAngle = -40.0
	fgMask := vector.NewRasterizer(size, size)
	// 左链环。
	addRoundedRect(fgMask, 6, 18, 36, 46, 14, true, scale, foregroundAngle)
	addRoundedRect(fgMask, 12.5, 24.5, 29.5, 39.5, 7.5, false, scale, foregroundAngle)
	// 右链环。
	addRoundedRect(fgMask, 28, 18, 58, 46, 14, true, scale, foregroundAngle)
	addRoundedRect(fgMask, 34.5, 24.5, 51.5, 39.5, 7.5, false, scale, foregroundAngle)
	fgMask.ClosePath()
	fgMask.Draw(dst, dst.Bounds(), image.NewUniform(white), image.Point{})
	return dst
}

// gradient 生成左上到右下的蓝紫渐变图像。
func gradient(size int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			t := float64(x+y) / float64(2*(size-1))
			t = math.Max(0, math.Min(1, t))
			img.SetRGBA(x, y, color.RGBA{
				R: uint8(math.Round(float64(bgStart.R) + t*float64(int(bgEnd.R)-int(bgStart.R)))),
				G: uint8(math.Round(float64(bgStart.G) + t*float64(int(bgEnd.G)-int(bgStart.G)))),
				B: uint8(math.Round(float64(bgStart.B) + t*float64(int(bgEnd.B)-int(bgStart.B)))),
				A: 0xff,
			})
		}
	}
	return img
}

// addRoundedRect 向光栅化器追加圆角矩形路径。
// clockwise 为 true 时顺时针绘制，false 时逆时针绘制（用于内轮廓挖空）。
// 坐标以 64x64 画布为基准，按 scale 缩放；angleDeg 表示绕画布中心顺时针旋转角度。
func addRoundedRect(z *vector.Rasterizer, x0, y0, x1, y1, r float64, clockwise bool, scale float32, angleDeg float64) {
	rad := angleDeg * math.Pi / 180
	cos, sin := math.Cos(rad), math.Sin(rad)
	at := func(x, y float64) (float32, float32) {
		dx, dy := x-32, y-32
		rx := dx*cos - dy*sin + 32
		ry := dx*sin + dy*cos + 32
		return float32(rx) * scale, float32(ry) * scale
	}
	move := func(x, y float64) {
		px, py := at(x, y)
		z.MoveTo(px, py)
	}
	line := func(x, y float64) {
		px, py := at(x, y)
		z.LineTo(px, py)
	}
	quad := func(cx, cy, x, y float64) {
		pcx, pcy := at(cx, cy)
		px, py := at(x, y)
		z.QuadTo(pcx, pcy, px, py)
	}
	if clockwise {
		move(x0+r, y0)
		line(x1-r, y0)
		quad(x1, y0, x1, y0+r)
		line(x1, y1-r)
		quad(x1, y1, x1-r, y1)
		line(x0+r, y1)
		quad(x0, y1, x0, y1-r)
		line(x0, y0+r)
		quad(x0, y0, x0+r, y0)
		return
	}
	move(x0+r, y0)
	quad(x0, y0, x0, y0+r)
	line(x0, y1-r)
	quad(x0, y1, x0+r, y1)
	line(x1-r, y1)
	quad(x1, y1, x1, y1-r)
	line(x1, y0+r)
	quad(x1, y0, x1-r, y0)
	z.ClosePath()
}

// encodeDIB 将 RGBA 图像编码为 ICO 使用的 32 位 BMP 数据（含 AND 掩码）。
func encodeDIB(img *image.RGBA) []byte {
	w := img.Bounds().Dx()
	h := img.Bounds().Dy()
	var buf bytes.Buffer
	// BITMAPINFOHEADER：高度为实际高度的两倍（XOR 位图 + AND 掩码）。
	_ = binary.Write(&buf, binary.LittleEndian, uint32(40))
	_ = binary.Write(&buf, binary.LittleEndian, int32(w))
	_ = binary.Write(&buf, binary.LittleEndian, int32(h*2))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(32))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(w*h*4))
	_ = binary.Write(&buf, binary.LittleEndian, int32(0))
	_ = binary.Write(&buf, binary.LittleEndian, int32(0))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))
	// 像素数据：自下而上，每个像素按 BGRA 排列（非预乘 alpha）。
	for y := h - 1; y >= 0; y-- {
		for x := 0; x < w; x++ {
			c := img.RGBAAt(x, y)
			buf.Write([]byte{c.B, c.G, c.R, c.A})
		}
	}
	// AND 掩码：每行按 4 字节对齐，全 0 表示由 alpha 通道决定透明度。
	rowBytes := ((w + 31) / 32) * 4
	mask := make([]byte, rowBytes*h)
	buf.Write(mask)
	return buf.Bytes()
}

// encodeICO 按 ICO 文件格式打包多尺寸帧。
func encodeICO(sizes []int, frames [][]byte) []byte {
	var buf bytes.Buffer
	// ICONDIR：保留字段 0、类型 1（图标）、图像数量。
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(len(frames)))
	offset := uint32(6 + 16*len(frames))
	for i, frame := range frames {
		s := sizes[i]
		dim := byte(s)
		if s >= 256 {
			dim = 0
		}
		// ICONDIRENTRY：宽、高、颜色数、保留、平面数、位深、大小、偏移。
		buf.Write([]byte{dim, dim, 0, 0})
		_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
		_ = binary.Write(&buf, binary.LittleEndian, uint16(32))
		_ = binary.Write(&buf, binary.LittleEndian, uint32(len(frame)))
		_ = binary.Write(&buf, binary.LittleEndian, offset)
		offset += uint32(len(frame))
	}
	for _, frame := range frames {
		buf.Write(frame)
	}
	return buf.Bytes()
}

// fatal 输出错误并退出。
func fatal(err error) {
	_, _ = os.Stderr.WriteString("生成 favicon 失败: " + err.Error() + "\n")
	os.Exit(1)
}
