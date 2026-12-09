package cmd

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// 引数の指定ミスがすべて終了コード 2 になること。
func TestUsageArgs(t *testing.T) {
	newTree := func() *cobra.Command {
		root := &cobra.Command{Use: "pvvc", RunE: func(*cobra.Command, []string) error { return nil }}
		group := &cobra.Command{Use: "extension"}
		group.AddCommand(
			&cobra.Command{Use: "install", Args: cobra.ExactArgs(1), RunE: func(*cobra.Command, []string) error { return nil }},
			&cobra.Command{Use: "list", RunE: func(*cobra.Command, []string) error { return nil }},
		)
		root.AddCommand(group, &cobra.Command{Use: "report", RunE: func(*cobra.Command, []string) error { return nil }})
		root.SilenceErrors, root.SilenceUsage = true, true
		usageArgs(root)
		return root
	}

	tests := []struct {
		args     []string
		wantCode int
		wantMsg  string
	}{
		{args: []string{"repot"}, wantCode: exitUsage, wantMsg: "Did you mean report?"},
		{args: []string{"extension", "lst"}, wantCode: exitUsage, wantMsg: `unknown command "lst" for "pvvc extension"`},
		{args: []string{"extension", "install"}, wantCode: exitUsage, wantMsg: "accepts 1 arg(s)"},
		{args: []string{"extension", "install", "a"}, wantCode: 0},
		{args: []string{"extension"}, wantCode: 0},
		{args: []string{"report"}, wantCode: 0},
		{args: nil, wantCode: 0},
	}
	for _, tt := range tests {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			root := newTree()
			root.SetArgs(tt.args)
			root.SetOut(&strings.Builder{})
			err := root.Execute()
			if got := exitCode(err); got != tt.wantCode {
				t.Fatalf("exitCode = %d, want %d (%v)", got, tt.wantCode, err)
			}
			if tt.wantMsg != "" && !strings.Contains(err.Error(), tt.wantMsg) {
				t.Errorf("err = %q, want %q", err, tt.wantMsg)
			}
		})
	}
}

// 知らないコマンドに -h が付いてもヘルプにせず、指定ミスにすること。
func TestCheckUnknownWithHelp(t *testing.T) {
	tests := []struct {
		args    []string
		wantErr bool
	}{
		{args: []string{"post", "slack", "-h"}, wantErr: true},
		{args: []string{"config", "foo", "--help"}, wantErr: true},
		{args: []string{"post"}},
		{args: []string{"-h"}},
		{args: []string{"get", "-h"}},
		{args: []string{"config", "set", "-h"}},
		{args: []string{"help", "get", "-h"}},
		{args: []string{"completion", "zsh", "-h"}},
	}
	for _, tt := range tests {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			err := checkUnknownWithHelp(tt.args)
			if tt.wantErr != (err != nil) {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if err != nil && exitCode(err) != exitUsage {
				t.Errorf("exitCode = %d, want %d", exitCode(err), exitUsage)
			}
		})
	}
}
