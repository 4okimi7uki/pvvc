package ui

import (
	"fmt"
	"io"
	"strings"
	"time"
)

var logo = []string{
	` ██████╗ ██╗   ██╗ ██╗   ██╗   ██████╗`,
	` ██╔══██╗██║   ██║ ██║   ██║  ██╔════╝`,
	` ██████╔╝██║   ██║ ██║   ██║  ██║`,
	` ██╔═══╝ ╚██╗ ██╔╝ ╚██╗ ██╔╝  ██║`,
	` ██║██╗   ╚████╔╝██╗╚████╔╝██╗╚██████╗`,
	` ╚═╝╚═╝    ╚═══╝ ╚═╝ ╚═══╝ ╚═╝ ╚═════╝`,
}

// logoWidth はロゴの幅（いちばん長い行の文字数）。
const logoWidth = 38

// FprintLogo はロゴを w に書く。
// ロゴは左から ゴールド → ピンク → 青 のグラデーションで、その下に同じ色の流れ星が流れる。
// extensions は読み込んだ拡張機能の名前（起動時刻の横に数と名前を出す）。
func FprintLogo(w io.Writer, version string, extensions []string) {
	const (
		description = "Page Views Vercel Cost"
		tagline     = "Compare Vercel spend with GA4 traffic :P"
		repoURL     = "https://github.com/4okimi7uki/pvvc"
	)

	_, _ = fmt.Fprintln(w)
	for _, line := range logo {
		_, _ = fmt.Fprintln(w, gradientLine(line))
	}
	_, _ = fmt.Fprintln(w, " "+shootingStar(logoWidth-2))
	_, _ = fmt.Fprintf(w, " %s %s\n", Bold(Accent(description)), Muted(version))
	_, _ = fmt.Fprintf(w, " %s\n", Muted(tagline))
	_, _ = fmt.Fprintf(w, " %s\n\n", Muted(repoURL))
	meta := "started at " + time.Now().Format("2006-01-02 15:04:05 MST")
	if n := len(extensions); n > 0 {
		unit := "extensions"
		if n == 1 {
			unit = "extension"
		}
		meta += fmt.Sprintf(" · %d %s (%s)", n, unit, strings.Join(extensions, ", "))
	}
	_, _ = fmt.Fprintf(w, " %s\n\n", Muted(meta))
}

// brandAt はブランドのグラデーション（ゴールド → ピンク → 青）の t（0〜1）の位置の色。
func brandAt(t float64) RGB {
	if t < .5 {
		return BrandGold.Lerp(BrandSakura, t*2)
	}
	return BrandSakura.Lerp(BrandSky, (t-.5)*2)
}

func gradientLine(line string) string {
	var b strings.Builder
	for i, r := range []rune(line) {
		if r == ' ' {
			b.WriteRune(r)
			continue
		}
		b.WriteString(brandAt(float64(i) / logoWidth).Sprint(string(r)))
	}
	return b.String()
}

// shootingStar は長さ n の尾と、右端で光る星。
// 尾はロゴと同じグラデーションの色で、左に行くほど暗く消えていく。
func shootingStar(n int) string {
	space := RGB{25, 28, 45}
	var b strings.Builder
	for i := range n {
		t := float64(i+1) / float64(n+1)
		b.WriteString(space.Lerp(brandAt(t), t*t).Sprint("━"))
	}
	b.WriteString(BrandStarlight.Sprint("✦"))
	return b.String()
}
