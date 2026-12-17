package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/png"
)

var imageBlack = color.Black

// 클립보드의 DIB(BITMAPINFOHEADER + 픽셀)를 PNG로
func dibToPNG(b []byte) ([]byte, error) {
	if len(b) < 40 {
		return nil, errors.New("그림 데이터가 짧습니다")
	}
	le := binary.LittleEndian
	hs := int(le.Uint32(b))
	w := int(int32(le.Uint32(b[4:])))
	h := int(int32(le.Uint32(b[8:])))
	bpp := int(le.Uint16(b[14:]))
	comp := le.Uint32(b[16:])
	used := int(le.Uint32(b[32:]))
	topDown := h < 0
	if topDown {
		h = -h
	}
	if w <= 0 || h <= 0 || w > 30000 || h > 30000 || (bpp != 24 && bpp != 32) {
		return nil, errors.New("지원하지 않는 그림 형식입니다")
	}
	off := hs
	if comp == 3 && hs == 40 {
		off += 12
	}
	if bpp <= 8 {
		if used == 0 {
			used = 1 << bpp
		}
		off += used * 4
	}
	stride := ((w*bpp + 31) / 32) * 4
	if off+stride*h > len(b) {
		return nil, errors.New("그림 데이터가 잘렸습니다")
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	anyAlpha := false
	if bpp == 32 {
		for i := off + 3; i < off+stride*h; i += 4 {
			if b[i] != 0 {
				anyAlpha = true
				break
			}
		}
	}
	for y := 0; y < h; y++ {
		sy := y
		if !topDown {
			sy = h - 1 - y
		}
		row := b[off+sy*stride:]
		for x := 0; x < w; x++ {
			var c color.NRGBA
			if bpp == 24 {
				c = color.NRGBA{row[x*3+2], row[x*3+1], row[x*3], 255}
			} else {
				a := uint8(255)
				if anyAlpha {
					a = row[x*4+3]
				}
				c = color.NRGBA{row[x*4+2], row[x*4+1], row[x*4], a}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	var out bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
