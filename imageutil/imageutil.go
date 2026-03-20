package imageutil

import (
	"image"
	"image/draw"
)

// ToRGBA converts any image.Image into a tightly packed RGBA image
// whose bounds start at (0, 0).
func ToRGBA(src image.Image) *image.RGBA {
	if src == nil {
		return nil
	}

	// Fast path: already zero-based RGBA with tight stride.
	rgba, ok := src.(*image.RGBA)
	if ok {
		b := rgba.Bounds()

		if b.Min.X == 0 && b.Min.Y == 0 && rgba.Stride == b.Dx()*4 {
			return rgba
		}
	}

	b := src.Bounds()

	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))

	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)

	return dst
}

// Rotate90CW rotates the image 90 degrees clockwise.
func Rotate90CW(src image.Image) *image.RGBA {
	s := ToRGBA(src)

	if s == nil {
		return nil
	}

	sw := s.Bounds().Dx()
	sh := s.Bounds().Dy()

	// Width/height are swapped.
	dst := image.NewRGBA(image.Rect(0, 0, sh, sw))

	// Mapping:
	// src(x, y) -> dst(sh-1-y, x)
	for y := 0; y < sh; y++ {
		srow := y * s.Stride

		for x := 0; x < sw; x++ {
			si := srow + x*4

			dx := sh - 1 - y
			dy := x
			di := dy*dst.Stride + dx*4

			copy(dst.Pix[di:di+4], s.Pix[si:si+4])
		}
	}

	return dst
}

// Rotate90CCW rotates the image 90 degrees counter-clockwise.
func Rotate90CCW(src image.Image) *image.RGBA {
	s := ToRGBA(src)

	if s == nil {
		return nil
	}

	sw := s.Bounds().Dx()
	sh := s.Bounds().Dy()

	dst := image.NewRGBA(image.Rect(0, 0, sh, sw))

	// Mapping:
	// src(x, y) -> dst(y, sw-1-x)
	for y := 0; y < sh; y++ {
		srow := y * s.Stride

		for x := 0; x < sw; x++ {
			si := srow + x*4

			dx := y
			dy := sw - 1 - x
			di := dy*dst.Stride + dx*4

			copy(dst.Pix[di:di+4], s.Pix[si:si+4])
		}
	}

	return dst
}

// Rotate180 rotates the image 180 degrees.
func Rotate180(src image.Image) *image.RGBA {
	s := ToRGBA(src)

	if s == nil {
		return nil
	}

	w := s.Bounds().Dx()
	h := s.Bounds().Dy()

	dst := image.NewRGBA(image.Rect(0, 0, w, h))

	// Mapping:
	// src(x, y) -> dst(w-1-x, h-1-y)
	for y := 0; y < h; y++ {
		srow := y * s.Stride
		for x := 0; x < w; x++ {
			si := srow + x*4

			dx := w - 1 - x
			dy := h - 1 - y
			di := dy*dst.Stride + dx*4

			copy(dst.Pix[di:di+4], s.Pix[si:si+4])
		}
	}

	return dst
}

// FlipHorizontal flips the image left-to-right.
func FlipHorizontal(src image.Image) *image.RGBA {
	s := ToRGBA(src)

	if s == nil {
		return nil
	}

	w := s.Bounds().Dx()
	h := s.Bounds().Dy()

	dst := image.NewRGBA(image.Rect(0, 0, w, h))

	// Mapping:
	// src(x, y) -> dst(w-1-x, y)
	for y := 0; y < h; y++ {
		srow := y * s.Stride
		drow := y * dst.Stride

		for x := 0; x < w; x++ {
			si := srow + x*4
			di := drow + (w-1-x)*4

			copy(dst.Pix[di:di+4], s.Pix[si:si+4])
		}
	}

	return dst
}

// FlipVertical flips the image top-to-bottom.
func FlipVertical(src image.Image) *image.RGBA {
	s := ToRGBA(src)

	if s == nil {
		return nil
	}

	w := s.Bounds().Dx()
	h := s.Bounds().Dy()

	dst := image.NewRGBA(image.Rect(0, 0, w, h))

	// Mapping:
	// src(x, y) -> dst(x, h-1-y)
	for y := 0; y < h; y++ {
		srow := y * s.Stride
		drow := (h - 1 - y) * dst.Stride

		for x := 0; x < w; x++ {
			si := srow + x*4
			di := drow + x*4

			copy(dst.Pix[di:di+4], s.Pix[si:si+4])
		}
	}

	return dst
}

// toGray は任意の画像をグレースケール画像に変換する。
// func ToGray(src image.Image) *image.Gray {
// 	b := src.Bounds()
// 	dst := image.NewGray(b)

// 	for y := b.Min.Y; y < b.Max.Y; y++ {
// 		for x := b.Min.X; x < b.Max.X; x++ {
// 			dst.Set(x, y, src.At(x, y))
// 		}
// 	}

//		return dst
//	}

// ToGray は任意の画像をグレースケール画像に変換する。
func ToGray(src image.Image) *image.Gray {
	if src == nil {
		return nil
	}

	rgba := ToRGBA(src)

	b := rgba.Bounds()

	dst := image.NewGray(image.Rect(0, 0, b.Dx(), b.Dy()))

	w := b.Dx()
	h := b.Dy()

	for y := 0; y < h; y++ {
		srow := y * rgba.Stride
		drow := y * dst.Stride

		for x := 0; x < w; x++ {
			si := srow + x*4

			r := rgba.Pix[si+0]
			g := rgba.Pix[si+1]
			bl := rgba.Pix[si+2]

			// image/color.GrayModel 相当の近似
			// y8 := uint8((299*uint16(r) + 587*uint16(g) + 114*uint16(bl) + 500) / 1000)
			y8 := (77*uint16(r) + 150*uint16(g) + 29*uint16(bl)) >> 8

			dst.Pix[drow+x] = uint8(y8)
		}
	}

	return dst
}

// Clone returns a deep copy of src as *image.RGBA.
func Clone(src image.Image) *image.RGBA {
	if src == nil {
		return nil
	}

	rgba := ToRGBA(src)

	b := rgba.Bounds()

	dst := image.NewRGBA(b)

	copy(dst.Pix, rgba.Pix)

	return dst
}
