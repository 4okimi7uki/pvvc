package slack

import (
	"fmt"
	"strings"
	"unicode/utf8"

	rep "github.com/4okimi7uki/pvvc/v2/internal/report"
)

func toLinkedRows(rows []rep.Row, baseURL string) []rep.Row {
	var result []rep.Row
	for _, row := range rows {
		linked := fmt.Sprintf("<%s%s|%s>", baseURL, row.Label, row.Label)
		result = append(result, rep.Row{Label: linked, Value: row.Value})
	}
	return result
}

// <url|text> 形式のSlackリンクは表示テキスト(|以降)の長さを返す
func slackDisplayLen(s string) int {
	if len(s) > 0 && s[0] == '<' {
		if i := strings.Index(s, "|"); i != -1 {
			return len(s) - i - 2 // '|text>' の text 部分
		}
	}
	return len(s)
}

// codeFence は mrkdwn のコードブロックの区切り。
const codeFence = "```"

// splitText は s を max 文字（rune）以下のかたまりに分ける。Slack のセクションは 1 つ 3,000 文字まで。
// できるだけ改行の位置で切り、1 行が max を超えるときだけ行の途中で切る。
// コードブロックの途中で切るときは、かたまりの終わりで閉じて、次のかたまりの頭で開き直す。
func splitText(s string, max int) []string {
	if utf8.RuneCountInString(s) <= max {
		return []string{s}
	}
	// 閉じる "\n```" と開き直す "```\n" のぶんを空けておく。
	const fenceLen = len(codeFence) + 1
	limit := max - fenceLen

	var (
		chunks  []string
		cur     strings.Builder
		curLen  int
		inFence bool
		opened  bool // cur が開き直した "```\n" で始まっているか
	)
	// onlyReopened は cur が開き直した "```\n" だけで、中身がまだ無いこと。
	onlyReopened := func() bool { return opened && curLen == fenceLen }
	flush := func() {
		text := strings.TrimRight(cur.String(), "\n")
		if inFence {
			text += "\n" + codeFence
		}
		if strings.TrimSpace(text) != "" && !onlyReopened() {
			chunks = append(chunks, text)
		}
		cur.Reset()
		curLen, opened = 0, false
		if inFence {
			cur.WriteString(codeFence + "\n")
			curLen, opened = fenceLen, true
		}
	}

	for _, line := range strings.SplitAfter(s, "\n") {
		for _, piece := range splitRunes(line, limit-fenceLen) {
			n := utf8.RuneCountInString(piece)
			if curLen+n > limit && curLen > 0 && !onlyReopened() {
				flush()
			}
			cur.WriteString(piece)
			curLen += n
		}
		if strings.HasPrefix(strings.TrimSpace(line), codeFence) {
			inFence = !inFence
		}
	}
	// 最後のかたまりは、s のとおりに閉じている（または閉じていない）ので、そのまま出す。
	if text := strings.TrimRight(cur.String(), "\n"); strings.TrimSpace(text) != "" && !onlyReopened() {
		chunks = append(chunks, text)
	}
	return chunks
}

// splitRunes は s を n 文字（rune）ずつに分ける。
func splitRunes(s string, n int) []string {
	runes := []rune(s)
	if len(runes) <= n {
		return []string{s}
	}
	var out []string
	for len(runes) > n {
		out = append(out, string(runes[:n]))
		runes = runes[n:]
	}
	return append(out, string(runes))
}
