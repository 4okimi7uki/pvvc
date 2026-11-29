package ai

import (
	"context"

	"github.com/4okimi7uki/pvvc/internal/metrics"
)

type Analyzer interface {
	Analyze(ctx context.Context, req []metrics.Day, update func(string)) (string, error)
}
