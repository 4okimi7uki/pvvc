package ui

import "github.com/fatih/color"

var (
	Red        = color.New(color.FgRed).SprintfFunc()
	Blue       = color.New(color.FgBlue).SprintfFunc()
	Green      = color.RGB(67, 219, 88).SprintfFunc()
	DeepTeal   = color.RGB(43, 119, 119).SprintfFunc()
	Yellow     = color.RGB(255, 219, 76).SprintfFunc()
	Mastered   = color.RGB(208, 175, 76).SprintfFunc()
	Lime       = color.RGB(37, 198, 168).SprintfFunc()
	LimeYellow = color.RGB(202, 234, 119).SprintfFunc()
	MossGray   = color.RGB(96, 94, 82).SprintfFunc()
	LightGray  = color.RGB(85, 85, 85).SprintfFunc()
)
var (
	Bold = color.New(color.Bold).SprintFunc()
)

// Header は一覧の見出し（グレー + 下線）。
// ANSI の bright black はテーマによって白っぽく出るので、区切り線（MossGray）と同じ RGB で指定する。
var Header = color.RGB(96, 94, 82).Add(color.Underline).SprintFunc()
