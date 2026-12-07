package ext

import (
	"bytes"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"azml-go/types"
)

// Thumbnail watermark (/us → Leech → Thumb Watermark): a text and/or a logo on the thumbnail of the
// leeched files. Only the small thumbnail image goes through ffmpeg; the file itself is not touched.

var WMPositions = []string{"br", "bl", "tr", "tl", "c"}
var WMSizes = []string{"s", "m", "l"}
var WMOpacities = []int{100, 90, 70, 50}

var wmPosNames = map[string]string{"br": "Bottom Right", "bl": "Bottom Left", "tr": "Top Right", "tl": "Top Left", "c": "Center"}
var wmSizeNames = map[string]string{"s": "Small", "m": "Medium", "l": "Large"}

func WMPosOf(u *types.UserSettings) string {
	if _, ok := wmPosNames[u.WMPos]; ok {
		return u.WMPos
	}
	return "br"
}

func WMSizeOf(u *types.UserSettings) string {
	if _, ok := wmSizeNames[u.WMSize]; ok {
		return u.WMSize
	}
	return "m"
}

func WMOpacityOf(u *types.UserSettings) int {
	if u.WMOpacity > 0 && u.WMOpacity <= 100 {
		return u.WMOpacity
	}
	return 90
}

func WMPosName(u *types.UserSettings) string  { return wmPosNames[WMPosOf(u)] }
func WMSizeName(u *types.UserSettings) string { return wmSizeNames[WMSizeOf(u)] }

// WMActive: the watermark is on and has something to draw.
func WMActive(u *types.UserSettings) bool {
	return u != nil && u.WMOn && (strings.TrimSpace(u.WMText) != "" || len(u.WMLogo) > 0)
}

// WMLogoFromImage: any image (photo, PNG, WEBP ...) as the PNG logo, at most 512 px.
func WMLogoFromImage(path string) ([]byte, error) {
	out := filepath.Join(os.TempDir(), fmt.Sprintf("wmlogo_%s.png", RandomHex(4)))
	defer os.Remove(out)
	cmd := exec.Command(FFmpegBin(), "-hide_banner", "-loglevel", "error", "-i", path, "-frames:v", "1",
		"-vf", "scale='min(512,iw)':'min(512,ih)':force_original_aspect_ratio=decrease", "-pix_fmt", "rgba", out, "-y")
	if b, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("not an image (%s)", strings.TrimSpace(string(b)))
	}
	data, err := os.ReadFile(out)
	if err != nil {
		return nil, err
	}
	if len(data) > maxThumbBytes {
		return nil, fmt.Errorf("the logo is too big")
	}
	return data, nil
}

var wmFonts = []string{
	"/usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf",
	"/usr/share/fonts/truetype/liberation2/LiberationSans-Bold.ttf",
	"/usr/share/fonts/truetype/liberation/LiberationSans-Bold.ttf",
	"/usr/share/fonts/truetype/freefont/FreeSansBold.ttf",
	"/usr/share/fonts/truetype/noto/NotoSans-Bold.ttf",
	"/usr/share/fonts/noto/NotoSans-Bold.ttf",
	"/usr/share/fonts/dejavu/DejaVuSans-Bold.ttf",
	"/usr/share/fonts/TTF/DejaVuSans-Bold.ttf",
}

func wmFont() string {
	for _, f := range wmFonts {
		if _, err := os.Stat(f); err == nil {
			return "fontfile=" + f
		}
	}
	return "font=Sans" // fontconfig picks one
}

// WatermarkThumb draws the user's watermark on a thumbnail. It gives a new JPEG (the caller removes
// it), or thumb itself when there is nothing to draw or it fails.
func WatermarkThumb(thumb string, u *types.UserSettings) string {
	if thumb == "" || !WMActive(u) {
		return thumb
	}
	f, err := os.Open(thumb)
	if err != nil {
		return thumb
	}
	cfg, _, err := image.DecodeConfig(f)
	f.Close()
	if err != nil || cfg.Width < 16 || cfg.Height < 16 {
		return thumb
	}
	out, err := renderWatermark(thumb, cfg.Width, cfg.Height, u, true)
	if err != nil && strings.TrimSpace(u.WMText) != "" && len(u.WMLogo) > 0 {
		log.Printf("[WATERMARK] text failed (%v), logo only", err)
		out, err = renderWatermark(thumb, cfg.Width, cfg.Height, u, false)
	}
	if err != nil {
		log.Printf("[WATERMARK] %v", err)
		return thumb
	}
	return out
}

func renderWatermark(thumb string, w, h int, u *types.UserSettings, withText bool) (string, error) {
	text := strings.TrimSpace(u.WMText)
	if !withText {
		text = ""
	}
	pos, size, op := WMPosOf(u), WMSizeOf(u), float64(WMOpacityOf(u))/100
	short := w
	if h < short {
		short = h
	}
	scale := map[string]float64{"s": 0.75, "m": 1, "l": 1.35}[size]
	margin := int(float64(short) * 0.04)
	gap := int(float64(short) * 0.02)
	fontSize := int(float64(short) * 0.085 * scale)
	if fontSize < 10 {
		fontSize = 10
	}
	textH := 0
	if text != "" {
		textH = int(float64(fontSize) * 1.15)
	}

	// the logo, in its own ratio
	logoW, logoH := 0, 0
	var logoPath string
	if len(u.WMLogo) > 0 {
		lc, _, err := image.DecodeConfig(bytes.NewReader(u.WMLogo))
		if err == nil && lc.Width > 0 {
			// fits a box of the thumbnail's short side: 35% wide, 22% high (Medium)
			boxW, boxH := float64(short)*0.35*scale, float64(short)*0.22*scale
			logoW, logoH = int(boxW), int(boxW*float64(lc.Height)/float64(lc.Width))
			if float64(logoH) > boxH {
				logoH, logoW = int(boxH), int(boxH*float64(lc.Width)/float64(lc.Height))
			}
			logoW, logoH = logoW/2*2, logoH/2*2
			logoPath = filepath.Join(os.TempDir(), fmt.Sprintf("wmlogo_%s.png", RandomHex(4)))
			if os.WriteFile(logoPath, u.WMLogo, 0o644) != nil {
				logoPath = ""
			} else {
				defer os.Remove(logoPath)
			}
		}
	}
	if logoPath == "" {
		logoW, logoH = 0, 0
	}
	if logoPath == "" && text == "" {
		return "", fmt.Errorf("nothing to draw")
	}

	// the block: logo, and the text under it (above it at the bottom: text at the edge)
	blockH := logoH + textH
	if logoH > 0 && textH > 0 {
		blockH += gap
	}
	var top int
	switch pos {
	case "tl", "tr":
		top = margin
	case "c":
		top = (h - blockH) / 2
	default:
		top = h - margin - blockH
	}
	xFor := func(width string) string { // an ffmpeg x for an item of that width
		switch pos {
		case "tl", "bl":
			return fmt.Sprint(margin)
		case "c":
			return "(W-" + width + ")/2"
		}
		return "W-" + width + "-" + fmt.Sprint(margin)
	}

	var filters []string
	last := "[0:v]"
	args := []string{"-hide_banner", "-loglevel", "error", "-i", thumb}
	if logoPath != "" {
		args = append(args, "-i", logoPath)
		filters = append(filters,
			fmt.Sprintf("[1:v]scale=%d:%d,format=rgba,colorchannelmixer=aa=%.2f[lg]", logoW, logoH, op),
			fmt.Sprintf("%s[lg]overlay=x=%s:y=%d[v1]", last, xFor(fmt.Sprint(logoW)), top))
		last = "[v1]"
	}
	if text != "" {
		tf, err := os.CreateTemp("", "wmtext_*.txt")
		if err != nil {
			return "", err
		}
		_, _ = tf.WriteString(text)
		tf.Close()
		defer os.Remove(tf.Name())
		ty := top
		if logoH > 0 {
			ty += logoH + gap
		}
		tx := strings.ReplaceAll(xFor("tw"), "W", "w")
		filters = append(filters, fmt.Sprintf(
			"%sdrawtext=%s:textfile='%s':fontsize=%d:fontcolor=white@%.2f:borderw=%d:bordercolor=black@%.2f:x=%s:y=%d[v2]",
			last, wmFont(), tf.Name(), fontSize, op, max(1, fontSize/12), op*0.8, tx, ty))
		last = "[v2]"
	}
	out := filepath.Join(os.TempDir(), fmt.Sprintf("thumb_wm_%s.jpg", RandomHex(4)))
	args = append(args, "-filter_complex", strings.Join(filters, ";"), "-map", last,
		"-frames:v", "1", "-pix_fmt", "yuvj420p", "-q:v", "2", out, "-y")
	if b, err := exec.Command(FFmpegBin(), args...).CombinedOutput(); err != nil {
		os.Remove(out)
		return "", fmt.Errorf("ffmpeg: %s", strings.TrimSpace(string(b)))
	}
	return out, nil
}
