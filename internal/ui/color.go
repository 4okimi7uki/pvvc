package ui

import (
	"fmt"
	"io"

	"github.com/fatih/color"
)

// pvvc の配色。色は役割で選ぶ（「黄緑」ではなく「パス」）。
// どれも RGB で指定する（ANSI の 16 色は端末のテーマで見え方が変わるため）。
// 標準出力・標準エラー出力が端末でなければ、fatih/color が自動で色を外す。

// ブランドの色。ロゴ・流れ星・スピナーに使う（ゴールド → ピンク → 青）。
var (
	BrandGold      = RGB{248, 171, 0}
	BrandSakura    = RGB{255, 120, 190}
	BrandSky       = RGB{90, 170, 255}
	BrandStarlight = RGB{225, 232, 255}
)

// 役割ごとの色。
var (
	// Accent は名前や強調（ブランドのゴールド）。
	Accent = BrandGold.Sprint
	// Success は成功（✔）。
	Success = RGB{67, 219, 88}.Sprint
	// Warn は警告（!）。
	Warn = RGB{255, 200, 60}.Sprint
	// Danger はエラー・失敗（✗）。
	Danger = RGB{255, 95, 95}.Sprint
	// Command は利用者がそのまま打てるコマンド。
	Command = RGB{37, 198, 168}.Sprint
	// Path はファイルのパスや URL。
	Path = RGB{202, 234, 119}.Sprint
	// Muted は補足・メタ情報。
	Muted = RGB{150, 150, 150}.Sprint
	// Rule は区切り線（Muted より一段暗い）。
	Rule = RGB{88, 88, 88}.Sprint
)

var (
	Bold = color.New(color.Bold).SprintFunc()

	// Header は表の見出し（Muted + 下線）。
	Header = color.RGB(150, 150, 150).Add(color.Underline).SprintFunc()
)

// RGB は 24 ビットの色。
type RGB struct{ R, G, B int }

// Sprint は s をこの色で塗る。
func (c RGB) Sprint(s string) string { return color.RGB(c.R, c.G, c.B).Sprint(s) }

// Lerp は c から to へ t（0〜1）だけ進んだ色。
func (c RGB) Lerp(to RGB, t float64) RGB {
	f := func(a, b int) int { return a + int(float64(b-a)*t) }
	return RGB{f(c.R, to.R), f(c.G, to.G), f(c.B, to.B)}
}

// 状態を表す 1 行の表示。すべて「記号 + 本文」の形にそろえる。

// Donef は成功の 1 行（✔）を書く。
func Donef(w io.Writer, format string, a ...any) {
	_, _ = fmt.Fprintf(w, "%s %s\n", Success("✔"), fmt.Sprintf(format, a...))
}

// Warnf は警告の 1 行（!）を書く。
func Warnf(w io.Writer, format string, a ...any) {
	_, _ = fmt.Fprintf(w, "%s %s\n", Warn("!"), fmt.Sprintf(format, a...))
}

// Failf は失敗の 1 行（✗）を書く。
func Failf(w io.Writer, format string, a ...any) {
	_, _ = fmt.Fprintf(w, "%s %s\n", Danger("✗"), fmt.Sprintf(format, a...))
}
