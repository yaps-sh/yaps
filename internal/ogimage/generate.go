package ogimage

import (
	"bytes"
	_ "embed"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/chroma/v3/lexers"
	"github.com/dustin/go-humanize"
	"github.com/yaps-sh/yaps/internal/codestyle"
	"github.com/yaps-sh/yaps/internal/paste"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// The "window card" design: the paste sits in an editor-style card with its
// filename, language, line numbers and syntax colors, above a footer with the
// site name and stats. Link previews (Discord, Slack) shrink the
// 1200x630 image to roughly a third of its size, so every size here is chosen
// to stay legible at that scale.

var (
	//go:embed assets/GeistMono-Regular.ttf
	monoRegularTTF []byte
	//go:embed assets/GeistMono-Medium.ttf
	monoMediumTTF []byte
	//go:embed assets/Geist-Medium.ttf
	sansMediumTTF []byte
)

const (
	imgWidth  = 1200
	imgHeight = 630

	pageMarginX = 56
	cardTop     = 44
	cardBottom  = 514
	cardRadius  = 14
	cardPadX    = 30
	titleBarH   = 64

	codeSize       = 27
	codeLineHeight = 40
	codeTopPad     = 20
	gutterGap      = 24
	tabWidth       = 4
	// maxPreviewBytes bounds how much of a paste is tokenised. The card shows
	// at most ~400 characters, so this is plenty and keeps a huge one-line
	// paste from being highlighted in full.
	maxPreviewBytes = 4096
	maxLangW        = 320

	footerBaseline = 565
	siteNameGap    = 32
)

// The dark theme of web/static/app.css.
var (
	colBg      = rgb(0x121314)
	colCard    = rgb(0x1e2022)
	colLine    = rgb(0x2f3235)
	colFg      = rgb(0xe6e6e6)
	colFgMuted = rgb(0x94979c)
	colLineNum = rgb(0x6c6f74)
)

var (
	cardRect = image.Rect(pageMarginX, cardTop, imgWidth-pageMarginX, cardBottom)

	monoRegular = mustParseFont("Geist Mono Regular", monoRegularTTF)
	monoMedium  = mustParseFont("Geist Mono Medium", monoMediumTTF)
	sansMedium  = mustParseFont("Geist Medium", sansMediumTTF)
)

func mustParseFont(name string, ttf []byte) *opentype.Font {
	f, err := opentype.Parse(ttf)
	if err != nil {
		panic(fmt.Sprintf("ogimage: parse %s: %v", name, err))
	}
	return f
}

func newFace(f *opentype.Font, size float64) (font.Face, error) {
	return opentype.NewFace(
		f, &opentype.FaceOptions{
			Size:    size,
			DPI:     72,
			Hinting: font.HintingFull,
		},
	)
}

type faces struct {
	code, title, brand, facts font.Face
}

func loadFaces() (*faces, error) {
	var (
		fs  faces
		err error
	)
	for _, f := range []struct {
		dst  *font.Face
		font *opentype.Font
		size float64
	}{
		{&fs.code, monoRegular, codeSize},
		{&fs.title, monoMedium, 26},
		{&fs.brand, monoMedium, 28},
		{&fs.facts, sansMedium, 24},
	} {
		if *f.dst, err = newFace(f.font, f.size); err != nil {
			return nil, fmt.Errorf("ogimage: new face: %w", err)
		}
	}
	return &fs, nil
}

func Generate(entry *paste.Entry, siteName string) ([]byte, error) {
	fs, err := loadFaces()
	if err != nil {
		return nil, err
	}

	img := newCard()
	fillRect(img, image.Rect(cardRect.Min.X+1, cardRect.Min.Y+titleBarH, cardRect.Max.X-1, cardRect.Min.Y+titleBarH+1), colLine)

	drawTitleBar(img, fs, entry)
	lines := drawCode(img, fs, entry)
	drawFooter(img, fs, entry, siteName, lines)

	return encode(img)
}

// generateMissing is the image for every paste that can't be shown, so it
// doesn't tell a deleted one from one that never existed.
func generateMissing(siteName string) ([]byte, error) {
	fs, err := loadFaces()
	if err != nil {
		return nil, err
	}

	big, err := newFace(sansMedium, 52)
	if err != nil {
		return nil, fmt.Errorf("ogimage: new face: %w", err)
	}

	img := newCard()
	middle := (cardTop + cardBottom) / 2
	drawCentered(big, img, "Paste not found", middle, colFg)
	drawCentered(fs.facts, img, "It may have expired, been deleted, or never existed.", middle+52, colFgMuted)
	drawSiteName(img, fs, siteName, imgWidth-pageMarginX)

	return encode(img)
}

// newCard is an empty card with a 1px edge.
func newCard() *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, imgWidth, imgHeight))
	fillRect(img, img.Bounds(), colBg)
	fillRoundedRect(img, cardRect, cardRadius, colLine)
	fillRoundedRect(img, cardRect.Inset(1), cardRadius-1, colCard)

	return img
}

func encode(img *image.RGBA) ([]byte, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, fmt.Errorf("ogimage: encode png: %w", err)
	}

	return buf.Bytes(), nil
}

func drawTitleBar(img *image.RGBA, fs *faces, entry *paste.Entry) {
	baseline := cardRect.Min.Y + titleBarH/2 + 9

	lang := entry.DetectedLanguage
	if lang == "" {
		lang = "plaintext"
	}
	lang = truncateToWidth(fs.facts, lang, maxLangW)
	langX := cardRect.Max.X - cardPadX - measureString(fs.facts, lang)
	drawString(fs.facts, img, lang, langX, baseline, colFgMuted)

	title, col := "untitled", colFgMuted
	if entry.Filename != nil && *entry.Filename != "" {
		title, col = *entry.Filename, colFg
	}
	x := cardRect.Min.X + cardPadX
	drawString(fs.title, img, truncateToWidth(fs.title, title, langX-24-x), x, baseline, col)
}

// drawCode renders the first lines of the paste with line numbers and syntax
// colors. Long lines wrap (continuation rows have no number) so a one-line
// paste still fills the card. When there's more below, the last rows fade into
// the card. It returns the paste's total line count.
func drawCode(img *image.RGBA, fs *faces, entry *paste.Entry) int {
	content := strings.TrimRight(entry.Content, "\n")
	total := strings.Count(content, "\n") + 1

	firstBaseline := cardRect.Min.Y + titleBarH + codeTopPad + 30
	maxRows := (cardRect.Max.Y-20-firstBaseline)/codeLineHeight + 1

	if strings.TrimSpace(content) == "" {
		drawString(fs.code, img, "(empty paste)", cardRect.Min.X+cardPadX, firstBaseline, colFgMuted)
		return 0
	}

	preview, clipped := clipPreview(content, maxPreviewBytes)
	lines := highlightLines(entry.DetectedLanguage, preview, maxRows)

	gutterW := measureString(fs.code, fmt.Sprint(len(lines)))
	numRight := cardRect.Min.X + cardPadX + gutterW
	codeX := numRight + gutterGap
	// Geist Mono is monospaced, so wrapping can count runes.
	charW := measureString(fs.code, "M")
	cols := (cardRect.Max.X - cardPadX - codeX) / charW

	rows, more := wrapRows(lines, cols, maxRows)
	more = more || clipped || total > len(lines)

	for i, r := range rows {
		y := firstBaseline + i*codeLineHeight

		fade := 1.0
		if more {
			switch len(rows) - i {
			case 1:
				fade = 0.25
			case 2:
				fade = 0.6
			}
		}

		if r.num > 0 {
			num := fmt.Sprint(r.num)
			drawString(fs.code, img, num, numRight-measureString(fs.code, num), y, blend(colLineNum, colCard, fade))
		}

		x := codeX
		for _, seg := range r.segs {
			drawString(fs.code, img, seg.text, x, y, blend(seg.col, colCard, fade))
			x += utf8.RuneCountInString(seg.text) * charW
		}
	}

	return total
}

type row struct {
	num  int // line number, or 0 for a wrapped continuation
	segs []segment
}

// wrapRows splits lines into rows of at most cols runes, stopping at maxRows.
// It breaks after a space when one is reasonably close to the edge, and mid-word
// otherwise. It reports whether any content was left out.
func wrapRows(lines [][]segment, cols, maxRows int) ([]row, bool) {
	if cols < 1 {
		cols = 1
	}

	type cell struct {
		r   rune
		col color.RGBA
	}

	var rows []row
	for n, segs := range lines {
		var cells []cell
		for _, seg := range segs {
			for _, r := range seg.text {
				cells = append(cells, cell{r, seg.col})
			}
		}

		num := n + 1
		for first := true; first || len(cells) > 0; first = false {
			take := len(cells)
			if take > cols {
				take = cols
				// Prefer breaking just after the last space in the row.
				for k := cols; k > cols/2; k-- {
					if cells[k-1].r == ' ' {
						take = k
						break
					}
				}
			}

			var r row
			r.num = num
			for k := 0; k < take; {
				end := k
				var sb strings.Builder
				for end < take && cells[end].col == cells[k].col {
					sb.WriteRune(cells[end].r)
					end++
				}
				r.segs = append(r.segs, segment{
					text: sb.String(),
					col:  cells[k].col,
				})

				k = end
			}
			rows = append(rows, r)
			cells = cells[take:]
			num = 0

			if len(rows) == maxRows {
				return rows, len(cells) > 0 || n < len(lines)-1
			}
		}
	}
	return rows, false
}

func drawFooter(img *image.RGBA, fs *faces, entry *paste.Entry, siteName string, lines int) {
	stats := fmt.Sprintf("%d lines · %s", lines, humanize.Bytes(uint64(entry.SizeBytes)))
	if lines == 1 {
		stats = fmt.Sprintf("1 line · %s", humanize.Bytes(uint64(entry.SizeBytes)))
	}
	statsW := measureString(fs.facts, stats)
	statsX := imgWidth - pageMarginX - statsW
	drawString(fs.facts, img, stats, statsX, footerBaseline, colFgMuted)
	drawSiteName(img, fs, siteName, statsX-siteNameGap)
}

// drawSiteName draws the two-tone wordmark: "yaps" + ".sh", "paste" + ".example.com".
func drawSiteName(img *image.RGBA, fs *faces, siteName string, maxX int) {
	name := truncateToWidth(fs.brand, siteName, maxX-pageMarginX)
	head, tail := name, ""
	if i := strings.Index(name, "."); i > 0 {
		head, tail = name[:i], name[i:]
	}
	drawString(fs.brand, img, head, pageMarginX, footerBaseline, colFg)
	drawString(fs.brand, img, tail, pageMarginX+measureString(fs.brand, head), footerBaseline, colFgMuted)
}

type segment struct {
	text string
	col  color.RGBA
}

// highlightLines tokenises content and returns up to maxLines lines of colored
// segments.
// clipPreview cuts s to at most n bytes on a rune boundary and reports whether
// anything was cut.
func clipPreview(s string, n int) (string, bool) {
	if len(s) <= n {
		return s, false
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n], true
}

func highlightLines(lang, content string, maxLines int) [][]segment {
	// Only the visible lines are tokenised; anything spanning further (like a
	// long block comment) is cut off, which is fine for a preview.
	if parts := strings.SplitN(content, "\n", maxLines+1); len(parts) > maxLines {
		content = strings.Join(parts[:maxLines], "\n")
	}

	lexer := lexers.Get(lang)
	if lexer == nil {
		lexer = lexers.Fallback
	}
	style := codestyle.Dark

	lines := [][]segment{nil}
	add := func(text string, col color.RGBA) {
		if text == "" {
			return
		}
		lines[len(lines)-1] = append(lines[len(lines)-1], segment{
			text: text,
			col:  col,
		})
	}

	it, err := chroma.Coalesce(lexer).Tokenise(content)
	if err != nil {
		// Fall back to plain text rather than failing the whole image.
		for i, ln := range strings.Split(content, "\n") {
			if i > 0 {
				lines = append(lines, nil)
			}
			add(expandTabs(ln), colFg)
		}
		return lines
	}

	for tok := range it {
		col := colFg
		if c := style.Get(tok.Type).Colour; c.IsSet() {
			col = color.RGBA{
				R: c.Red(),
				G: c.Green(),
				B: c.Blue(),
				A: 0xff,
			}
		}
		for i, part := range strings.Split(tok.Value, "\n") {
			if i > 0 {
				if len(lines) == maxLines {
					return lines
				}
				lines = append(lines, nil)
			}
			add(expandTabs(part), col)
		}
	}
	return lines
}

func expandTabs(s string) string {
	return strings.ReplaceAll(s, "\t", strings.Repeat(" ", tabWidth))
}

// --- drawing helpers ---

func rgb(v uint32) color.RGBA {
	return color.RGBA{
		R: uint8(v >> 16),
		G: uint8(v >> 8),
		B: uint8(v),
		A: 0xff,
	}
}

// blend mixes fg over bg; a=1 is fully fg.
func blend(fg, bg color.RGBA, a float64) color.RGBA {
	if a >= 1 {
		return fg
	}
	mix := func(f, b uint8) uint8 { return uint8(float64(f)*a + float64(b)*(1-a) + 0.5) }
	return color.RGBA{
		R: mix(fg.R, bg.R),
		G: mix(fg.G, bg.G),
		B: mix(fg.B, bg.B),
		A: 0xff,
	}
}

func fillRect(img *image.RGBA, r image.Rectangle, col color.RGBA) {
	draw.Draw(img, r, image.NewUniform(col), image.Point{}, draw.Src)
}

// fillRoundedRect fills r with corners of the given radius, anti-aliased.
func fillRoundedRect(img *image.RGBA, r image.Rectangle, radius int, col color.RGBA) {
	rad := float64(radius)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			// Distance from the nearest corner circle's center, if in a corner.
			cx, cy := float64(x)+0.5, float64(y)+0.5
			ccx := math.Max(float64(r.Min.X)+rad, math.Min(cx, float64(r.Max.X)-rad))
			ccy := math.Max(float64(r.Min.Y)+rad, math.Min(cy, float64(r.Max.Y)-rad))
			cover := math.Max(0, math.Min(1, rad-math.Hypot(cx-ccx, cy-ccy)+0.5))
			if cover <= 0 {
				continue
			}
			img.SetRGBA(x, y, blend(col, img.RGBAAt(x, y), cover))
		}
	}
}

func drawString(face font.Face, dst *image.RGBA, s string, x, y int, col color.Color) {
	d := &font.Drawer{
		Dst:  dst,
		Src:  image.NewUniform(col),
		Face: face,
		Dot:  fixed.P(x, y),
	}
	d.DrawString(s)
}

func drawCentered(face font.Face, dst *image.RGBA, s string, y int, col color.Color) {
	drawString(face, dst, s, (imgWidth-measureString(face, s))/2, y, col)
}

func measureString(face font.Face, s string) int {
	d := &font.Drawer{Face: face}
	return d.MeasureString(s).Round()
}

// truncateToWidth shortens s with a trailing ellipsis so it fits in maxW pixels.
func truncateToWidth(face font.Face, s string, maxW int) string {
	if measureString(face, s) <= maxW {
		return s
	}
	ellipsisW := measureString(face, "…")
	if ellipsisW >= maxW {
		return "…"
	}
	fitW := maxW - ellipsisW
	r := []rune(s)
	lo, hi := 0, len(r)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if measureString(face, string(r[:mid])) <= fitW {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	if lo == 0 {
		return "…"
	}
	return string(r[:lo]) + "…"
}
