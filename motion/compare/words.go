package compare

import "github.com/Hosi121/rangle/motion"

// CodeCompare is the code of every refusal of this package.
const CodeCompare = "not_comparable"

// Reasons lists everything a comparison can tell people besides its findings, as
// motion.Reasons does for the solver. No key is in both. A copy for programs in
// other languages is testdata/motion/compare-reasons.json.
var Reasons = map[string]motion.Words{
	"too_short": {Code: CodeCompare, Japanese: "動きが短すぎるか、1秒あたりのコマ数が少なすぎて比べられません。1秒以上、毎秒10コマ以上の記録を使ってください",
		English: "A movement is too short or has too few poses per second to be compared. Use at least one second and ten poses per second."},
	"other_movement": {Code: CodeCompare, Japanese: "2つの動きが違いすぎて、どの瞬間とどの瞬間を比べるべきか決められません。同じ動きの記録か確認してください",
		English: "The two movements are too different to tell which moments belong together. Check that both recordings show the same movement."},
	"mirrored": {Code: CodeCompare, Japanese: "左右が逆の動きです。手本と同じ側の手足で動いて、撮り直してください",
		English: "One movement is the mirror image of the other. Record it again with the same side as the teacher."},

	// Notes on comparisons that can be used.
	"nothing_larger": {Japanese: "測定の誤差より大きい差は見つかりませんでした。それより小さい差があるかどうかは分かりません",
		English: "No difference was larger than the error of measurement. Whether there are smaller ones cannot be told."},
	"part_only": {Japanese: "同じ動きが見つかったのは一部だけです。残りは比べていません",
		English: "The same movement was found in only a part of the recordings. The rest was not compared."},
	"joints_unseen": {Japanese: "十分に測れなかった関節があります。その関節については、差があるかどうか分かりません",
		English: "Some joints were not measured well enough. Whether they differ cannot be told."},
}

func problem(reason string) *motion.Problem {
	return &motion.Problem{Code: Reasons[reason].Code, Reason: reason, Message: Reasons[reason].Japanese}
}
