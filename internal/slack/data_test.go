package slack

import (
	"reflect"
	"testing"

	rep "github.com/4okimi7uki/pvvc/v2/internal/report"
)

func TestToLinkedRowst(t *testing.T) {
	got := toLinkedRows(formattedSmampleTopPages, "https://example.com")
	want := []rep.Row{
		{Label: "<https://example.com/|/>", Value: "5,000"},
		{Label: "<https://example.com/blog|/blog>", Value: "2,500"},
		{Label: "<https://example.com/about|/about>", Value: "1,200"},
		{Label: "<https://example.com/contact|/contact>", Value: "800"},
		{Label: "<https://example.com/pricing|/pricing>", Value: "600"},
	}

	if !reflect.DeepEqual(want, got) {
		t.Errorf("got %q, want %q", got, want)
	}
}
