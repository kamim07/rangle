package motion

// A Problem explains, to the person holding the phones, why a take cannot be
// used and what to change. Nothing is published when one is reported.
type Problem struct {
	Code string `json:"code"`
	// Reason is a key of Reasons and says more than Code. Programs that speak
	// another language than Message look their words up by it.
	Reason  string `json:"reason"`
	Message string `json:"message"`
}

func (p *Problem) Error() string { return p.Code + ": " + p.Message }

const (
	CodeCameras  = "too_few_cameras"
	CodeOverlap  = "too_little_overlap"
	CodeParallax = "cameras_too_close"
	CodeGeometry = "geometry_not_found"
	CodeFit      = "views_disagree"
	CodeCoverage = "body_not_covered"
	CodeError    = "error_too_large"
)

// Words are what people are told, in Japanese and in English.
type Words struct {
	Code     string `json:"code,omitempty"` // empty for a note on a usable take
	Japanese string `json:"ja"`
	English  string `json:"en"`
}

// Reasons lists everything the solver can tell people. The table in
// testdata/motion/reasons.json is a copy for programs in other languages.
var Reasons = map[string]Words{
	"few_cameras": {CodeCameras, "カメラが2台以上必要です",
		"At least two cameras are needed."},
	"many_cameras": {CodeCameras, "カメラは6台までです",
		"No more than six cameras can be used."},
	"clocks_apart": {CodeOverlap, "端末の時計のずれが大きすぎます。通信の安定した場所で、つなぎ直してください",
		"The clocks of the phones are too far apart. Connect them again where the network is stable."},
	"short_overlap": {CodeOverlap, "同時に撮れている時間が1秒未満です。全台を同時に動かしてください",
		"The phones recorded together for less than a second. Let all of them record at the same time."},
	"not_together": {CodeOverlap, "全台がいっしょに撮った動きが、3秒以上見つかりません。全台で撮り始めてから、全身が映るように動き、動き終わってから全台を止めてください",
		"No three seconds of movement were found that all phones recorded together. Start all phones first, move where they see the whole body, and stop them afterwards."},
	"same_again": {CodeOverlap, "似た動きが何度もあり、端末どうしの時刻を1つに決められません。全台で撮り始めたら、まず1回だけ高く跳んでから、動いてください",
		"The movement looks the same at several times, so it is not clear which moments belong together. When all phones have begun to record, jump high once before anything else."},
	"same_view": {CodeParallax, "カメラ同士の角度が小さすぎます。1台を真横の位置へ動かしてください",
		"The cameras see the person from almost the same side. Move one of them a quarter of the way around."},
	"two_shapes": {CodeParallax, "この配置では形を1つに決められません。1台を真横の位置へ動かしてください",
		"From these places the movement cannot be told apart from another one. Move one camera a quarter of the way around."},
	"no_sides": {CodeGeometry, "左右の見分けがつきません。別の人を追っている端末がなければ、全身が正面か背中から映る位置へ1台を動かしてください",
		"Left and right cannot be told apart. If no phone followed somebody else, move one to where it sees the whole body from the front or the back."},
	"no_places": {CodeGeometry, "カメラの位置関係を求められません。全身が2台以上に映っているか確認してください",
		"It is not possible to tell where the cameras stand. Check that at least two of them see the whole body."},
	"upside_down": {CodeGeometry, "上下が逆に見えます。逆さの姿勢だけの記録は扱えません。体を起こした動きを入れて撮ってください",
		"The person seems to be upside down all the time. Record a movement that is upright at least in part."},
	"phone_moved": {CodeFit, "記録の途中で端末が動きました。固定してから、撮り直してください",
		"A phone was moved during the recording. Fix it in place and record again."},
	"one_odd_rest_short": {CodeFit, "1台の見え方が合わず、残りの端末だけでは足りません。途中で動いたか、別の人を追った可能性があります",
		"One phone does not fit, and the others are not enough. It may have been moved or have followed somebody else."},
	"views_differ": {CodeFit, "カメラ同士の見え方が一致しません。途中で端末が動いたか、別の人を追っています",
		"The cameras do not agree. One was moved during the recording or followed somebody else."},
	"rarely_whole": {CodeCoverage, "全身が2台以上に映っている時間が足りません",
		"At least two cameras have to see the whole body for longer."},
	"no_feet": {CodeCoverage, "足が2台以上に映っていないため、床の高さが決まりません。足元まで入るように置いてください",
		"Fewer than two cameras saw the feet, so the floor is unknown. Place them so that they see the feet."},
	"little_measured": {CodeCoverage, "2台以上で測れた関節が少なすぎます。全身が入る位置まで下がってください",
		"Too few joints were seen by two cameras. Step back until the whole body fits."},
	"large_error": {CodeError, "位置の誤差が大きすぎます。カメラの角度を広げるか、近づけてください",
		"The places of the joints are too uncertain. Move the cameras further apart around the person, or closer."},
	"no_level": {CodeError, "どの端末も傾きを測れていません。1台以上で「モーションと画面の向き」の利用を許可して、撮り直してください",
		"No phone could measure how it is tilted. Allow access to motion and orientation on at least one and record again."},

	// The same for one phone and a mirror.
	"mirror_along": {CodeParallax, "カメラが鏡の面に沿いすぎていて、像が本人とほぼ同じ向きに見えます。端末を鏡から離し、鏡を斜めに見る位置へ置いてください。目安は鏡から3m、本人の横へ3mです",
		"The phone looks along the mirror, so the reflection shows almost the same side of the person. Move the phone away from the mirror wall, to where it looks at the mirror at an angle: about 3 m from the mirror and 3 m to the side of the person."},
	"mirror_straight": {CodeParallax, "カメラが鏡の正面を向きすぎていて、奥行きが測れません。端末を横へ動かし、鏡を斜めに見る位置へ置いてください。目安は鏡から3m、本人の横へ3mです",
		"The phone looks straight at the mirror, so depth cannot be measured. Move it to the side, to where it looks at the mirror at an angle: about 3 m from the mirror and 3 m to the side of the person."},
	"mirror_order": {CodeGeometry, "鏡に近すぎて、本人と鏡の像の区別がつきません。鏡から1歩以上離れて撮ってください",
		"The person is too close to the mirror to be told apart from the reflection. Stand at least one step away from it."},
	"mirror_sides": {CodeGeometry, "左右の見分けがつきません。別の人が映らないようにして鏡から1歩以上離れ、本人か鏡の像の全身が正面か背中から映る位置へ端末を動かしてください",
		"Left and right cannot be told apart. Let nobody else be in the picture, stand at least one step away from the mirror, and move the phone to where it sees the person or the reflection from the front or the back."},
	"mirror_unfit": {CodeFit, "鏡の像が本人と合いません。平らな鏡か、端末が途中で動いていないか、別の人が映っていないか確かめてください",
		"The reflection does not fit the person. Check that the mirror is flat, that the phone did not move and that nobody else is in the picture."},
	"mirror_flipped": {CodeGeometry, "鏡の像が、鏡に映った姿に見えません。2枚の鏡が並ぶ角を避けて撮ってください。プログラムから渡すときは、画像や位置を左右反転させないでください",
		"The reflection does not look like one. Stay away from corners where two mirrors meet. Programs have to pass pictures and places as they are, not flipped."},
	"mirror_short": {CodeOverlap, "撮れている時間が短すぎます。本人と鏡の像が両方映っている所で、3秒以上撮ってください",
		"The recording is too short. Record at least three seconds while the person and the reflection are both in the picture."},
	"person_cut": {CodeCoverage, "本人の全身が映っている時間が足りません。足元まで入る位置まで端末を離してください",
		"The whole person was not seen for long enough. Move the phone back until the feet are in the picture."},
	"reflection_cut": {CodeCoverage, "鏡に映った全身が見えている時間が足りません。膝より下から映る鏡を使い、本人は鏡の、端末から遠い側の端の前に立ってください",
		"The whole reflection was not seen for long enough. Use a mirror that begins below the knee, and stand in front of its end that is farther from the phone."},
	"reflection_small": {CodeError, "鏡に映った体が小さすぎます。端末と本人が鏡に近づくか、画質を上げてください",
		"The reflection is too small. Bring the phone and the person closer to the mirror, or record larger pictures."},

	// Notes on takes that can be used.
	"leveled_by_body": {"", "どの端末も傾きを測れていません。上下は体の姿勢から推定したため、全体が少し傾いていることがあります",
		"No phone could measure how it is tilted. Up was guessed from the body, so everything may lean a little."},
	"one_left_out": {"", "1台は、ほかの端末と見え方が合わないため使いませんでした。途中で動いたか、別の人を追った可能性があります",
		"One phone did not fit the others and was not used. It may have been moved or have followed somebody else."},
	"narrow_angle": {"", "カメラ同士の角度が小さく、奥行きの精度が下がっています",
		"The cameras stand close together, so depth is less accurate."},
	"mirror_exchanged": {"", "本人と鏡の像が逆の順で届いたため、入れ替えて計算しました",
		"The person and the reflection came the other way round and were exchanged."},
	"mirror_mixed": {"", "記録の一部で、本人と鏡の像が入れ替わって届きました。その部分を元に戻して計算しています",
		"For a part of the recording the person and the reflection came exchanged. That part was put right."},
	"mirror_angle": {"", "鏡を見る角度が浅すぎるか正面に近すぎるため、奥行きの精度が下がっています",
		"The phone looks along the mirror or straight at it, so depth is less accurate."},
	"size_unknown": {"", "身長が未入力のため、大きさは目安です",
		"The height was not given, so the size is only a guess."},
}

func problem(reason string) *Problem {
	return &Problem{Code: Reasons[reason].Code, Reason: reason, Message: Reasons[reason].Japanese}
}

func (r *Report) note(reason string) {
	r.Notes, r.Warnings = append(r.Notes, reason), append(r.Warnings, Reasons[reason].Japanese)
}
