package fx

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/shopspring/decimal"

	"github.com/4okimi7uki/pvvc/v2/internal/httpclient"
)

func FetchUSDToJPY(ctx context.Context, start time.Time, end time.Time) (map[string]decimal.Decimal, error) {
	url := fmt.Sprintf("https://api.frankfurter.dev/v2/rates?base=USD&quotes=JPY&from=%s&to=%s", start.Format("2006-01-02"), end.Format("2006-01-02"))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)

	if err != nil {
		return nil, fmt.Errorf("fx: failed to create request: %w", err)
	}

	client := httpclient.New()
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}

	defer func() {
		_ = resp.Body.Close()
	}()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fx: unexpected status %d", resp.StatusCode)
	}

	var response []struct {
		Date  string      `json:"date"`
		Base  string      `json:"base"`
		Quote string      `json:"quote"`
		Rate  json.Number `json:"rate"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&response); err != nil {
		return nil, fmt.Errorf("fx: failed to decode response: %w", err)
	}

	results := make(map[string]decimal.Decimal)

	for _, r := range response {
		date, err := time.Parse("2006-01-02", r.Date)
		if err != nil {
			return nil, err
		}
		key := date.Format("20060102")
		results[key], _ = decimal.NewFromString(r.Rate.String())
	}

	return results, nil
}
