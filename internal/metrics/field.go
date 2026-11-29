package metrics

import (
	"fmt"
	"strings"
)

// Source は field の値を埋めるために叩く外部 API の単位。
// Planner は要求された field から Source を逆引きし、必要なものだけを取得する。
type Source string

const (
	SourceGA4PV       Source = "ga4.pv"
	SourceGA4TopPages Source = "ga4.top_pages"
	SourceVercel      Source = "vercel.cost"
	SourceFX          Source = "fx.usdjpy"
)

// Field は 1 日ぶんのレコードに含められる列の定義。
// エージェントが `pvvc fields` で自己発見できるよう、型・単位・説明を持たせる。
type Field struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Unit        string   `json:"unit,omitempty"`
	Description string   `json:"description"`
	Sources     []Source `json:"sources"`
}

// registry は定義済みの field。並び順はテーブル出力の列順にもなる。
var registry = []Field{
	{
		Name:        "date",
		Type:        "date",
		Description: "対象日（YYYY-MM-DD）",
	},
	{
		Name:        "pv",
		Type:        "integer",
		Unit:        "views",
		Description: "GA4 の screenPageViews 合計",
		Sources:     []Source{SourceGA4PV},
	},
	{
		Name:        "cost_usd",
		Type:        "number",
		Unit:        "USD",
		Description: "Vercel の日次コスト（EffectiveCost 合計、PROJECT_IDS で絞り込み）",
		Sources:     []Source{SourceVercel},
	},
	{
		Name:        "cost_jpy",
		Type:        "number",
		Unit:        "JPY",
		Description: "cost_usd を当日の USD/JPY で換算した値",
		Sources:     []Source{SourceVercel, SourceFX},
	},
	{
		Name:        "cost_per_pv_jpy",
		Type:        "number",
		Unit:        "JPY",
		Description: "cost_jpy / pv。pv が 0 の日は 0",
		Sources:     []Source{SourceGA4PV, SourceVercel, SourceFX},
	},
	{
		Name:        "usdjpy",
		Type:        "number",
		Unit:        "JPY",
		Description: "USD/JPY レート（Frankfurter）",
		Sources:     []Source{SourceFX},
	},
	{
		Name:        "top_pages",
		Type:        "array",
		Description: "当日のアクセス上位ページ [{path, views}]。件数は --top-pages",
		Sources:     []Source{SourceGA4TopPages},
	},
	{
		Name:        "cost_by_service",
		Type:        "array",
		Unit:        "USD",
		Description: "当日の Vercel サービス別コスト [{service, cost_usd}]（降順）",
		Sources:     []Source{SourceVercel},
	},
}

// All は定義済みの field をすべて返す。
func All() []Field {
	return append([]Field(nil), registry...)
}

// Lookup は名前から field を引く。
func Lookup(name string) (Field, bool) {
	for _, f := range registry {
		if f.Name == name {
			return f, true
		}
	}
	return Field{}, false
}

// Resolve は名前の一覧を field に解決する。空なら全 field。
// 未知の名前が混ざっていたら、使える名前を添えてエラーにする。
func Resolve(req []string) ([]Field, error) {
	if len(req) == 0 {
		return All(), nil
	}

	out := make([]Field, 0, len(req))
	seen := make(map[string]bool, len(req))
	var unknown []string
	for _, n := range req {
		n = strings.TrimSpace(n)
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		f, ok := Lookup(n)
		if !ok {
			unknown = append(unknown, n)
			continue
		}
		out = append(out, f)
	}
	if len(unknown) > 0 {
		return nil, fmt.Errorf("unknown field: %s (available: %s)", strings.Join(unknown, ", "), strings.Join(names(registry), ", "))
	}
	return out, nil
}

// SourcesOf は field 群が必要とする Source の集合。
func SourcesOf(fields []Field) map[Source]bool {
	out := make(map[Source]bool)
	for _, f := range fields {
		for _, s := range f.Sources {
			out[s] = true
		}
	}
	return out
}

func names(fields []Field) []string {
	out := make([]string, len(fields))
	for i, f := range fields {
		out[i] = f.Name
	}
	return out
}
