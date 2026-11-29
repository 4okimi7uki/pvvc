package pvvcsdk

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestReadSinkInput(t *testing.T) {
	in, err := ReadSinkInput(strings.NewReader(`{
		"protocol": 1,
		"sink": {"name": "mail", "arg": "ops@example.com"},
		"analysis": null,
		"data": {"from": "2026-11-27", "to": "2026-11-28", "fields": ["date", "pv"],
		         "days": [{"date": "2026-11-27", "pv": 1197570}]}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if in.Sink.Name != "mail" || in.Sink.Arg != "ops@example.com" || in.Analysis != nil {
		t.Errorf("sink / analysis が読めていない: %+v", in)
	}

	var pv json.Number
	if err := in.Data.Days[0].Decode("pv", &pv); err != nil || pv.String() != "1197570" {
		t.Errorf("pv = %v, %v", pv, err)
	}
	if err := in.Data.Days[0].Decode("cost_usd", new(json.Number)); !errors.Is(err, ErrNoField) {
		t.Errorf("無い field で ErrNoField にならない: %v", err)
	}
}

func TestReadSinkInputProtocolMismatch(t *testing.T) {
	_, err := ReadSinkInput(strings.NewReader(`{"protocol": 2}`))
	if err == nil || !strings.Contains(err.Error(), "protocol 2") {
		t.Errorf("違う protocol がエラーにならない: %v", err)
	}
}

func TestGetRequiresPVVCBin(t *testing.T) {
	t.Setenv(EnvBin, "")
	if _, err := Get(t.Context(), []string{"pv"}); err == nil {
		t.Error("PVVC_BIN が無いのにエラーにならない")
	}
}
