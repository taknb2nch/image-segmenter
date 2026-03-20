package main

import (
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"

	segmenter "github.com/taknb2nch/image-segmenter"
)

func main() {
	inputPath := "long.png"

	img, err := loadImage(inputPath)
	if err != nil {
		panic(err)
	}

	// 文字メインか表メインかを呼び出し側で選ぶ
	cfg := segmenter.DefaultSegmenterConfig(segmenter.ContentModeText)

	// ここは実際には PDF の1ページに入る最大高さ（元画像座標系）を入れる
	cfg.MinSegmentHeight = 100

	is := segmenter.NewImageSegmenterWithConfig(cfg)

	parts := is.SplitN(img, 200, 2)

	for i, part := range parts {
		out := fmt.Sprintf("split_%02d.png", i+1)

		err := savePNG(out, part)
		if err != nil {
			panic(err)
		}

		fmt.Println("saved:", out)
	}
}

func loadImage(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}

	defer f.Close()

	ext := strings.ToLower(filepath.Ext(path))

	switch ext {
	case ".png":
		return png.Decode(f)
	case ".jpg", ".jpeg":
		return jpeg.Decode(f)
	default:
		if _, err := f.Seek(0, 0); err != nil {
			return nil, err
		}

		img, _, err := image.Decode(f)

		return img, err
	}
}

func savePNG(path string, img image.Image) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}

	defer f.Close()

	return png.Encode(f, img)
}
