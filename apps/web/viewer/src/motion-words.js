import { JOINT } from './motion-codec.js';

/**
 * Everything the player shows or says. Another language is an object with the same keys;
 * what it leaves out stays Japanese. Words in braces are filled in and have to stay.
 *
 * "Left" and "right" always mean those of the body that is shown, never of the screen.
 */
export const PLAYER_WORDS = Object.freeze({
  // The language itself, as in <html lang>. It decides how numbers are written and how a screen reader pronounces the rest.
  lang: 'ja',
  // Buttons that turn the figure, and what a screen reader says for them. They are written in a row, so keep them short.
  views: '見る角度', front: '正面', left: '左', right: '右', back: '背面', top: '真上',
  seeFront: '正面から見る', seeLeft: '左から見る', seeRight: '右から見る', seeBack: '背面から見る', seeTop: '真上から見る',
  // What the colours of the limbs and the hatching mean.
  legendLeft: '左', legendRight: '右', legendEstimated: '推定',
  play: '再生', pause: '停止', stepBack: '1コマ戻る', stepForward: '1コマ進む',
  speed: '速さ', speed1: '標準', speed2: '1/2', speed4: '1/4', speed10: '1/10',
  trails: '軌跡', showTrails: '手足の軌跡を表示',
  // The name of the time line, how a moment on it is read aloud, and how the clock writes it.
  time: '時刻', seconds: '{time}秒', clock: '{time}秒',
  // Read aloud. {ctrl} is "Ctrl+" where the wheel alone scrolls the page, and nothing elsewhere.
  figure: '動きを表す人形。ドラッグ、または上下とShift+左右の矢印キーで向き、{ctrl}ホイールまたは+と-のキーで大きさ、左右の矢印キーで時刻を変えます',
  // Why there is no figure to see, and the button that tries again.
  blind: 'この端末では立体表示を使えません。ブラウザを更新するか、別の端末で開いてください。', lost: '図を表示できなくなりました。', again: 'もう一度表示する',
  // Said by <rangle-motion>, which fetches files itself.
  loading: '読み込んでいます', unreachable: 'この動きを読み込めませんでした。', unreadable: 'この動きのデータは再生できません。',
  // The name beside the ring, and how it says that the joint was not measured.
  estimated: '{joint}（推定）',
  head: '頭', nose: '顔の向き', leftShoulder: '左肩', rightShoulder: '右肩', leftElbow: '左ひじ', rightElbow: '右ひじ', leftWrist: '左手首', rightWrist: '右手首',
  leftHand: '左手', rightHand: '右手', leftHip: '左股関節', rightHip: '右股関節', leftKnee: '左ひざ', rightKnee: '右ひざ', leftAnkle: '左足首', rightAnkle: '右足首',
  leftHeel: '左かかと', rightHeel: '右かかと', leftToe: '左つま先', rightToe: '右つま先',
});

/** Keys of the joints, in the order of the files. */
export const JOINT_NAMES = Object.keys(JOINT);
/** The number of a joint that is called leftElbow here or left_elbow in the Go package; 20 for "hips", their middle, and -1 for a name that nobody knows. */
export const jointNumber = name => [...JOINT_NAMES, 'hips'].indexOf(name.replace(/_(\w)/g, (_, c) => c.toUpperCase()));

/** Puts values in the place of words in braces. */
export const fill = (text, values) => text.replace(/\{(\w+)\}/g, (all, name) => values[name] ?? all);
