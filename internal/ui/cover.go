package ui

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"strings"
	"sync"

	"golang.org/x/image/draw"
)

type coverCache struct {
	mu    sync.Mutex
	items map[uint32]image.Image
	order []uint32
	cap   int
}

func newCoverCache(capacity int) *coverCache {
	if capacity <= 0 {
		capacity = 8
	}
	return &coverCache{items: map[uint32]image.Image{}, cap: capacity}
}

func (c *coverCache) Get(id uint32) (image.Image, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	img, ok := c.items[id]
	return img, ok
}

func (c *coverCache) Put(id uint32, img image.Image) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.items[id]; !exists {
		c.order = append(c.order, id)
	}
	c.items[id] = img
	for len(c.order) > c.cap {
		oldest := c.order[0]
		c.order = c.order[1:]
		delete(c.items, oldest)
	}
}

func decodeCover(data []byte) (image.Image, error) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return img, nil
}

// coverFitCells 按图片宽高比计算在 maxW×maxH 单元格画布内的最大贴合尺寸，
// 使封面填满可用区域而不是居中留白。
func coverFitCells(img image.Image, maxW, maxH int) (int, int) {
	if img == nil || maxW < 1 || maxH < 1 {
		return 0, 0
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return 0, 0
	}
	cellsH := int(float64(maxW)*float64(h)/float64(w)/2 + 0.5)
	if cellsH > maxH {
		cellsH = maxH
		cellsW := int(float64(maxH)*2*float64(w)/float64(h) + 0.5)
		if cellsW < maxW {
			maxW = cellsW
		}
	}
	if cellsH < 1 {
		cellsH = 1
	}
	if maxW < 1 {
		maxW = 1
	}
	return maxW, cellsH
}

// renderThumb 在保持宽高比的前提下渲染缩略图，并居中到固定画布，
// 避免正方形封面被横向拉伸，在低像素密度下产生明显的马赛克色块。
func renderThumb(img image.Image, maxW, maxH int) []string {
	if img == nil || maxW < 1 || maxH < 1 {
		return nil
	}
	w, h := coverFitCells(img, maxW, maxH)
	if w < 1 || h < 1 {
		return nil
	}
	rendered := renderHalfBlocks(img, w, h)
	padX := maxW - w
	left := padX / 2
	right := padX - left
	padY := maxH - h
	top := padY / 2
	out := make([]string, 0, maxH)
	for i := 0; i < top; i++ {
		out = append(out, strings.Repeat(" ", maxW))
	}
	for _, line := range rendered {
		out = append(out, strings.Repeat(" ", left)+line+strings.Repeat(" ", right))
	}
	for len(out) < maxH {
		out = append(out, strings.Repeat(" ", maxW))
	}
	return out
}

func renderHalfBlocks(img image.Image, cellsW, cellsH int) []string {
	if img == nil || cellsW <= 0 || cellsH <= 0 {
		return nil
	}
	bounds := img.Bounds()
	srcW, srcH := bounds.Dx(), bounds.Dy()
	if srcW == 0 || srcH == 0 {
		return nil
	}
	targetW := cellsW
	targetH := cellsH * 2
	scaleW := float64(targetW) / float64(srcW)
	scaleH := float64(targetH) / float64(srcH)
	scale := scaleW
	if scaleH < scale {
		scale = scaleH
	}
	dw := int(float64(srcW) * scale)
	dh := int(float64(srcH) * scale)
	if dw < 1 {
		dw = 1
	}
	if dh < 1 {
		dh = 1
	}
	canvas := image.NewRGBA(image.Rect(0, 0, targetW, targetH))
	offsetX := (targetW - dw) / 2
	offsetY := (targetH - dh) / 2
	draw.CatmullRom.Scale(canvas, image.Rect(offsetX, offsetY, offsetX+dw, offsetY+dh), img, bounds, draw.Over, nil)

	lines := make([]string, 0, cellsH)
	for row := 0; row < cellsH; row++ {
		var b strings.Builder
		top := canvas.PixOffset(0, row*2)
		bot := canvas.PixOffset(0, row*2+1)
		for x := 0; x < targetW; x++ {
			tr, tg, tb, ta := canvas.Pix[top], canvas.Pix[top+1], canvas.Pix[top+2], canvas.Pix[top+3]
			br, bg, bb, ba := canvas.Pix[bot], canvas.Pix[bot+1], canvas.Pix[bot+2], canvas.Pix[bot+3]
			top += 4
			bot += 4
			if ta < 8 && ba < 8 {
				b.WriteByte(' ')
				continue
			}
			if ta < 8 {
				b.WriteString(fmt.Sprintf("\x1b[38;2;%d;%d;%dm▄", br, bg, bb))
				continue
			}
			if ba < 8 {
				b.WriteString(fmt.Sprintf("\x1b[38;2;%d;%d;%dm▀", tr, tg, tb))
				continue
			}
			b.WriteString(fmt.Sprintf("\x1b[38;2;%d;%d;%dm\x1b[48;2;%d;%d;%dm▀", tr, tg, tb, br, bg, bb))
		}
		b.WriteString("\x1b[0m")
		lines = append(lines, b.String())
	}
	return lines
}
