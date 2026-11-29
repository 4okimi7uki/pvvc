package ui

import (
	"os"

	"golang.org/x/term"
)

// IsTerminal は f が端末に繋がっているか。
// パイプやファイル、エージェントのサブプロセスでは false になる。
func IsTerminal(f *os.File) bool {
	return term.IsTerminal(int(f.Fd()))
}
