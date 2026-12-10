package metrics

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/4okimi7uki/pvvc/v2/internal/decimalfmt"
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
// エージェントが `pvvc get --schema` で自己発見できるよう、型・単位・説明を持たせる。
type Field struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Unit        string   `json:"unit,omitempty"`
	Description string   `json:"description"`
	Sources     []Source `json:"sources"`
	// Default は --fields 省略時に含めるか。配列の列は重いので明示指定のときだけ出す。
	Default bool `json:"default"`

	value  func(Day) any
	format func(Day) string // スカラーの列だけが持つ

	// 配列の列だけが持つ。テーブルでは 1 要素 1 行に展開する。
	itemHeader []string
	items      func(Day) [][]string
}

// Value は d から JSON にそのまま載せられる値を取り出す。
// 数値は json.Number で返して、decimal の精度を float64 に落とさない。
func (f Field) Value(d Day) any { return f.value(d) }

// Format は d の値をターミナルのテーブル向けに整形する。配列の列は空文字。
func (f Field) Format(d Day) string {
	if f.format == nil {
		return ""
	}
	return f.format(d)
}

// IsArray は 1 日に複数の要素を持つ列か。
func (f Field) IsArray() bool { return f.items != nil }

// ItemHeader は配列の列をテーブルに展開するときの列名。
func (f Field) ItemHeader() []string { return f.itemHeader }

// Items は配列の列の要素を、ItemHeader の並びで整形した行にする。
func (f Field) Items(d Day) [][]string {
	if f.items == nil {
		return nil
	}
	return f.items(d)
}

// registry は定義済みの field。並び順はテーブル出力の列順にもなる。
var registry = []Field{
	{
		Name:        "date",
		Type:        "date",
		Description: "対象日（YYYY-MM-DD）",
		Sources:     []Source{},
		Default:     true,
		value:       func(d Day) any { return d.Date.Format("2006-01-02") },
		format:      func(d Day) string { return d.Date.Format("2006-01-02") },
	},
	{
		Name:        "pv",
		Type:        "integer",
		Unit:        "views",
		Description: "GA4 の screenPageViews 合計",
		Sources:     []Source{SourceGA4PV},
		Default:     true,
		value:       func(d Day) any { return num(d.PV) },
		format:      func(d Day) string { return decimalfmt.DecimalCommaf(d.PV, 0) },
	},
	{
		Name:        "cost_usd",
		Type:        "number",
		Unit:        "USD",
		Description: "Vercel の日次コスト（EffectiveCost 合計、PROJECT_IDS で絞り込み、小数第 6 位で丸め）",
		Sources:     []Source{SourceVercel},
		Default:     true,
		value:       func(d Day) any { return num(d.CostUSD.Round(6)) },
		format:      func(d Day) string { return decimalfmt.DecimalCommaf(d.CostUSD, 4) },
	},
	{
		Name:        "cost_jpy",
		Type:        "number",
		Unit:        "JPY",
		Description: "cost_usd を当日の USD/JPY で換算した値（小数第 2 位で丸め）",
		Sources:     []Source{SourceVercel, SourceFX},
		Default:     true,
		value:       func(d Day) any { return num(d.CostJPY.Round(2)) },
		format:      func(d Day) string { return decimalfmt.DecimalCommaf(d.CostJPY, 2) },
	},
	{
		Name:        "cost_per_pv_jpy",
		Type:        "number",
		Unit:        "JPY",
		Description: "cost_jpy / pv（小数第 6 位で丸め）。pv が 0 の日は 0",
		Sources:     []Source{SourceGA4PV, SourceVercel, SourceFX},
		Default:     true,
		value:       func(d Day) any { return num(d.CostPerPVJPY.Round(6)) },
		format:      func(d Day) string { return decimalfmt.DecimalCommaf(d.CostPerPVJPY, 4) },
	},
	{
		Name:        "usdjpy",
		Type:        "number",
		Unit:        "JPY",
		Description: "USD/JPY レート（Frankfurter）",
		Sources:     []Source{SourceFX},
		Default:     true,
		value:       func(d Day) any { return num(d.USDJPY) },
		format:      func(d Day) string { return decimalfmt.DecimalCommaf(d.USDJPY, 2) },
	},
	{
		Name:        "top_pages",
		Type:        "array",
		Description: "当日のアクセス上位ページ [{path, views}]。件数は --top-pages",
		Sources:     []Source{SourceGA4TopPages},
		value:       topPagesValue,
		itemHeader:  []string{"page_path", "page_views"},
		items:       topPagesItems,
	},
	{
		Name:        "cost_by_service",
		Type:        "array",
		Unit:        "USD",
		Description: "当日の Vercel サービス別コスト [{service, cost_usd}]（降順）",
		Sources:     []Source{SourceVercel},
		value:       costByServiceValue,
		itemHeader:  []string{"service", "service_cost_usd"},
		items:       costByServiceItems,
	},
}

// Defaults は --fields 省略時の field。
func Defaults() []Field {
	var out []Field
	for _, f := range registry {
		if f.Default {
			out = append(out, f)
		}
	}
	return out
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

func num(d decimal.Decimal) json.Number { return json.Number(d.String()) }

type topPage struct {
	Path  string `json:"path"`
	Views int64  `json:"views"`
}

func topPagesValue(d Day) any {
	out := make([]topPage, len(d.TopPages))
	for i, p := range d.TopPages {
		out[i] = topPage{Path: p.PagePath, Views: p.Views}
	}
	return out
}

func topPagesItems(d Day) [][]string {
	out := make([][]string, len(d.TopPages))
	for i, p := range d.TopPages {
		out[i] = []string{p.PagePath, decimalfmt.DecimalCommaf(decimal.NewFromInt(p.Views), 0)}
	}
	return out
}

type serviceCost struct {
	Service string      `json:"service"`
	CostUSD json.Number `json:"cost_usd"`
}

func costByServiceValue(d Day) any {
	out := make([]serviceCost, len(d.CostByService))
	for i, c := range d.CostByService {
		out[i] = serviceCost{Service: c.ServiceName, CostUSD: num(c.EffectiveCost.Round(6))}
	}
	return out
}

func costByServiceItems(d Day) [][]string {
	out := make([][]string, len(d.CostByService))
	for i, c := range d.CostByService {
		out[i] = []string{c.ServiceName, decimalfmt.DecimalCommaf(c.EffectiveCost, 4)}
	}
	return out
}
