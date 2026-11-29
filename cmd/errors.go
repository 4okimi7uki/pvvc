package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/4okimi7uki/pvvc/internal/ui"
)

// 終了コード。エージェントやスクリプトが失敗の種類を見分けられるよう固定する。
const (
	exitOK      = 0
	exitRuntime = 1 // API・設定・出力などの実行時エラー
	exitUsage   = 2 // フラグや --fields / --format の指定ミス
)

// usageError は呼び出し側の指定ミス。exitUsage で終わる。
type usageError struct{ err error }

func (e usageError) Error() string { return e.err.Error() }
func (e usageError) Unwrap() error { return e.err }

func newUsageError(err error) error { return usageError{err: err} }

func exitCode(err error) int {
	if err == nil {
		return exitOK
	}
	var ue usageError
	if errors.As(err, &ue) {
		return exitUsage
	}
	return exitRuntime
}

// printError はエラーを w に出す。
// machine のときは {"error":{"code":..,"message":..}} の 1 行 JSON にする。
func printError(w io.Writer, err error, machine bool) {
	if !machine {
		_, _ = fmt.Fprintf(w, "%s %s\n", ui.Red("Error:"), err)
		return
	}
	code := "runtime"
	if exitCode(err) == exitUsage {
		code = "usage"
	}
	// HTML 向けのエスケープ（< を \u003c にするなど）は読みにくいだけなので切る。
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(map[string]any{
		"error": map[string]string{"code": code, "message": err.Error()},
	})
}

// writeJSON は v をインデント付きの JSON で書く。
func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
