/** Copied from testdata/motion by pack-reasons.mjs. Do not change it here. */
export const REASONS = Object.freeze({
  "clock_off": {
    "ja": "動きは似ていますが、端末の時計が示す時刻と合いません。別の回のファイルが混ざっていなければ、どの端末も時計を自動で合わせる設定にして、撮り直してください",
    "en": "The movements are alike, but not at the times that the clocks of the phones show. If no file is from another take, let every phone set its clock by the network and record again."
  },
  "clocks_apart": {
    "ja": "端末の時計のずれが大きすぎます。通信の安定した場所で、つなぎ直してください",
    "en": "The clocks of the phones are too far apart. Connect them again where the network is stable."
  },
  "clocks_own": {
    "ja": "端末どうしで時計を合わせていない記録です。どの瞬間が同じかを、動きから求める必要があります",
    "en": "These phones never compared their clocks. Which moments belong together has to be found from the movement."
  },
  "few_cameras": {
    "ja": "カメラが2台以上必要です",
    "en": "At least two cameras are needed."
  },
  "few_pictures": {
    "ja": "1秒あたりのコマ数が少なすぎる端末があります。明るい場所で、ほかのアプリを閉じて撮り直すか、別の端末を使ってください",
    "en": "One phone delivered too few pictures a second. Record again where there is more light and with other apps closed, or use another phone."
  },
  "large_error": {
    "ja": "位置の誤差が大きすぎます。カメラの角度を広げるか、近づけてください",
    "en": "The places of the joints are too uncertain. Move the cameras further apart around the person, or closer."
  },
  "leveled_by_body": {
    "ja": "どの端末も傾きを測れていません。上下は体の姿勢から推定したため、全体が少し傾いていることがあります",
    "en": "No phone could measure how it is tilted. Up was guessed from the body, so everything may lean a little."
  },
  "little_measured": {
    "ja": "2台以上で測れた関節が少なすぎます。全身が入る位置まで下がってください",
    "en": "Too few joints were seen by two cameras. Step back until the whole body fits."
  },
  "little_seen": {
    "ja": "同じ瞬間を確かめるには、全台に映った動きが足りません。どの端末にも全身が映るように置き、もう少し長く動いてください",
    "en": "The phones saw too little of the same movement to be sure which moments belong together. Place each where it sees the whole body, and move for longer."
  },
  "many_cameras": {
    "ja": "カメラは6台までです",
    "en": "No more than six cameras can be used."
  },
  "mirror_along": {
    "ja": "カメラが鏡の面に沿いすぎていて、像が本人とほぼ同じ向きに見えます。端末を鏡から離し、鏡を斜めに見る位置へ置いてください。目安は鏡から3m、本人の横へ3mです",
    "en": "The phone looks along the mirror, so the reflection shows almost the same side of the person. Move the phone away from the mirror wall, to where it looks at the mirror at an angle: about 3 m from the mirror and 3 m to the side of the person."
  },
  "mirror_angle": {
    "ja": "鏡を見る角度が浅すぎるか正面に近すぎるため、奥行きの精度が下がっています",
    "en": "The phone looks along the mirror or straight at it, so depth is less accurate."
  },
  "mirror_exchanged": {
    "ja": "本人と鏡の像が逆の順で届いたため、入れ替えて計算しました",
    "en": "The person and the reflection came the other way round and were exchanged."
  },
  "mirror_flipped": {
    "ja": "鏡の像が、鏡に映った姿に見えません。2枚の鏡が並ぶ角を避けて撮ってください。プログラムから渡すときは、画像や位置を左右反転させないでください",
    "en": "The reflection does not look like one. Stay away from corners where two mirrors meet. Programs have to pass pictures and places as they are, not flipped."
  },
  "mirror_mixed": {
    "ja": "記録の一部で、本人と鏡の像が入れ替わって届きました。その部分を元に戻して計算しています",
    "en": "For a part of the recording the person and the reflection came exchanged. That part was put right."
  },
  "mirror_order": {
    "ja": "鏡に近すぎて、本人と鏡の像の区別がつきません。鏡から1歩以上離れて撮ってください",
    "en": "The person is too close to the mirror to be told apart from the reflection. Stand at least one step away from it."
  },
  "mirror_short": {
    "ja": "撮れている時間が短すぎます。本人と鏡の像が両方映っている所で、3秒以上撮ってください",
    "en": "The recording is too short. Record at least three seconds while the person and the reflection are both in the picture."
  },
  "mirror_sides": {
    "ja": "左右の見分けがつきません。別の人が映らないようにして鏡から1歩以上離れ、本人か鏡の像の全身が正面か背中から映る位置へ端末を動かしてください",
    "en": "Left and right cannot be told apart. Let nobody else be in the picture, stand at least one step away from the mirror, and move the phone to where it sees the person or the reflection from the front or the back."
  },
  "mirror_straight": {
    "ja": "カメラが鏡の正面を向きすぎていて、奥行きが測れません。端末を横へ動かし、鏡を斜めに見る位置へ置いてください。目安は鏡から3m、本人の横へ3mです",
    "en": "The phone looks straight at the mirror, so depth cannot be measured. Move it to the side, to where it looks at the mirror at an angle: about 3 m from the mirror and 3 m to the side of the person."
  },
  "mirror_unfit": {
    "ja": "鏡の像が本人と合いません。平らな鏡か、端末が途中で動いていないか、別の人が映っていないか確かめてください",
    "en": "The reflection does not fit the person. Check that the mirror is flat, that the phone did not move and that nobody else is in the picture."
  },
  "movement_alone": {
    "ja": "どの瞬間が同じかは、時計で確かめられず、動きだけから求めました。同じ動きを何度も撮った場合は、全部が同じ回のファイルか確かめてください",
    "en": "No clock could confirm which moments belong together; the movement alone told. If the same movement was recorded several times, check that all files are from the same take."
  },
  "narrow_angle": {
    "ja": "カメラ同士の角度が小さく、奥行きの精度が下がっています",
    "en": "The cameras stand close together, so depth is less accurate."
  },
  "no_feet": {
    "ja": "足が2台以上に映っていないため、床の高さが決まりません。足元まで入るように置いてください",
    "en": "Fewer than two cameras saw the feet, so the floor is unknown. Place them so that they see the feet."
  },
  "no_level": {
    "ja": "どの端末も傾きを測れていません。1台以上で「モーションと画面の向き」の利用を許可して、撮り直してください",
    "en": "No phone could measure how it is tilted. Allow access to motion and orientation on at least one and record again."
  },
  "no_places": {
    "ja": "カメラの位置関係を求められません。全身が2台以上に映っているか確認してください",
    "en": "It is not possible to tell where the cameras stand. Check that at least two of them see the whole body."
  },
  "no_sides": {
    "ja": "左右の見分けがつきません。別の人を追っている端末がなければ、全身が正面か背中から映る位置へ1台を動かしてください",
    "en": "Left and right cannot be told apart. If no phone followed somebody else, move one to where it sees the whole body from the front or the back."
  },
  "not_together": {
    "ja": "全台がいっしょに撮った動きが、4秒以上見つかりません。全台で撮り始めてから、全身が映るように動き、動き終わってから全台を止めてください",
    "en": "No four seconds of movement were found that all phones recorded together. Start all phones first, move where they see the whole body, and stop them afterwards."
  },
  "one_clock_off": {
    "ja": "1台は、動きは似ていますが、時計がほかの端末と違う時刻を示すため使いませんでした。同じ回のファイルなら、時計を自動で合わせる設定にして撮り直してください",
    "en": "One phone was not used: its movement is like that of the others, but its clock showed another time. If its file is from the same take, let it set its clock by the network and record again."
  },
  "one_left_out": {
    "ja": "1台は、ほかの端末と見え方が合わないため使いませんでした。途中で動いたか、別の人を追った可能性があります",
    "en": "One phone did not fit the others and was not used. It may have been moved or have followed somebody else."
  },
  "one_odd_rest_short": {
    "ja": "1台の見え方が合わず、残りの端末だけでは足りません。途中で動いたか、別の人を追った可能性があります",
    "en": "One phone does not fit, and the others are not enough. It may have been moved or have followed somebody else."
  },
  "one_other_rest_short": {
    "ja": "1台はほかの端末と同じ時間の動きが見つからず、残りの端末だけでは足りません。全台がいっしょに撮った記録がそろっているか確かめてください",
    "en": "One phone did not record at the same time as the others, and these are not enough. Check that all files are from the same take."
  },
  "one_other_time": {
    "ja": "1台は、ほかの端末と同じ時間の動きが見つからないため使いませんでした。別の時間に撮ったか、別の人を追った可能性があります",
    "en": "One phone was not used, because nothing was found that it recorded at the same time as the others. It may have recorded at another time or followed somebody else."
  },
  "other_time": {
    "ja": "端末の時計では、全台が同じ時間に撮っていません。別の回のファイルが混ざっていないか、時計が大きくずれた端末がないかを確かめてください",
    "en": "By their own clocks, the phones did not record at the same time. Check that no file is from another take, and that every phone sets its clock by the network."
  },
  "person_cut": {
    "ja": "本人の全身が映っている時間が足りません。足元まで入る位置まで端末を離してください",
    "en": "The whole person was not seen for long enough. Move the phone back until the feet are in the picture."
  },
  "phone_moved": {
    "ja": "記録の途中で端末が動きました。固定してから、撮り直してください",
    "en": "A phone was moved during the recording. Fix it in place and record again."
  },
  "rarely_whole": {
    "ja": "全身が2台以上に映っている時間が足りません",
    "en": "At least two cameras have to see the whole body for longer."
  },
  "reflection_cut": {
    "ja": "鏡に映った全身が見えている時間が足りません。膝より下から映る鏡を使い、本人は鏡の、端末から遠い側の端の前に立ってください",
    "en": "The whole reflection was not seen for long enough. Use a mirror that begins below the knee, and stand in front of its end that is farther from the phone."
  },
  "reflection_small": {
    "ja": "鏡に映った体が小さすぎます。端末と本人が鏡に近づくか、画質を上げてください",
    "en": "The reflection is too small. Bring the phone and the person closer to the mirror, or record larger pictures."
  },
  "same_again": {
    "ja": "似た動きが何度もあり、端末どうしの時刻を1つに決められません。全台で撮り始めたら、まず1回だけ高く跳んでから、動いてください",
    "en": "The movement looks the same at several times, so it is not clear which moments belong together. When all phones have begun to record, jump high once before anything else."
  },
  "same_view": {
    "ja": "カメラ同士の角度が小さすぎます。1台を真横の位置へ動かしてください",
    "en": "The cameras see the person from almost the same side. Move one of them a quarter of the way around."
  },
  "short_overlap": {
    "ja": "同時に撮れている時間が1秒未満です。全台を同時に動かしてください",
    "en": "The phones recorded together for less than a second. Let all of them record at the same time."
  },
  "size_unknown": {
    "ja": "身長が未入力のため、大きさは目安です",
    "en": "The height was not given, so the size is only a guess."
  },
  "two_shapes": {
    "ja": "この配置では形を1つに決められません。1台を真横の位置へ動かしてください",
    "en": "From these places the movement cannot be told apart from another one. Move one camera a quarter of the way around."
  },
  "upside_down": {
    "ja": "上下が逆に見えます。逆さの姿勢だけの記録は扱えません。体を起こした動きを入れて撮ってください",
    "en": "The person seems to be upside down all the time. Record a movement that is upright at least in part."
  },
  "views_differ": {
    "ja": "カメラ同士の見え方が一致しません。途中で端末が動いたか、別の人を追っています",
    "en": "The cameras do not agree. One was moved during the recording or followed somebody else."
  },
  "body_unseen": {
    "ja": "どちらかの体が写っていない時間がありました。その間のことは分かりません",
    "en": "One of the two was not seen for a part of the time. Nothing can be told about it."
  },
  "ends_unseen": {
    "ja": "手先・足先・頭のどれかは測れていません。そこに差があるかどうかは分かりません",
    "en": "Hands, feet or head were hardly measured. Whether they differ cannot be told."
  },
  "joints_unseen": {
    "ja": "腕や脚に、十分に測れなかった関節があります。その関節については、差があるかどうか分かりません",
    "en": "Some joints of the arms or legs were not measured well enough. Whether they differ cannot be told."
  },
  "little_compared": {
    "ja": "両方の記録で測れた部分が少なく、違いがあるかどうかは分かりません",
    "en": "Too little of the body was measured in both recordings. Whether they differ cannot be told."
  },
  "mirrored": {
    "ja": "左右が逆の動きです。手本と同じ側の手足で動いて、撮り直してください",
    "en": "One movement is the mirror image of the other. Record it again with the same side as the teacher."
  },
  "nothing_larger": {
    "ja": "比べられた範囲では、測定の誤差より大きい差は見つかりませんでした。それより小さい差があるかどうかは分かりません",
    "en": "In what was compared, no difference was larger than the error of measurement. Whether there are smaller ones cannot be told."
  },
  "other_movement": {
    "ja": "2つの動きが違いすぎて、どの瞬間とどの瞬間を比べるべきか決められません。同じ動きの記録か確認してください",
    "en": "The two movements are too different to tell which moments belong together. Check that both recordings show the same movement."
  },
  "over_a_minute": {
    "ja": "比べられるのは1分までの記録です。短く切り出してください",
    "en": "Movements of up to one minute can be compared. Cut out a shorter part."
  },
  "part_only": {
    "ja": "同じ動きが見つかったのは一部だけです。残りは比べていません",
    "en": "The same movement was found in only a part of the recordings. The rest was not compared."
  },
  "too_short": {
    "ja": "動きが短すぎるか、1秒あたりのコマ数が少なすぎて比べられません。1秒以上、毎秒10コマ以上の記録を使ってください",
    "en": "A movement is too short or has too few poses per second to be compared. Use at least one second and ten poses per second."
  },
  "too_uncertain": {
    "ja": "位置のずれが大きすぎる記録です。違いを見分けられないので比べません",
    "en": "The places in one of the recordings can be so far off that no difference could be told."
  }
});
