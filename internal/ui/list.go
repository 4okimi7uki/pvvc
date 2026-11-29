package ui

import (
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// WriteList は gh の一覧と同じ見た目の表を書く。
// 1 行目は見出しで、大文字にしてグレーの下線を列幅いっぱいに引く。
// 大文字にするのは表示だけなので、呼び出し元は field 名などをそのまま渡してよい。
// 色の制御文字で幅がずれないよう、幅は色を付ける前の文字列で測る。
func WriteList(w io.Writer, rows [][]string) {
	const gap = 2
	header := make([]string, len(rows[0]))
	for i, cell := range rows[0] {
		header[i] = strings.ToUpper(cell)
	}
	rows = append([][]string{header}, rows[1:]...)

	widths := make([]int, len(rows[0]))
	for _, row := range rows {
		for i, cell := range row {
			widths[i] = max(widths[i], utf8.RuneCountInString(cell))
		}
	}

	for r, row := range rows {
		var b strings.Builder
		for i, cell := range row {
			pad := widths[i] - utf8.RuneCountInString(cell)
			last := i == len(row)-1
			switch {
			case r == 0:
				b.WriteString(Header(cell + strings.Repeat(" ", pad)))
			case last:
				b.WriteString(cell)
			default:
				b.WriteString(cell + strings.Repeat(" ", pad))
			}
			if !last {
				b.WriteString(strings.Repeat(" ", gap))
			}
		}
		_, _ = fmt.Fprintln(w, b.String())
	}
}
