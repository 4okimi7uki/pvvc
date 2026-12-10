package slack

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/4okimi7uki/pvvc/v2/internal/datasource/ga4"
	"github.com/4okimi7uki/pvvc/v2/internal/httpclient"
	"github.com/4okimi7uki/pvvc/v2/internal/metrics"
	rep "github.com/4okimi7uki/pvvc/v2/internal/report"
	"github.com/4okimi7uki/pvvc/v2/internal/retry"
)

type Client struct {
	webhookURL       string
	httpClient       *http.Client
	serviceName      string
	vercelProjectURL string
	serviceURL       string
	chartURL         string
}

func New(webhookURL, serviceName, vercelProjectURL, serviceURL, chartURL string) (*Client, error) {
	if webhookURL == "" {
		return nil, fmt.Errorf("slack: webhook url is required")
	}
	return &Client{
		webhookURL:       webhookURL,
		httpClient:       httpclient.New(),
		serviceName:      serviceName,
		vercelProjectURL: vercelProjectURL,
		serviceURL:       serviceURL,
		chartURL:         chartURL,
	}, nil
}

func (c *Client) Send(ctx context.Context, aiBody string, end time.Time, report []metrics.Day, llm string, topPages []ga4.PagePathRank, topPageLimit int64) error {
	var (
		summary           = rep.LatestDaySummary(report)
		costByService     = rep.LatestServiceCosts(report)
		_, _, metricsRows = rep.Metrics(report)
		topPath           = rep.FormatTopPage(topPages)
	)

	blocks := buildSlackBlocks(c.serviceName, llm, aiBody, c.vercelProjectURL, c.serviceURL, c.chartURL, metricsRows, summary, costByService, end, topPath, topPageLimit)

	return c.post(ctx, blockPayload{Blocks: blocks})
}

// post は payload を Webhook に送る。失敗したら 3 回まで送り直す。
func (c *Client) post(ctx context.Context, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("slack: failed to marshal payload: %w", err)
	}

	var resp *http.Response
	if err := retry.Do(ctx, 3, func() error {
		req, e := http.NewRequestWithContext(ctx, http.MethodPost, c.webhookURL, bytes.NewReader(body))
		if e != nil {
			return redactURL(e)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, e = c.httpClient.Do(req)
		if e != nil {
			return redactURL(e)
		}
		defer func() {
			_ = resp.Body.Close()
		}()

		if resp.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(resp.Body)
			return fmt.Errorf("slack: unexpected status %d: %s", resp.StatusCode, string(body))
		}
		return nil
	}); err != nil {
		return fmt.Errorf("slack: request failed: %w", err)
	}

	return nil
}

// redactURL は err から Webhook の URL を取り除く。
// Incoming Webhook の URL はそれ自体がシークレットだが、net/http の *url.Error は
// メッセージに URL を含めるので、そのまま返すと端末や CI のログに残ってしまう。
func redactURL(err error) error {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		if urlErr.Op == "parse" {
			return errors.New("invalid webhook url")
		}
		return fmt.Errorf("%s webhook: %w", urlErr.Op, urlErr.Err)
	}
	return err
}
