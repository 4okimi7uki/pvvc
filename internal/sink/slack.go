package sink

import (
	"context"

	"github.com/spf13/viper"

	"github.com/4okimi7uki/pvvc/v2/internal/report"
	"github.com/4okimi7uki/pvvc/v2/internal/slack"
)

// --sink slack。Incoming Webhook にサマリー・内訳・上位ページ（と AI 分析）を送る。

func init() {
	Register(Spec{
		Name:  "slack",
		Kind:  KindNotify,
		Usage: "post the report to SLACK_WEBHOOK_URL (default target of --notify)",
		New: func(_ string, v *viper.Viper) (Sink, error) {
			client, err := slack.New(
				v.GetString("slack.webhook_url"),
				v.GetString("service.name"),
				v.GetString("vercel.project_url"),
				v.GetString("service.url"),
				v.GetString("service.chart_url"),
			)
			if err != nil {
				return nil, err
			}
			return &slackSink{client: client}, nil
		},
	})
}

type slackSink struct{ client *slack.Client }

func (s *slackSink) Name() string { return "slack" }
func (s *slackSink) RequiredFields() []string {
	return []string{"date", "pv", "cost_usd", "cost_jpy", "cost_per_pv_jpy", "usdjpy", "top_pages", "cost_by_service"}
}
func (s *slackSink) WritesStdout() bool { return false }

func (s *slackSink) Run(ctx context.Context, in Input) error {
	ds := in.Dataset
	if err := s.client.Send(ctx, in.Analysis.Body, ds.To, ds.Days, in.Analysis.LLM, ds.Latest().TopPages, ds.TopPagesLimit); err != nil {
		return err
	}
	report.FprintSlackSent(in.Status)
	return nil
}
