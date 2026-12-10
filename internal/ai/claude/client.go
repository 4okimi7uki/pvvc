package claude

import (
	"context"
	"errors"
	"fmt"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"

	"github.com/4okimi7uki/pvvc/v2/internal/ai"
	"github.com/4okimi7uki/pvvc/v2/internal/httpclient"
	"github.com/4okimi7uki/pvvc/v2/internal/metrics"
	"github.com/4okimi7uki/pvvc/v2/internal/retry"
)

type Client struct {
	apiKey      string
	serviceName string
	promptPath  string
}

func New(apiKey, serviceName string, promptPath string) *Client {
	return &Client{apiKey: apiKey, serviceName: serviceName, promptPath: promptPath}
}

func (c *Client) Analyze(ctx context.Context, ds *metrics.Dataset, update func(string)) (ai.Result, error) {
	client := anthropic.NewClient(
		option.WithHTTPClient(httpclient.New()),
		option.WithAPIKey(c.apiKey),
	)

	data := ai.BuildPromptData(ds, c.serviceName)
	prompt, err := ai.BuildPrompt(ctx, c.promptPath, data)
	if err != nil {
		return ai.Result{}, fmt.Errorf("build prompt: %w", err)
	}

	// Note: 新しいモデルが出た際はここを更新
	// https://platform.claude.com/docs/ja/about-claude/models/overview
	claudeModels := []string{
		anthropic.ModelClaudeSonnet4_6,
		anthropic.ModelClaudeOpus4_7,
	}

	update("Claude Thinking...")
	var result string
	for i, model := range claudeModels {
		if i > 0 {
			update(fmt.Sprintf("Taking longer than usual... Switching models to %s", model))
		}

		var message *anthropic.Message
		retryErr := retry.Do(ctx, 3, func() error {
			var e error
			message, e = client.Messages.New(ctx, anthropic.MessageNewParams{
				MaxTokens: 1024,
				Messages: []anthropic.MessageParam{
					anthropic.NewUserMessage(anthropic.NewTextBlock(prompt)),
				},
				Model: model,
			})
			return e
		})
		if retryErr == nil {
			for _, block := range message.Content {
				switch variant := block.AsAny().(type) {
				case anthropic.TextBlock:
					result += variant.Text
				}
			}
			return ai.Result{Body: result, Model: model}, nil
		}
		if !isRateLimitError(retryErr) || i == len(claudeModels)-1 {
			return ai.Result{}, fmt.Errorf("claude: generate content: %w", retryErr)
		}
	}

	return ai.Result{}, fmt.Errorf("claude: generate content: all models exhausted")
}

func isRateLimitError(err error) bool {
	var apiErr *anthropic.Error
	if errors.As(err, &apiErr) {
		return apiErr.StatusCode == 429 || apiErr.StatusCode == 503
	}
	return false
}
