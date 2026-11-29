// Package output は Dataset / field 定義を各フォーマットで書き出す。
// json / ndjson / csv はエージェントやスクリプト向け、table は人間向け。
package output

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/4okimi7uki/pvvc/internal/metrics"
	"github.com/4okimi7uki/pvvc/internal/report"
)

type Format string

const (
	FormatTable  Format = "table"
	FormatJSON   Format = "json"
	FormatNDJSON Format = "ndjson"
	FormatCSV    Format = "csv"
)

var formats = []Format{FormatTable, FormatJSON, FormatNDJSON, FormatCSV}

// Formats は使えるフォーマットの一覧。
func Formats() []Format { return append([]Format(nil), formats...) }

// ParseFormat は --format の値を解釈する。空なら fallback。
func ParseFormat(s string, fallback Format) (Format, error) {
	if s == "" {
		return fallback, nil
	}
	for _, f := range formats {
		if string(f) == s {
			return f, nil
		}
	}
	names := make([]string, len(formats))
	for i, f := range formats {
		names[i] = string(f)
	}
	return "", fmt.Errorf("unknown format: %s (available: %s)", s, strings.Join(names, ", "))
}

// datasetJSON は json フォーマットの外枠。
// days の各要素は field の並び順どおりにキーを出したいので record で組む。
type datasetJSON struct {
	From   string   `json:"from"`
	To     string   `json:"to"`
	Fields []string `json:"fields"`
	Days   []record `json:"days"`
}

// record はキー順を保ったまま JSON オブジェクトにする 1 日ぶんの値。
type record struct {
	fields []metrics.Field
	day    metrics.Day
}

func (r record) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, f := range r.fields {
		if i > 0 {
			buf.WriteByte(',')
		}
		k, err := json.Marshal(f.Name)
		if err != nil {
			return nil, err
		}
		v, err := json.Marshal(f.Value(r.day))
		if err != nil {
			return nil, err
		}
		buf.Write(k)
		buf.WriteByte(':')
		buf.Write(v)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

func records(ds *metrics.Dataset) []record {
	out := make([]record, len(ds.Days))
	for i, d := range ds.Days {
		out[i] = record{fields: ds.Fields, day: d}
	}
	return out
}

func newDatasetJSON(ds *metrics.Dataset) datasetJSON {
	names := make([]string, len(ds.Fields))
	for i, f := range ds.Fields {
		names[i] = f.Name
	}
	return datasetJSON{
		From:   ds.From.Format("2006-01-02"),
		To:     ds.To.Format("2006-01-02"),
		Fields: names,
		Days:   records(ds),
	}
}

// WriteDataset は ds を format で w に書く。
func WriteDataset(w io.Writer, format Format, ds *metrics.Dataset) error {
	switch format {
	case FormatJSON:
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(newDatasetJSON(ds))

	case FormatNDJSON:
		enc := json.NewEncoder(w)
		for _, r := range records(ds) {
			if err := enc.Encode(r); err != nil {
				return err
			}
		}
		return nil

	case FormatCSV:
		cw := csv.NewWriter(w)
		header := make([]string, len(ds.Fields))
		for i, f := range ds.Fields {
			header[i] = f.Name
		}
		if err := cw.Write(header); err != nil {
			return err
		}
		for _, d := range ds.Days {
			row := make([]string, len(ds.Fields))
			for i, f := range ds.Fields {
				cell, err := csvCell(f.Value(d))
				if err != nil {
					return err
				}
				row[i] = cell
			}
			if err := cw.Write(row); err != nil {
				return err
			}
		}
		cw.Flush()
		return cw.Error()

	case FormatTable:
		report.WriteTableFn(w, tableRows(ds), report.StrLen)
		return nil
	}
	return fmt.Errorf("unsupported format: %s", format)
}

// tableRows は ds をテーブルの行にする。
// 配列の列は要素ごとに 1 行へ展開し、スカラーの列はその日の先頭行にだけ出す。
// 配列の列が複数あるときは横に並べ、行数は要素数が最も多い列に合わせる。
func tableRows(ds *metrics.Dataset) [][]string {
	var header []string
	for _, f := range ds.Fields {
		if f.IsArray() {
			header = append(header, f.ItemHeader()...)
		} else {
			header = append(header, f.Name)
		}
	}
	rows := [][]string{header}

	for _, d := range ds.Days {
		items := make([][][]string, len(ds.Fields))
		n := 1
		for i, f := range ds.Fields {
			if f.IsArray() {
				items[i] = f.Items(d)
				n = max(n, len(items[i]))
			}
		}

		for line := range n {
			row := make([]string, 0, len(header))
			for i, f := range ds.Fields {
				if !f.IsArray() {
					cell := ""
					if line == 0 {
						cell = f.Format(d)
					}
					row = append(row, cell)
					continue
				}
				cells := make([]string, len(f.ItemHeader()))
				if line < len(items[i]) {
					copy(cells, items[i][line])
				}
				row = append(row, cells...)
			}
			rows = append(rows, row)
		}
	}
	return rows
}

// Analysis は analyze の JSON に載せる AI 分析の結果。
type Analysis struct {
	LLM   string `json:"llm"`
	Model string `json:"model"`
	Body  string `json:"body"`
}

// WriteAnalysis は AI 分析の結果と、分析に使ったデータ（ds.Fields の列）を JSON で w に書く。
func WriteAnalysis(w io.Writer, a Analysis, ds *metrics.Dataset) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(struct {
		Analysis Analysis    `json:"analysis"`
		Data     datasetJSON `json:"data"`
	}{a, newDatasetJSON(ds)})
}

// WriteSinkInput は外部の Sink に標準入力で渡す JSON を書く（形式は pvvcsdk.SinkInput）。
// a が nil なら analysis は null。data の列は ds.Fields。
func WriteSinkInput(w io.Writer, protocol int, name, arg string, a *Analysis, ds *metrics.Dataset) error {
	type sinkRef struct {
		Name string `json:"name"`
		Arg  string `json:"arg"`
	}
	return json.NewEncoder(w).Encode(struct {
		Protocol int         `json:"protocol"`
		Sink     sinkRef     `json:"sink"`
		Analysis *Analysis   `json:"analysis"`
		Data     datasetJSON `json:"data"`
	}{protocol, sinkRef{name, arg}, a, newDatasetJSON(ds)})
}

// csvCell は CSV の 1 セル。配列の列は JSON 文字列として埋め込む。
func csvCell(v any) (string, error) {
	switch v := v.(type) {
	case string:
		return v, nil
	case json.Number:
		return v.String(), nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// WriteFields は field 定義の一覧を format で w に書く。
// ndjson は 1 行 1 field、csv / table は配列の sources を "+" で連結する。
func WriteFields(w io.Writer, format Format, fields []metrics.Field) error {
	switch format {
	case FormatJSON:
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(fields)

	case FormatNDJSON:
		enc := json.NewEncoder(w)
		for _, f := range fields {
			if err := enc.Encode(f); err != nil {
				return err
			}
		}
		return nil

	case FormatCSV, FormatTable:
		rows := [][]string{{"name", "type", "unit", "default", "sources", "description"}}
		for _, f := range fields {
			srcs := make([]string, len(f.Sources))
			for i, s := range f.Sources {
				srcs[i] = string(s)
			}
			rows = append(rows, []string{
				f.Name, f.Type, f.Unit, fmt.Sprint(f.Default), strings.Join(srcs, "+"), f.Description,
			})
		}
		if format == FormatTable {
			report.WriteTableFn(w, rows, report.StrLen)
			return nil
		}
		cw := csv.NewWriter(w)
		if err := cw.WriteAll(rows); err != nil {
			return err
		}
		return cw.Error()
	}
	return fmt.Errorf("unsupported format: %s", format)
}
