# ImageSegmenter

ImageSegmenter is a Go library that splits an image into readable segments based on layout heuristics.

It is designed for long document images such as:

- scanned pages
- manga/comic pages
- screenshots of articles
- table-heavy documents

The library detects natural split positions using whitespace analysis and optional table boundary detection.

---

## Features

- Automatic image segmentation based on whitespace valleys
- Optional table border detection
- Supports horizontal (top to bottom) and vertical (right to left) text layouts
- Reading-order aware segmentation
- Configurable segmentation heuristics

---

## Installation
```
go get github.com/taknb2nch/image-segmenter
```

---

## Example

```go
cfg := DefaultSegmenterConfig(ContentModeText)

segmenter := NewImageSegmenterWithConfig(cfg)

imgs := segmenter.Split(image)

for _, img := range imgs {
    save(img)
}
```

---

## License

This project is licensed under the MIT License - see the [LICENSE](LICENSE) file for details.
