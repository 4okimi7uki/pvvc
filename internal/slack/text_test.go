package slack

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	rep "github.com/4okimi7uki/pvvc/v2/internal/report"
)

func TestSplitTextShort(t *testing.T) {
	s := "*AI分析*\nPV は先週より 3% 増えました。\n"
	if got := splitText(s, 3000); len(got) != 1 || got[0] != s {
		t.Errorf("上限以下なのにそのまま返らない: %q", got)
	}
}

func TestSplitTextAtLineBreaks(t *testing.T) {
	lines := []string{"aaaa", "bbbb", "cccc", "dddd", "eeee"}
	got := splitText(strings.Join(lines, "\n"), 15)
	want := []string{"aaaa\nbbbb", "cccc\ndddd", "eeee"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("got %q, want %q", got, want)
	}
}

// コードブロックの途中で切るときは、閉じて開き直すこと。
func TestSplitTextReopensCodeBlock(t *testing.T) {
	var rows []string
	for range 40 {
		rows = append(rows, "05/01  1,234,567  ¥0.0123")
	}
	s := "```\n" + strings.Join(rows, "\n") + "\n```"
	got := splitText(s, 300)
	if len(got) < 2 {
		t.Fatalf("分かれていない: %d", len(got))
	}
	var total int
	for i, c := range got {
		if n := utf8.RuneCountInString(c); n > 300 {
			t.Errorf("%d: %d 文字で上限を超えている", i, n)
		}
		if !strings.HasPrefix(c, "```\n") || !strings.HasSuffix(c, "\n```") {
			t.Errorf("%d: コードブロックとして閉じていない: %q", i, c)
		}
		total += strings.Count(c, "05/01")
	}
	if total != 40 {
		t.Errorf("行が欠けた・増えた: %d", total)
	}
}

// 1 行が上限を超えるときは、行の途中で切ってでも上限に収めること。
func TestSplitTextLongLine(t *testing.T) {
	s := strings.Repeat("あ", 1000)
	got := splitText(s, 300)
	if strings.Join(got, "") != s {
		t.Error("文字が欠けた")
	}
	for i, c := range got {
		if n := utf8.RuneCountInString(c); n > 300 {
			t.Errorf("%d: %d 文字で上限を超えている", i, n)
		}
	}
}

func TestBuildAiAnalyzeSectionLimitsSections(t *testing.T) {
	body := strings.Repeat(strings.Repeat("x", 100)+"\n", 400) // 40,400 文字
	blocks := buildAiAnalyzeSection("gemini", body)
	var sections, omitted int
	for _, b := range blocks[1:] {
		switch b.Type {
		case "section":
			sections++
		case "context":
			omitted++
		}
	}
	if sections != maxAISections || omitted != 1 {
		t.Errorf("sections = %d, omitted = %d", sections, omitted)
	}
}

// 長い期間・多い上位ページでも、どのセクションも上限に収まり、ブロック数が Slack の上限（50）以内なこと。
func TestBuildSlackBlocksFitLimits(t *testing.T) {
	metrics := [][]string{{"date", "pv", "cost_usd", "cost_jpy", "cost_per_pv_jpy"}}
	for range 90 {
		metrics = append(metrics, []string{"2026-11-01 (Sun)", "1,234,567", "$123.456789", "¥18,518", "¥0.015000"})
	}
	var pages []rep.Row
	for range 200 {
		pages = append(pages, rep.Row{Label: "/articles/" + strings.Repeat("long-slug-", 5), Value: "12,345"})
	}
	for _, aiBody := range []string{"", strings.Repeat(strings.Repeat("x", 100)+"\n", 100)} {
		blocks := buildSlackBlocks("site", "gemini", aiBody, "https://vercel.com/p", "https://example.com", "https://example.com/chart",
			metrics, nil, []rep.Row{{Label: "Functions", Value: "$1.00"}}, time.Now(), pages, 200)
		if len(blocks) > 50 {
			t.Errorf("ai=%t: ブロックが %d 個で上限を超えている", aiBody != "", len(blocks))
		}
		for i, b := range blocks {
			if b.Text != nil && utf8.RuneCountInString(b.Text.Text) > slackTextMaxLength {
				t.Errorf("ai=%t: %d 番目のセクションが %d 文字", aiBody != "", i, utf8.RuneCountInString(b.Text.Text))
			}
		}
	}
}
