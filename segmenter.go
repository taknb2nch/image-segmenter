package segmenter

import (
	"fmt"
	"image"
	"image/draw"
	"io"
	"math"

	"github.com/taknb2nch/image-segmenter/imageutil"
)

// ------------------------------------------------------------
// Types
// ------------------------------------------------------------

// ContentMode represents the primary content type of the image.
type ContentMode int

const (
	ContentModeText ContentMode = iota
	ContentModeTable
)

// TextDirection represents the reading direction of text in the image.
type TextDirection int

const (
	DirectionHorizontal TextDirection = iota
	DirectionVertical
)

// CutFailurePolicy defines how to handle cases where a suitable cut position cannot be found.
type CutFailurePolicy int

const (
	CutFailStop CutFailurePolicy = iota
	CutFailClampLower
	CutFailClampUpper
	CutFailIdeal
)

// TableEdgeSource specifies which row score source is used to detect table edges.
type TableEdgeSource int

const (
	TableEdgeRaw TableEdgeSource = iota
	TableEdgeSmoothed
)

// candidateScore の重みパラメータ。
//
// candidateScore は「低いほど良い」スコアで、
// 分割候補の y を次の観点から評価する:
//
//  1. 候補位置の帯自体が白いこと（centerScore）
//  2. 前後より中央が低い「谷」になっていること（valleyDepth）
//  3. idealY に近いこと（ただし補助的）
//  4. idealY より後ろ側に寄りすぎないこと
//  5. 局所最小になっていること
//  6. 谷幅が十分あること（1行だけ白いノイズを避ける）
//
// 重みは経験則ベースで、centerScore を主役、
// 距離はタイブレーク程度になるように小さめにしている。
const (
	// 谷の深さをどれだけ強く評価するか
	valleyDepthWeight = 0.8

	// idealY からの距離ペナルティ（pxあたり）
	// 主評価ではなく補助なので小さめ
	distanceWeight = 0.05

	// idealY より後ろ側の候補に追加で与えるペナルティ
	// 少し前側で切ることを優先するため
	afterIdealExtraWeight = 0.03

	// 局所最小でない候補に与える固定ペナルティ
	notLocalMinimumPenalty = 50.0

	// 谷幅が狭すぎる候補に与える固定ペナルティ
	narrowValleyPenalty = 80.0
)

// Segment represents a rectangular region extracted from the source image.
type Segment struct {
	Rect image.Rectangle
}

// ------------------------------------------------------------
// Configuration
// ------------------------------------------------------------

// SegmenterConfig defines parameters that control how ImageSegmenter splits an image.
type SegmenterConfig struct {
	TextDirection TextDirection

	// idealY の前後どこまで分割位置を探索するか。
	SplitSearchRange int

	// 余白判定を帯状に見る高さ。
	BandHeight int

	// 行スコア平滑化のウィンドウサイズ。
	SmoothWindow int

	// 左右端のノイズを避けるため、中央領域のみ評価する。
	LeftMarginRatio  float64
	RightMarginRatio float64

	// 輝度がこの値未満なら「暗い」とみなす。
	DarkThreshold uint8

	// 極端に短いセグメントを防ぐための最小高さ。
	MinSegmentHeight int

	// 分割候補として扱う谷の最小幅（px）。
	MinValleyWidth int

	// 表の横罫線検出用パラメータ。
	TableLineMinRunRatio  float64
	TableLineMinDarkRatio float64
	TableLineThickness    int
	TableCutOffset        int

	// 表境界を優先して分割するモード。
	PreferTableBoundary bool

	// 適切な分割位置が見つからない場合の処理方法。
	CutFailurePolicy CutFailurePolicy

	// 表境界検出に使用するスコアの種類。
	TableEdgeSource TableEdgeSource

	// 表境界として扱う最小エッジ強度。
	TableEdgeMinStrength float64
}

// DefaultSegmenterConfig returns a recommended configuration for the given content mode.
func DefaultSegmenterConfig(mode ContentMode) SegmenterConfig {
	p := SegmenterConfig{
		TextDirection:    DirectionHorizontal,
		SplitSearchRange: 120,
		BandHeight:       20,
		SmoothWindow:     9,
		LeftMarginRatio:  0.10,
		RightMarginRatio: 0.10,
		DarkThreshold:    235,
		MinSegmentHeight: 600,
		MinValleyWidth:   5,

		TableLineMinRunRatio:  0.60,
		TableLineMinDarkRatio: 0.70,
		TableLineThickness:    3,
		TableCutOffset:        3,

		PreferTableBoundary: false,

		CutFailurePolicy:     CutFailStop,
		TableEdgeSource:      TableEdgeSmoothed,
		TableEdgeMinStrength: 10,
	}

	switch mode {
	case ContentModeText:
		// 文字メイン
		p.SplitSearchRange = 140
		p.BandHeight = 24
		p.TableLineMinRunRatio = 0.80
		p.TableLineMinDarkRatio = 0.85
		p.TableLineThickness = 3
		p.TableCutOffset = 3
		p.PreferTableBoundary = false
		p.TableEdgeMinStrength = 14

	case ContentModeTable:
		// 表メイン
		p.SplitSearchRange = 80
		p.BandHeight = 16
		p.TableLineMinRunRatio = 0.50
		p.TableLineMinDarkRatio = 0.45
		p.TableLineThickness = 2
		p.TableCutOffset = 2
		p.PreferTableBoundary = true
		p.TableEdgeMinStrength = 8
	}

	return p
}

// Option modifies SegmenterConfig during construction.
type Option func(*SegmenterConfig)

// WithContentMode
func WithContentMode(mode ContentMode) Option {
	return func(cfg *SegmenterConfig) {
		*cfg = DefaultSegmenterConfig(mode)
	}
}

// ------------------------------------------------------------
// ImageSegmenter
// ------------------------------------------------------------

// ImageSegmenter splits an image into multiple segments based on layout heuristics.
type ImageSegmenter struct {
	cfg SegmenterConfig
}

// NewImageSegmenter creates a new ImageSegmenter with the given options.
func NewImageSegmenter(opts ...Option) *ImageSegmenter {
	cfg := DefaultSegmenterConfig(ContentModeText)

	for _, opt := range opts {
		opt(&cfg)
	}

	return &ImageSegmenter{
		cfg: cfg,
	}
}

// NewImageSegmenterWithConfig creates a new ImageSegmenter with the given configuration.
func NewImageSegmenterWithConfig(cfg SegmenterConfig) *ImageSegmenter {
	return &ImageSegmenter{
		cfg: cfg,
	}
}

// ------------------------------------------------------------
// Public API
// ------------------------------------------------------------

// // Segment analyzes the image and returns rectangular regions representing detected segments.
// func (s *ImageSegmenter) Segment(img image.Image, maxHeight int) []*Segment {
// 	gray := imageutil.ToGray(img)

// 	cuts := s.findSplitPositions(gray, maxHeight)
// 	segments := s.buildSegments(img, cuts)

// 	return segments
// }

// Segment analyzes the image and returns rectangular regions representing detected segments.
func (s *ImageSegmenter) Segment(img image.Image, maxHeight int) []*Segment {
	return s.SegmentN(img, maxHeight, -1)
}

// SegmentN segments img producing at most n segments.
// If n is negative, it keeps splitting until no further split is needed.
func (s *ImageSegmenter) SegmentN(img image.Image, maxHeight int, n int) []*Segment {
	if img == nil {
		return nil
	}
	if maxHeight <= 0 {
		return nil
	}

	gray := imageutil.ToGray(img)

	cuts := s.findSplitPositions(gray, maxHeight, n)

	return s.buildSegments(img, cuts)
}

// SegmentFromReader decodes an image from r and returns detected segments.
//
// The supported formats depend on the registered image decoders.
// To decode PNG images, import image/png.
// To decode JPEG images, import image/jpeg.
func (s *ImageSegmenter) SegmentFromReader(r io.Reader, maxHeight int) ([]*Segment, error) {
	return s.SegmentNFromReader(r, maxHeight, -1)
}

// SegmentNFromReader decodes an image from r and returns detected segments,
// producing at most n segments.
//
// The supported formats depend on the registered image decoders.
// To decode PNG images, import image/png.
// To decode JPEG images, import image/jpeg.
func (s *ImageSegmenter) SegmentNFromReader(r io.Reader, maxHeight int, n int) ([]*Segment, error) {
	img, _, err := image.Decode(r)
	if err != nil {
		return nil, fmt.Errorf("decode image: %w", err)
	}

	return s.SegmentN(img, maxHeight, n), nil
}

// SegmentRects segments the image and returns the bounding rectangles of each segment.
func (s *ImageSegmenter) SegmentRects(img image.Image, maxHeight int) []image.Rectangle {
	return s.SegmentNRects(img, maxHeight, -1)
}

// SegmentNRects segments the image and returns the bounding rectangles of each
// segment, producing at most n segments.
func (s *ImageSegmenter) SegmentNRects(img image.Image, maxHeight int, n int) []image.Rectangle {
	segs := s.Segment(img, maxHeight)

	rects := make([]image.Rectangle, len(segs))

	for i, seg := range segs {
		rects[i] = seg.Rect
	}

	return rects
}

// // Split segments the image and returns each segment as a cropped image.
// func (s *ImageSegmenter) Split(img image.Image, maxHeight int) []image.Image {
// 	segs := s.Segment(img, maxHeight)

// 	out := make([]image.Image, 0, len(segs))

// 	for _, seg := range segs {
// 		out = append(out, cropImage(img, seg.Rect))
// 	}

// 	return out
// }

// Split splits img into cropped images.
func (s *ImageSegmenter) Split(img image.Image, maxHeight int) []image.Image {
	return s.SplitN(img, maxHeight, -1)
}

// SplitN splits img into cropped images producing at most n segments.
// If n is negative, it keeps splitting until no further split is needed.
func (s *ImageSegmenter) SplitN(img image.Image, maxHeight int, n int) []image.Image {
	segs := s.SegmentN(img, maxHeight, n)

	out := make([]image.Image, 0, len(segs))

	for _, seg := range segs {
		out = append(out, cropImage(img, seg.Rect))
	}

	return out
}

// SplitFromReader decodes an image from r and returns cropped segment images.
//
// The supported formats depend on the registered image decoders.
// To decode PNG images, import image/png.
// To decode JPEG images, import image/jpeg.
func (s *ImageSegmenter) SplitFromReader(r io.Reader, maxHeight int) ([]image.Image, error) {
	return s.SplitNFromReader(r, maxHeight, -1)
}

// SplitNFromReader decodes an image from r and returns cropped segment images,
// producing at most n segments.
//
// The supported formats depend on the registered image decoders.
// To decode PNG images, import image/png.
// To decode JPEG images, import image/jpeg.
func (s *ImageSegmenter) SplitNFromReader(r io.Reader, maxHeight int, n int) ([]image.Image, error) {
	img, _, err := image.Decode(r)
	if err != nil {
		return nil, fmt.Errorf("decode image: %w", err)
	}

	return s.SplitN(img, maxHeight, n), nil
}

// ------------------------------------------------------------
// Core segmentation algorithm
// ------------------------------------------------------------

// FindSplitPositions は画像全体の分割位置を順番に決める。
func (s *ImageSegmenter) findSplitPositions(img *image.Gray, maxHeight int, maxSegs int) []int {
	if maxSegs == 1 {
		return nil
	}

	bounds := img.Bounds()
	height := bounds.Dy()

	rowScores := s.computeRowScores(img)
	smoothedScores := s.smoothScores(rowScores, s.cfg.SmoothWindow)
	smoothedPrefixSums := prefixSums(smoothedScores)

	var diff []float64

	if s.cfg.PreferTableBoundary {
		switch s.cfg.TableEdgeSource {
		case TableEdgeRaw:
			diff = s.diffScores(rowScores)
		case TableEdgeSmoothed:
			diff = s.diffScores(smoothedScores)
		}
	}

	var cuts []int
	startY := 0

	for {
		if maxSegs > 0 && len(cuts) >= maxSegs-1 {
			break
		}

		remaining := height - startY

		if remaining <= maxHeight {
			break
		}

		idealY := startY + maxHeight

		var cutY int

		if s.cfg.PreferTableBoundary {
			if tableCutY, ok := s.findTableBoundaryCut(img, diff, startY, idealY, height); ok {
				cutY = tableCutY
			} else {
				cutY = s.findBestCutAroundAdvanced(smoothedScores, smoothedPrefixSums, startY, idealY, height)
			}
		} else {
			cutY = s.findBestCutAroundAdvanced(smoothedScores, smoothedPrefixSums, startY, idealY, height)
		}

		if cutY < 0 {
			break
		}

		// 安全対策
		if cutY <= startY {
			cutY = min(startY+maxHeight, height)
		}

		// 念のため hard limit を守る
		if cutY > idealY {
			cutY = idealY
		}

		cuts = append(cuts, cutY)

		startY = cutY
	}

	return cuts
}

// // findBestCutAroundAdvanced は idealY 付近を探索し、余白スコアなどを用いて最も適した分割位置を決定する。
// func (s *ImageSegmenter) findBestCutAroundAdvanced(smoothedScores []float64, smoothedPrefixSums []float64, startY int, idealY int, totalHeight int) int {
// 	lower := startY + s.cfg.MinSegmentHeight
// 	upper := totalHeight - s.cfg.MinSegmentHeight

// 	searchMin := max(startY+s.cfg.MinSegmentHeight, idealY-s.cfg.SplitSearchRange)
// 	searchMax := min(totalHeight-s.cfg.MinSegmentHeight, idealY+s.cfg.SplitSearchRange)

// 	if searchMin >= searchMax {
// 		switch s.cfg.CutFailurePolicy {

// 		case CutFailStop:
// 			return -1

// 		case CutFailClampLower:
// 			return lower

// 		case CutFailClampUpper:
// 			return upper

// 		case CutFailIdeal:
// 			return idealY

// 		default:
// 			return -1
// 		}
// 	}

// 	bestY := idealY
// 	bestScore := math.MaxFloat64

// 	for y := searchMin; y <= searchMax; y++ {
// 		score := s.candidateScore(smoothedScores, smoothedPrefixSums, y, idealY)

// 		if score < bestScore {
// 			bestScore = score
// 			bestY = y
// 		}
// 	}

//		return bestY
//	}
//
// findBestCutAroundAdvanced は idealY 付近を探索し、余白スコアなどを用いて最も適した分割位置を決定する。
func (s *ImageSegmenter) findBestCutAroundAdvanced(smoothedScores []float64, smoothedPrefixSums []float64, startY int, idealY int, totalHeight int) int {
	lower := startY + s.cfg.MinSegmentHeight
	upper := min(idealY, totalHeight)

	searchMin := max(startY+s.cfg.MinSegmentHeight, idealY-s.cfg.SplitSearchRange)
	searchMax := upper

	if searchMin >= searchMax {
		switch s.cfg.CutFailurePolicy {
		case CutFailStop:
			return -1

		case CutFailClampLower:
			return lower

		case CutFailClampUpper:
			return upper

		case CutFailIdeal:
			return upper

		default:
			return -1
		}
	}

	bestY := idealY
	bestScore := math.MaxFloat64

	for y := searchMin; y <= searchMax; y++ {
		score := s.candidateScore(smoothedScores, smoothedPrefixSums, y, idealY)

		if score < bestScore {
			bestScore = score
			bestY = y
		}
	}

	return bestY
}

// findTableBoundaryCut は idealY 近傍で表の横罫線らしい位置を探す。
// 見つかれば、その少し下を cutY として返す。
// func (s *ImageSegmenter) findTableBoundaryCut(img *image.Gray, diff []float64, startY int, idealY int, totalHeight int) (int, bool) {
// 	searchMin := max(startY+s.cfg.MinSegmentHeight, idealY-s.cfg.SplitSearchRange)
// 	searchMax := min(totalHeight-s.cfg.MinSegmentHeight, idealY+s.cfg.SplitSearchRange)

// 	if searchMin >= searchMax {
// 		return 0, false
// 	}

// 	b := img.Bounds()
// 	w := b.Dx()

// 	x0 := int(float64(w) * s.cfg.LeftMarginRatio)
// 	x1 := int(float64(w) * (1.0 - s.cfg.RightMarginRatio))

// 	if x0 < 0 {
// 		x0 = 0
// 	}

// 	if x1 > w {
// 		x1 = w
// 	}

// 	if x1 <= x0 {
// 		x0 = 0
// 		x1 = w
// 	}

// 	bestY := -1
// 	bestScore := math.MaxFloat64

// 	for y := searchMin; y <= searchMax; y++ {
// 		lineScore, ok := s.horizontalLineScore(img, x0, x1, y)
// 		if !ok {
// 			continue
// 		}

// 		edgeStrength := 0.0

// 		if y >= 0 && y < len(diff) {
// 			edgeStrength = math.Abs(diff[y])
// 		}

// 		// edgeStrength が弱すぎる候補は落とす
// 		if edgeStrength < s.cfg.TableEdgeMinStrength {
// 			continue
// 		}

// 		distancePenalty := math.Abs(float64(y-idealY)) * 0.05

// 		// edge が強いほど良い候補にしたいので減点
// 		totalScore := lineScore + distancePenalty - edgeStrength*0.3

// 		if totalScore < bestScore {
// 			bestScore = totalScore
// 			bestY = y
// 		}
// 	}

// 	if bestY < 0 {
// 		return 0, false
// 	}

// 	cutY := bestY + s.cfg.TableCutOffset

// 	if cutY <= startY+s.cfg.MinSegmentHeight {
// 		return 0, false
// 	}

// 	if totalHeight-cutY < s.cfg.MinSegmentHeight {
// 		return 0, false
// 	}

//		return cutY, true
//	}
func (s *ImageSegmenter) findTableBoundaryCut(img *image.Gray, diff []float64, startY int, idealY int, totalHeight int) (int, bool) {
	upper := min(idealY, totalHeight)

	searchMin := max(startY+s.cfg.MinSegmentHeight, idealY-s.cfg.SplitSearchRange)
	searchMax := upper

	if searchMin >= searchMax {
		return 0, false
	}

	b := img.Bounds()
	w := b.Dx()

	x0 := int(float64(w) * s.cfg.LeftMarginRatio)
	x1 := int(float64(w) * (1.0 - s.cfg.RightMarginRatio))

	if x0 < 0 {
		x0 = 0
	}

	if x1 > w {
		x1 = w
	}

	if x1 <= x0 {
		x0 = 0
		x1 = w
	}

	bestY := -1
	bestScore := math.MaxFloat64

	for y := searchMin; y <= searchMax; y++ {
		lineScore, ok := s.horizontalLineScore(img, x0, x1, y)
		if !ok {
			continue
		}

		edgeStrength := 0.0

		if y >= 0 && y < len(diff) {
			edgeStrength = math.Abs(diff[y])
		}

		// edgeStrength が弱すぎる候補は落とす
		if edgeStrength < s.cfg.TableEdgeMinStrength {
			continue
		}

		distancePenalty := math.Abs(float64(y-idealY)) * 0.05

		// edge が強いほど良い候補にしたいので減点
		totalScore := lineScore + distancePenalty - edgeStrength*0.3

		if totalScore < bestScore {
			bestScore = totalScore
			bestY = y
		}
	}

	if bestY < 0 {
		return 0, false
	}

	cutY := min(bestY+s.cfg.TableCutOffset, upper)

	if cutY <= startY {
		return 0, false
	}

	return cutY, true
}

// candidateScore は分割候補 y の評価関数。
// スコアが低いほど良い cut 位置とみなす。
func (s *ImageSegmenter) candidateScore(smoothedScores []float64, smoothedPrefixSums []float64, y int, idealY int) float64 {
	gap := max(4, s.cfg.BandHeight)

	centerScore := s.bandScore(smoothedPrefixSums, y, s.cfg.BandHeight)
	valleyDepth := s.valleyDepthScore(smoothedPrefixSums, y, s.cfg.BandHeight, gap)

	// candidateScore は「低いほど良い」。
	//
	// 基本方針:
	//   1. 候補位置の帯自体が白いことを最重視する
	//   2. 前後より中央が低い「谷」になっている候補を優先する
	//   3. idealY から遠すぎる候補は避ける
	//   4. 局所最小でない候補や、谷幅が狭すぎる候補には固定ペナルティを与える
	//
	// 重みは経験則ベースで、centerScore を主役、distance は補助的な制約として扱う。
	// そのため distance penalty は小さめ、局所最小/谷幅不足ペナルティは強めにしている。

	// 候補帯が白いほど良い。
	score := centerScore

	// 前後より中央が低い深い谷を優先する。
	// centerScore のみだと単発の白行を拾いやすいため、谷の深さも強めに効かせる。
	score -= valleyDepth * valleyDepthWeight

	// idealY に近い候補をやや優先する。
	// これは主評価ではなく、同程度の候補間のタイブレーク寄り。
	score += math.Abs(float64(y-idealY)) * distanceWeight

	// 少し前側の cut を優先する。
	// 後ろ寄りにずれすぎると次 segment 側を圧迫しやすいため。
	if y > idealY {
		score += float64(y-idealY) * afterIdealExtraWeight
	}

	// 近傍の中で谷底になっていない候補は避けたいので、強めの固定ペナルティを与える。
	if !s.isLocalMinimum(smoothedScores, y, max(3, s.cfg.BandHeight/2)) {
		score += notLocalMinimumPenalty
	}

	// 谷幅が狭すぎる候補は、1行だけ白いノイズであることが多いため避ける。
	if s.cfg.MinValleyWidth > 0 {
		width := s.valleyWidth(smoothedPrefixSums, y, s.cfg.BandHeight)

		if width < s.cfg.MinValleyWidth {
			score += narrowValleyPenalty
		}
	}

	return score
}

// TrimBottomRect returns the rectangle that trims trailing empty space from the bottom of the image.
func (s *ImageSegmenter) TrimBottomRect(img image.Image) image.Rectangle {
	gray := imageutil.ToGray(img)
	rowScores := s.computeRowScores(gray)
	smoothedScores := s.smoothScores(rowScores, s.cfg.SmoothWindow)

	const blankThreshold = 2.0
	const minContentRun = 3
	const bottomPadding = 4

	lastContentY := len(smoothedScores) - 1
	contentRun := 0

	for y := len(smoothedScores) - 1; y >= 0; y-- {
		if smoothedScores[y] > blankThreshold {
			contentRun++

			if contentRun >= minContentRun {
				lastContentY = y + minContentRun - 1

				break
			}
		} else {
			contentRun = 0
		}
	}

	lastContentY += bottomPadding

	if lastContentY >= len(smoothedScores) {
		lastContentY = len(smoothedScores) - 1
	}

	b := img.Bounds()

	return image.Rect(
		b.Min.X,
		b.Min.Y,
		b.Max.X,
		b.Min.Y+lastContentY+1,
	)
}

// TrimBottom removes trailing empty space from the bottom of the image and returns the cropped image.
func (s *ImageSegmenter) TrimBottom(img image.Image) image.Image {
	rect := s.TrimBottomRect(img)

	return cropImage(img, rect)
}

// ------------------------------------------------------------
// Score computation
// ------------------------------------------------------------

// ComputeRowScores は各行の「暗い画素数」を数える。
// 値が小さいほど余白に近い。
func (s *ImageSegmenter) computeRowScores(img *image.Gray) []float64 {
	b := img.Bounds()
	w := b.Dx()
	h := b.Dy()

	x0 := int(float64(w) * s.cfg.LeftMarginRatio)
	x1 := int(float64(w) * (1.0 - s.cfg.RightMarginRatio))

	if x0 < 0 {
		x0 = 0
	}

	if x1 > w {
		x1 = w
	}

	if x1 <= x0 {
		x0 = 0
		x1 = w
	}

	scores := make([]float64, h)
	rowWidth := x1 - x0

	for y := 0; y < h; y++ {
		rowStart := y*img.Stride + x0
		row := img.Pix[rowStart : rowStart+rowWidth]

		var count float64

		for _, lum := range row {
			if lum < s.cfg.DarkThreshold {
				count++
			}
		}

		scores[y] = count
	}

	return scores
}

// smoothScores は移動平均で平滑化する。
func (s *ImageSegmenter) smoothScores(scores []float64, window int) []float64 {
	if window <= 1 {
		out := make([]float64, len(scores))

		copy(out, scores)

		return out
	}

	out := make([]float64, len(scores))
	half := window / 2

	for i := range scores {
		var sum float64
		var n int

		for j := i - half; j <= i+half; j++ {
			if j >= 0 && j < len(scores) {
				sum += scores[j]

				n++
			}
		}

		out[i] = sum / float64(n)
	}

	return out
}

// bandScore は centerY 周辺の帯の平均スコアを返す。
// 小さいほど余白。
func (s *ImageSegmenter) bandScore(prefixSums []float64, centerY int, bandHeight int) float64 {
	if bandHeight <= 1 {
		from := centerY
		to := centerY + 1

		if from < 0 || from >= len(prefixSums)-1 {
			return math.MaxFloat64
		}

		return rangeSum(prefixSums, from, to)
	}

	half := bandHeight / 2

	from := centerY - half
	to := centerY + half + 1

	if from < 0 {
		from = 0
	}

	if to > len(prefixSums)-1 {
		to = len(prefixSums) - 1
	}

	n := to - from

	if n <= 0 {
		return math.MaxFloat64
	}

	sum := rangeSum(prefixSums, from, to)

	return sum / float64(n)
}

// valleyDepthScore は指定位置の帯が上下の帯よりどれだけ暗画素が少ないか（谷の深さ）を評価する。
func (s *ImageSegmenter) valleyDepthScore(prefixSums []float64, centerY int, bandHeight int, gap int) float64 {
	center := s.bandScore(prefixSums, centerY, bandHeight)
	upper := s.bandScore(prefixSums, centerY-gap, bandHeight)
	lower := s.bandScore(prefixSums, centerY+gap, bandHeight)

	depth := (upper - center) + (lower - center)

	if depth < 0 {
		return 0
	}

	return depth
}

// horizontalLineScore は centerY 付近が横罫線らしいかを判定する。
// ok=true なら横罫線候補。
// score は小さいほど良い。
func (s *ImageSegmenter) horizontalLineScore(img *image.Gray, x0 int, x1 int, centerY int) (score float64, ok bool) {
	bounds := img.Bounds()
	h := bounds.Dy()

	if centerY < 0 || centerY >= h {
		return 0, false
	}

	thickness := max(1, s.cfg.TableLineThickness)
	half := thickness / 2

	totalDarkPixels := 0
	totalPixels := 0
	bestRun := 0
	validRows := 0
	longRunRows := 0

	runThreshold := int(float64(x1-x0) * s.cfg.TableLineMinRunRatio)

	rowWidth := x1 - x0

	if rowWidth <= 0 {
		return 0, false
	}

	for yy := centerY - half; yy <= centerY+half; yy++ {
		if yy < 0 || yy >= h {
			continue
		}

		rowStart := yy*img.Stride + x0
		row := img.Pix[rowStart : rowStart+rowWidth]

		rowDark := 0
		currentRun := 0
		rowBestRun := 0

		for _, lum := range row {
			isDark := lum < s.cfg.DarkThreshold

			totalPixels++

			if isDark {
				rowDark++
				currentRun++
				if currentRun > rowBestRun {
					rowBestRun = currentRun
				}
			} else {
				currentRun = 0
			}
		}

		totalDarkPixels += rowDark

		if rowBestRun > bestRun {
			bestRun = rowBestRun
		}

		if rowBestRun >= runThreshold {
			longRunRows++
		}

		validRows++
	}

	if validRows == 0 || totalPixels == 0 {
		return 0, false
	}

	darkRatio := float64(totalDarkPixels) / float64(totalPixels)
	runRatio := float64(bestRun) / float64(x1-x0)
	longRunRowRatio := float64(longRunRows) / float64(validRows)

	if runRatio < s.cfg.TableLineMinRunRatio {
		return 0, false
	}

	if darkRatio < s.cfg.TableLineMinDarkRatio {
		return 0, false
	}

	if longRunRowRatio < 0.5 {
		return 0, false
	}

	score = (1.0-runRatio)*700.0 + (1.0-darkRatio)*300.0 + (1.0-longRunRowRatio)*400.0

	return score, true
}

// isLocalMinimum は idx が指定範囲 window 内で局所的に最小値かどうかを判定する。
func (s *ImageSegmenter) isLocalMinimum(scores []float64, idx int, window int) bool {
	if idx < 0 || idx >= len(scores) {
		return false
	}

	if window < 1 {
		window = 1
	}

	from := max(0, idx-window)
	to := min(len(scores)-1, idx+window)

	v := scores[idx]

	for i := from; i <= to; i++ {
		if i == idx {
			continue
		}

		if scores[i] < v {
			return false
		}
	}

	return true
}

// isLocalMinimum は idx が指定範囲 window 内で局所的に最小値かどうかを判定する。
func (s *ImageSegmenter) diffScores(scores []float64) []float64 {
	if len(scores) < 2 {
		return nil
	}

	diff := make([]float64, len(scores))

	for i := 1; i < len(scores); i++ {
		diff[i] = scores[i] - scores[i-1]
	}

	return diff
}

// valleyWidth は centerY 周辺の余白の谷がどれくらいの幅で続いているかを推定する。
func (s *ImageSegmenter) valleyWidth(prefixSums []float64, centerY int, bandHeight int) int {
	center := s.bandScore(prefixSums, centerY, bandHeight)

	threshold := center * 1.2

	if threshold < center+3 {
		threshold = center + 3
	}

	dataLen := len(prefixSums) - 1

	left := centerY

	for left-1 >= 0 {
		if s.bandScore(prefixSums, left-1, bandHeight) > threshold {
			break
		}

		left--
	}

	right := centerY

	for right+1 < dataLen {
		if s.bandScore(prefixSums, right+1, bandHeight) > threshold {
			break
		}

		right++
	}

	return right - left + 1
}

// ------------------------------------------------------------
// Segment construction
// ------------------------------------------------------------

// buildSegments は分割位置 cuts をもとに画像を矩形セグメントの配列に変換する。
func (s *ImageSegmenter) buildSegments(img image.Image, cuts []int) []*Segment {
	b := img.Bounds()
	h := b.Dy()

	segments := make([]*Segment, 0, 10)
	prev := 0

	for _, c := range cuts {
		segments = append(segments, &Segment{
			Rect: image.Rect(
				b.Min.X,
				b.Min.Y+prev,
				b.Max.X,
				b.Min.Y+c,
			),
		})

		prev = c
	}

	if prev < h {
		segments = append(segments, &Segment{
			Rect: image.Rect(
				b.Min.X,
				b.Min.Y+prev,
				b.Max.X,
				b.Max.Y,
			),
		})
	}

	return segments
}

// func (s *ImageSegmenter) mapSegmentsFromRotated(origBounds image.Rectangle, rotatedSegments []*Segment) []*Segment {
// 	out := make([]*Segment, 0, len(rotatedSegments))

// 	for _, seg := range rotatedSegments {
// 		r := seg.Rect

// 		out = append(out, &Segment{
// 			Rect: image.Rect(
// 				r.Min.Y,
// 				origBounds.Min.Y,
// 				r.Max.Y,
// 				origBounds.Max.Y,
// 			),
// 		})
// 	}

// 	return out
// }

// ------------------------------------------------------------
// Image utilities
// ------------------------------------------------------------

// cropImage は指定された矩形領域を新しい画像として切り出す。
func cropImage(src image.Image, rect image.Rectangle) image.Image {
	dst := image.NewRGBA(image.Rect(0, 0, rect.Dx(), rect.Dy()))

	draw.Draw(dst, dst.Bounds(), src, rect.Min, draw.Src)

	return dst
}

// ------------------------------------------------------------
// Math helpers
// ------------------------------------------------------------

// prefixSums は配列の累積和（prefix sum）を計算する。
func prefixSums(values []float64) []float64 {
	ps := make([]float64, len(values)+1)

	for i, v := range values {
		ps[i+1] = ps[i] + v
	}

	return ps
}

// rangeSum は prefix sum 配列を用いて指定範囲の合計値を高速に求める。
func rangeSum(prefixSums []float64, from int, to int) float64 {
	if from < 0 {
		from = 0
	}

	if to > len(prefixSums)-1 {
		to = len(prefixSums) - 1
	}

	if from >= to {
		return 0
	}

	return prefixSums[to] - prefixSums[from]
}
