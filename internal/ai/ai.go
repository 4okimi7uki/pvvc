package ai

import (
	"context"

	"github.com/4okimi7uki/pvvc/v2/internal/metrics"
)

// Result は AI 分析の結果。
type Result struct {
	Body string
	// Model は実際に応答したモデル。レート制限でフォールバックすると先頭のモデルとは限らない。
	Model string
}

type Analyzer interface {
	// Analyze は ds（全 field を取得済み）を分析する。update はスピナーの文言を差し替える。
	Analyze(ctx context.Context, ds *metrics.Dataset, update func(string)) (Result, error)
}
