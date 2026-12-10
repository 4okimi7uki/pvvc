package slack

import (
	"fmt"
	"slices"
	"strings"
	"time"

	rep "github.com/4okimi7uki/pvvc/v2/internal/report"
)

// slackTextMaxLength は 1 つのセクションの文字数の上限（Slack の制限）。超えるものは splitText で分ける。
const slackTextMaxLength = 3000

// maxAISections は AI のコメントに使うセクションの数の上限。
// Slack の 1 メッセージは 50 ブロックまでなので、ほかのセクションのぶんを残す。
const maxAISections = 10

// mrkdwnSections は text を、上限に収まるセクションに分けて並べる。
func mrkdwnSections(text string) []Block {
	var blocks []Block
	for _, chunk := range splitText(text, slackTextMaxLength) {
		blocks = append(blocks, Block{Type: "section", Text: &TextObject{Type: "mrkdwn", Text: chunk}})
	}
	return blocks
}

func buildHeader(serviceName string, summary []rep.Row) []Block {
	var headerBlock []Block
	var summaryText strings.Builder
	headingTitle := fmt.Sprintf("📊 %s Daily Report", serviceName)

	summaryText.WriteString("*Summary*\n")
	// この書き方の方が綺麗に並ぶ気がする
	for _, row := range summary {
		fmt.Fprintf(&summaryText, "%-*s %s\n", 25-len(row.Label), row.Label, row.Value)
	}

	headerBlock = append(headerBlock,
		Block{
			Type: "header",
			Text: &TextObject{
				Type:  "plain_text",
				Text:  headingTitle,
				Emoji: true,
			},
		},
		Block{
			Type: "context",
			Elements: []TextObject{
				{
					Type:  "plain_text",
					Text:  "Powered by P.V.V.C.",
					Emoji: true,
				},
			},
		},
		Block{Type: "divider"},
		Block{
			Type: "section",
			Text: &TextObject{Type: "mrkdwn", Text: summaryText.String()},
		},
		Block{Type: "divider"},
	)
	return headerBlock
}

func buildAiAnalyzeSection(llm string, aiBody string) []Block {
	var aiAnalyzeBlock []Block
	var aiTitle strings.Builder

	switch llm {
	case "", "gemini":
		_, _ = fmt.Fprint(&aiTitle, ":google-gemini: *AI分析*")
	case "claude":
		_, _ = fmt.Fprint(&aiTitle, ":claude_ai_symbol: *AI分析*")
	default:
		_, _ = fmt.Fprint(&aiTitle, "🤖 *AI分析*")
	}

	aiAnalyzeBlock = append(aiAnalyzeBlock,
		Block{
			Type: "section",
			Text: &TextObject{Type: "mrkdwn", Text: aiTitle.String()},
		},
	)
	body := mrkdwnSections(aiBody)
	if len(body) > maxAISections {
		body = body[:maxAISections]
		body = append(body, Block{Type: "context", Elements: []TextObject{{Type: "plain_text", Text: "(the rest of the AI comment was omitted)"}}})
	}
	aiAnalyzeBlock = append(aiAnalyzeBlock, body...)
	aiAnalyzeBlock = append(aiAnalyzeBlock, Block{Type: "divider"})

	return aiAnalyzeBlock
}

func buildMetricsSection(metricsRows [][]string) []Block {
	var metricsTable strings.Builder
	var metricsBlock []Block

	rep.WriteTableFn(&metricsTable, metricsRows, rep.StrLen)

	metricsBlock = append(metricsBlock,
		Block{
			Type: "section",
			Text: &TextObject{
				Type: "mrkdwn",
				Text: fmt.Sprintln("🗓️ *直近の推移データ*"),
			},
		},
	)
	metricsBlock = append(metricsBlock, mrkdwnSections("```\n"+metricsTable.String()+"```")...)
	metricsBlock = append(metricsBlock, Block{Type: "divider"})

	return metricsBlock
}

func buildVercelCostSection(end time.Time, costByService []rep.Row) []Block {
	var vercelCostBlock []Block
	var costDetail strings.Builder

	fmt.Fprint(&costDetail, "```\n")
	rep.WriteTableFn(&costDetail, rep.RowsToCells(costByService), rep.StrLen)
	fmt.Fprint(&costDetail, "```")

	vercelCostBlock = append(vercelCostBlock,
		Block{
			Type: "section",
			Text: &TextObject{
				Type: "mrkdwn",
				Text: fmt.Sprintf("*:vercel: コスト内訳（%s）*", end.Format("01/02")),
			},
		},
	)
	vercelCostBlock = append(vercelCostBlock, mrkdwnSections(costDetail.String())...)
	vercelCostBlock = append(vercelCostBlock, Block{Type: "divider"})

	return vercelCostBlock
}

func buildGa4TopPathSection(end time.Time, topPages []rep.Row, topPageLimit int64, serviceURL string) []Block {
	var ga4TopPathBlock []Block
	topPageWithHeader := append([]rep.Row{{Label: "URL", Value: "PV"}}, toLinkedRows(topPages, serviceURL)...)

	ga4TopPathBlock = append(ga4TopPathBlock,
		Block{
			Type: "section",
			Text: &TextObject{
				Type: "mrkdwn",
				Text: fmt.Sprintf("*:google_analytics_アナリティクス: Top %d アクセスパス（%s）*", topPageLimit, end.Format("01/02")),
			},
		},
	)
	// 表は 1 つにそろえてから分ける（列の幅がセクションごとにずれないように）。
	var paths strings.Builder
	fmt.Fprint(&paths, "```\n")
	rep.WriteTableFn(&paths, rep.RowsToCells(topPageWithHeader), slackDisplayLen)
	fmt.Fprint(&paths, "```")
	ga4TopPathBlock = append(ga4TopPathBlock, mrkdwnSections(paths.String())...)
	ga4TopPathBlock = append(ga4TopPathBlock, Block{Type: "divider"})

	return ga4TopPathBlock
}

func buildLinkSection(vercelProjectURL, chartURL string) []Block {
	if vercelProjectURL == "" && chartURL == "" {
		return nil
	}

	var linkSection []Block
	var linkBody strings.Builder

	if vercelProjectURL != "" {
		fmt.Fprint(&linkBody, "🔗 *Links*\n")
		fmt.Fprintf(&linkBody, " - <%s/usage|Vercel Usage>\n", vercelProjectURL)
		fmt.Fprintf(&linkBody, " - <%s/logs|Vercel Logs>\n", vercelProjectURL)
	}
	if chartURL != "" {
		fmt.Fprintf(&linkBody, " - <%s|Chart>\n", chartURL)
	}

	linkSection = append(linkSection, mrkdwnSections(linkBody.String())...)
	return linkSection
}

func buildSlackBlocks(serviceName, llm, aiBody, vercelProjectURL, serviceURL, chartURL string, metrics [][]string, summary, costByService []rep.Row, end time.Time, topPages []rep.Row, topPageLimit int64) []Block {
	var blocks []Block
	var mainSection []Block

	header := buildHeader(serviceName, summary)
	if aiBody != "" {
		mainSection = buildAiAnalyzeSection(llm, aiBody)
	} else {
		mainSection = buildMetricsSection(metrics)
	}
	vercelCostSection := buildVercelCostSection(end, costByService)

	topPathSection := buildGa4TopPathSection(end, topPages, topPageLimit, serviceURL)

	blocks = slices.Concat(header, mainSection, vercelCostSection, topPathSection)

	// 末尾に結合する
	blocks = slices.Concat(blocks, buildLinkSection(vercelProjectURL, chartURL))

	return blocks
}
