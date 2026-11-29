package metrics

import (
	"reflect"
	"strings"
	"testing"

	"github.com/spf13/viper"
)

func TestResolve(t *testing.T) {
	got, err := Resolve([]string{"pv", " date ", "pv", ""})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"pv", "date"}; !reflect.DeepEqual(names(got), want) {
		t.Errorf("Resolve() = %v, want %v", names(got), want)
	}
}

func TestResolveEmptyMeansAll(t *testing.T) {
	got, err := Resolve(nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(registry) {
		t.Errorf("Resolve(nil) = %d 件、期待は全 %d 件", len(got), len(registry))
	}
}

func TestResolveUnknown(t *testing.T) {
	_, err := Resolve([]string{"pv", "nope"})
	if err == nil {
		t.Fatal("未知の field でエラーにならない")
	}
	if !strings.Contains(err.Error(), "nope") || !strings.Contains(err.Error(), "cost_usd") {
		t.Errorf("エラーに未知の名前と候補が含まれていない: %v", err)
	}
}

// 要求した field に必要な Source だけが選ばれること。
// ここが崩れると、pv だけ欲しいのに Vercel / FX まで叩くことになる。
func TestSourcesOf(t *testing.T) {
	tests := []struct {
		fields []string
		want   map[Source]bool
	}{
		{[]string{"date"}, map[Source]bool{}},
		{[]string{"date", "pv"}, map[Source]bool{SourceGA4PV: true}},
		{[]string{"cost_jpy"}, map[Source]bool{SourceVercel: true, SourceFX: true}},
		{[]string{"cost_per_pv_jpy"}, map[Source]bool{SourceGA4PV: true, SourceVercel: true, SourceFX: true}},
		{[]string{"top_pages", "cost_by_service"}, map[Source]bool{SourceGA4TopPages: true, SourceVercel: true}},
	}
	for _, tt := range tests {
		t.Run(strings.Join(tt.fields, ","), func(t *testing.T) {
			fs, err := Resolve(tt.fields)
			if err != nil {
				t.Fatal(err)
			}
			if got := SourcesOf(fs); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("SourcesOf() = %v, want %v", got, tt.want)
			}
		})
	}
}

// 使わない API の認証情報は要求しないこと。
func TestValidateOnlyNeededSources(t *testing.T) {
	v := viper.New()
	v.Set("vercel.token", "x")
	f := NewFetcher(v, false)

	if err := f.validate(map[Source]bool{SourceVercel: true, SourceFX: true}); err != nil {
		t.Errorf("GA4 を使わないのに GA4 の設定を要求された: %v", err)
	}
	err := f.validate(map[Source]bool{SourceGA4PV: true})
	if err == nil || !strings.Contains(err.Error(), "GA4 property ID") {
		t.Errorf("GA4 の設定不足がエラーにならない: %v", err)
	}
}
