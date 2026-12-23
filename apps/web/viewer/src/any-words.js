import { learned, MORE } from './any-languages.js';
import { REASONS } from './any-reasons.js';
import { ENGINE_REASONS } from './engine.js';
import { JOINT } from './motion-codec.js';
import { fill, PLAYER_WORDS } from './motion-words.js';
import { PAIR_WORDS } from './motion-pair.js';
import { OFFLINE_REASONS } from './offline.js';

/**
 * Every word of anywhere.html, in Japanese and English. note is for whoever
 * translates: where the words appear and what stands for the words in braces,
 * which have to stay as they are. How to add a language: any-languages.js.
 *
 * Sentences are short and stand alone, because word order differs. A difference
 * between two movements is never called a mistake: that is for the teacher to say.
 */
export const WORDS = Object.freeze({
  // ---- the page itself
  'app.title': { note: 'Name of the page: heading, and title of the browser tab', ja: '動きを、どこでも', en: 'Movement, anywhere' },
  'app.language': { note: 'Read aloud for the list of languages at the top', ja: '言語', en: 'Language' },
  'app.back': { note: 'Button at the top left: to the screen before', ja: '戻る', en: 'Back' },
  'app.cancel': { note: 'Button: do not do it, or stop a calculation', ja: 'やめる', en: 'Cancel' },
  'app.close': { note: 'Button that closes a small window', ja: '閉じる', en: 'Close' },
  'app.details': { note: 'Heading that opens more information', ja: 'くわしく', en: 'Details' },
  'app.alone': { note: 'The only link on the page when somebody else shows it inside a page of their own', ja: '別のタブで開く', en: 'Open in a tab of its own' },

  // ---- start
  'start.lead': { note: 'Start screen: what the page is, in one sentence', ja: 'スマホ1台と鏡で動きを立体に記録し、手本と比べられます。', en: 'Record a movement in 3D with one phone and a mirror, and compare it with an example.' },
  'start.private': { note: 'Start screen: what is kept', ja: '写真や映像は保存も送信もしません。ここで記録したものや印は、身長や設定といっしょにこの端末に残ります。自分で送らないかぎり、外へは出ません。', en: 'Pictures are neither saved nor sent. What you record, mark or save here stays on this device, with the height and your settings. None of it is sent unless you send it.' },
  'start.record': { note: 'Large button on the start screen', ja: '記録する', en: 'Record' },
  'start.record.hint': { note: 'Small line in that button', ja: 'スマホ1台と鏡、または2〜4台', en: 'One phone and a mirror, or 2 to 4 phones' },
  'start.open': { note: 'Large button on the start screen', ja: 'ファイルやリンクを開く', en: 'Open a file or link' },
  'start.compare': { note: 'Large button on the start screen', ja: '2つの動きを比べる', en: 'Compare two movements' },
  'start.sample': { note: 'Below the turning figure on the start screen', ja: '見本。指で回せます。', en: 'A sample. Turn it with a finger.' },

  // ---- saved movements
  'saved.title': { note: 'Heading of the list on the start screen: movements, and recordings that are not calculated yet', ja: 'この端末に保存したもの', en: 'Saved on this device' },
  'saved.one': { note: 'Kind of a saved entry: one movement. {seconds} is its length with the unit', ja: '動き・{seconds}', en: 'Movement, {seconds}' },
  'saved.two': { note: 'Kind of a saved entry: an example and an attempt', ja: '手本との比較', en: 'Comparison' },
  'saved.take': { note: 'Kind of a saved entry: a recording of which the movement was not calculated yet; pressing it does so. {seconds} is its length with the unit', ja: 'まだ計算していない記録・{seconds}', en: 'Not calculated yet, {seconds}' },
  'saved.track': { note: 'Kind of a saved entry: what this phone recorded as one of several. {seconds} is its length with the unit', ja: 'この端末で撮った1台分・{seconds}', en: 'Filmed with this phone, {seconds}' },
  'saved.marks': { note: 'Added to a saved entry. {n} is the number of marks', ja: '印 {n}', en: 'Marks: {n}' },
  'saved.with': { note: 'Added to a saved entry: the example with which it is to be compared is saved with it', ja: '手本つき', en: 'with its example' },
  'saved.delete': { note: 'Button beside a saved entry. {date} is when it was saved; read aloud only', ja: '{date}の記録を消す', en: 'Delete what was saved on {date}' },
  'saved.sure': { note: 'Question before a saved movement is deleted', ja: 'この動きを消しますか。元に戻せません。', en: 'Delete this movement? This cannot be undone.' },
  'saved.yes': { note: 'Button that answers the question before', ja: '消す', en: 'Delete' },
  'saved.done': { note: 'Said after a movement was saved', ja: 'この端末に保存しました。', en: 'Saved on this device.' },
  'saved.not': { note: 'Below something that could not be saved', ja: 'この端末に保存できていません。このページを閉じると消えます。', en: 'Not saved on this device. It is gone when you close this page.' },
  'saved.later': { note: 'Said when somebody stops the calculation of a recording', ja: 'まだ計算していません。最初の画面の一覧に残っています。', en: 'Not calculated yet. It is in the list on the start screen.' },
  'saved.note': { note: 'Below the list of saved entries', ja: 'このページをしばらく開かないと、ブラウザが消すことがあります。大事なものはファイルでも残してください。', en: 'If you do not open this page for a while, the browser may delete these. Keep what matters as a file as well.' },

  // ---- what is stored
  'stored.title': { note: 'Heading at the foot of the start screen', ja: '通信のない場所で使う', en: 'Use without a network' },
  'stored.none': { note: 'Programs are not stored yet. {size} is for example 60 MB', ja: '計算と関節を見つけるプログラム（{size}）をこの端末に保存すると、通信のない場所でも記録できます。', en: 'Store the programs that calculate and find joints ({size}) on this device. Then you can record without a network.' },
  'stored.all': { note: 'Programs are stored. {size} is for example 60 MB', ja: 'プログラム{size}をこの端末に保存しています。通信がなくても記録できます。', en: 'The programs ({size}) are stored on this device. You can record without a network.' },
  'stored.impossible': { note: 'The browser cannot store the programs, for example in a private window', ja: 'このブラウザの今の開き方では、プログラムを保存できません。使うには通信が要ります。', en: 'Opened like this, the browser cannot store the programs. A network is needed.' },
  'stored.keep': { note: 'Button that loads and stores the programs', ja: '保存する', en: 'Store them now' },
  'stored.drop': { note: 'Button that deletes the programs', ja: 'プログラムを消す', en: 'Delete the programs' },
  'stored.dropAll': { note: 'Button that deletes the programs, all movements and all settings', ja: 'このページが保存したものを全部消す', en: 'Delete everything this page has stored' },
  'stored.sure': { note: 'Question before everything is deleted', ja: 'プログラム、ここに保存したものすべて、身長と設定を消しますか。元に戻せません。', en: 'Delete the programs, everything that is saved here, the height and the settings? This cannot be undone.' },
  'stored.gone': { note: 'Said after deleting', ja: '消しました。', en: 'Deleted.' },
  'stored.left': { note: 'Behind the sentence before, when everything was deleted', ja: 'ブラウザの閲覧履歴にあるリンク、ダウンロードしたファイル、送ったものは、このページからは消せません。', en: 'This page cannot delete links in the history of the browser, files among the downloads, or what was sent.' },
  'stored.load': { note: 'While programs are loaded. {done} and {all} are for example 12 MB and 60 MB', ja: 'プログラムを読み込んでいます。{all}のうち{done}', en: 'Loading the programs: {done} of {all}' },
  'stored.once': { note: 'Below the line before', ja: '読み込みは最初の1回だけです。', en: 'This is needed only once.' },

  // ---- how to record
  'how.title': { note: 'Heading of the screen that shows two ways to record', ja: '記録のしかた', en: 'How to record' },
  'how.load': { note: 'On that screen, as long as the programs are not on the device. {size} is for example 60 MB', ja: '記録する前に、プログラム（{size}）を読み込みます。携帯の回線では通信料がかかることがあります。', en: 'Before you can record, the programs ({size}) have to be loaded. With mobile data this may cost money.' },
  'how.mirror': { note: 'Heading of the first way', ja: 'スマホ1台と鏡', en: 'One phone and a mirror' },
  'how.mirror.phone': { note: 'First way, first line. {phone} and {aside} are lengths such as 3 m', ja: 'スマホを台に固定し、鏡の壁から{phone}、自分の横へ{aside}の所に横向きで置きます。', en: 'Put the phone on a stand, turned on its side, {phone} from the wall with the mirror and {aside} beside you.' },
  'how.mirror.person': { note: 'First way, second line. {person} is a length such as 1 m. The phone stands to one side, so only somebody in front of the far end of the mirror is seen in it', ja: '鏡から{person}、鏡の両端のうちスマホから遠いほうの端の前に立ちます。スマホから、本人と鏡の像の両方が、頭から足まで見えるようにします。', en: 'Stand {person} from the mirror, in front of its end that is farther from the phone. The phone has to see you and your reflection, both from head to feet.' },
  'how.mirror.go': { note: 'Button of the first way', ja: '鏡を使って記録する', en: 'Record with a mirror' },
  'how.phones': { note: 'Heading of the second way', ja: 'スマホ2〜4台（通信なし）', en: '2 to 4 phones, no network' },
  'how.phones.place': { note: 'Second way, first line', ja: '本人のまわりに、90度くらいずつ離して固定します。どの端末にも全身が映るようにします。', en: 'Fix them around the person, about a quarter of the way apart. Each has to see the whole body.' },
  'how.phones.then': { note: 'Second way, second line', ja: 'どの端末も、時計を自動で合わせる設定にします。同じ時刻に始まります。終わったら、1台に集めて計算します。', en: 'Let every phone set its clock automatically: all start at the same time of day. Then one phone collects the files and calculates.' },
  'how.phones.film': { note: 'Button of the second way: this phone is one of the cameras', ja: 'この端末で撮る', en: 'Film with this phone' },
  'how.phones.gather': { note: 'Button of the second way: this phone puts the files of all phones together', ja: '集めて計算する', en: 'Put the files together' },

  // ---- height
  'height.title': { note: 'Question before the first recording', ja: '記録する人の身長', en: 'Height of the person' },
  'height.why': { note: 'Below the question before', ja: '動きの大きさの計算に使います。この数字は端末の外に出ません。', en: 'It is needed to calculate the size of the movement. This number does not leave the device.' },
  'height.unit': { note: 'Unit behind the field for the height', ja: 'cm', en: 'cm' },
  'height.wrong': { note: 'The height was not a possible one', ja: '70から230までの数字を入れてください。', en: 'Enter a number from 70 to 230.' },
  'height.next': { note: 'Button after the height', ja: '次へ', en: 'Continue' },
  'height.change': { note: 'Small button in front of the camera. {height} is for example 170 cm', ja: '身長 {height}', en: 'Height {height}' },

  // ---- in front of the camera
  'live.open': { note: 'While the camera and the programs start', ja: '準備しています', en: 'Getting ready' },
  'live.good': { note: 'Everything that is needed can be seen', ja: '全身が見えています', en: 'Everything can be seen' },
  'live.person': { note: 'Name of the person, beside a sign, in the colour of the lines on the picture', ja: '本人', en: 'Person' },
  'live.mirror': { note: 'Name of the reflection, beside a sign', ja: '鏡の像', en: 'Reflection' },
  'live.person.missing': { note: 'Advice in front of the camera: it sees nobody', ja: '人が見えません', en: 'Nobody can be seen' },
  'live.person.feet': { note: 'Advice: the feet of the person are outside of the picture', ja: '本人の足が切れています', en: 'The feet of the person are cut off' },
  'live.person.head': { note: 'Advice', ja: '本人の頭が切れています', en: 'The head of the person is cut off' },
  'live.person.side': { note: 'Advice: the person is too far to the left or right', ja: '本人が横にはみ出しています', en: 'The person is at the edge of the picture' },
  'live.person.small': { note: 'Advice: the phone is too far away', ja: 'スマホを近づけてください', en: 'Bring the phone closer' },
  'live.person.hidden': { note: 'Advice: something is in front of the person', ja: '体の一部が隠れています', en: 'A part of the body is hidden' },
  'live.mirror.missing': { note: 'Advice: the reflection was not found', ja: '鏡の像が見えません。スマホから遠いほうの、鏡の端の前に立ってください', en: 'The reflection cannot be seen. Stand in front of the end of the mirror that is farther from the phone' },
  'live.mirror.feet': { note: 'Advice', ja: '鏡の像の足が切れています', en: 'The feet of the reflection are cut off' },
  'live.mirror.head': { note: 'Advice', ja: '鏡の像の頭が切れています', en: 'The head of the reflection is cut off' },
  'live.mirror.side': { note: 'Advice', ja: '鏡の像が横にはみ出しています', en: 'The reflection is at the edge of the picture' },
  'live.mirror.small': { note: 'Advice: the reflection is too small in the picture', ja: '鏡の像が小さすぎます。鏡に近づいてください', en: 'The reflection is too small. Go closer to the mirror' },
  'live.mirror.hidden': { note: 'Advice: something is in front of the reflection', ja: '鏡の像の一部が隠れています', en: 'A part of the reflection is hidden' },
  'live.mirror.along': { note: 'Advice: the phone looks along the mirror instead of into it', ja: 'スマホを鏡の壁から離してください', en: 'Move the phone away from the wall with the mirror' },
  'live.mirror.straight': { note: 'Advice: the phone looks straight into the mirror', ja: 'スマホを横へ動かしてください', en: 'Move the phone further to the side' },
  'live.sideways': { note: 'Advice: the picture lies on its side because the screen is locked', ja: '映像が横に倒れています。画面の回転ロックを解除してください', en: 'The picture lies on its side. Unlock the rotation of the screen' },
  'live.down': { note: 'Advice: the phone stands on its head', ja: 'スマホが上下逆さまです', en: 'The phone is upside down' },
  'live.upright': { note: 'Advice: the phone stands upright, and the picture is too narrow for both bodies', ja: 'スマホを横向きにしてください', en: 'Turn the phone on its side' },
  'live.level.silent': { note: 'Said before the recording: the phone reports no motion, so nobody knows how it stands. The words for motion and orientation are those of the question that iPhones ask', ja: 'このスマホからは、傾きの情報が届いていません。動きが傾いて出たり、計算できなかったりすることがあります。「モーションと画面の向き」の利用を許可するか、別のスマホを使ってください。', en: 'This phone does not tell how it is tilted. The movement may lean, or it may not be possible to calculate it. Allow the page to use motion and orientation, or use another phone.' },
  'live.level.unsure': { note: 'The same: the phone does report it, but the browser does not say whether this is the rear camera', ja: 'このブラウザは、どのカメラを使っているかを知らせません。そのため、スマホの傾きを計算に使えません。動きが傾いて出たり、計算できなかったりすることがあります。別のブラウザなら使えるかもしれません。', en: 'This browser does not say which camera it uses, so the tilt of the phone cannot be used. The movement may lean, or it may not be possible to calculate it. Another browser may work.' },
  'live.delay': { note: 'Name of a choice: how long to wait after the button. The choices are 5 s and 10 s', ja: '始まるまで', en: 'Begin after' },
  'live.length': { note: 'Name of a choice: how long to record, for example 6 s', ja: '長さ', en: 'Length' },
  'live.go': { note: 'Large button that starts the countdown', ja: '始める', en: 'Start' },
  'live.tones': { note: 'Below the button', ja: '高い音: 準備ができています。低い音2回: 直すところがあります。', en: 'High tone: all is ready. Two low tones: something has to be put right.' },
  'live.clock': { note: 'Above a time of day such as 14:32:00, at which all phones begin. The large number counts the seconds down in the picture', ja: 'どの端末でも、この時刻と大きな数字が同じなら、同時に始まります。', en: 'All phones begin together if this time and the large number are the same on each.' },
  'live.plan': { note: 'Large button: this phone will begin at the next full minute', ja: '次の0秒ちょうどに始める', en: 'Start at the next full minute' },
  'live.later': { note: 'Button: begin one minute later', ja: '1分遅らせる', en: '1 minute later' },
  'live.jump': { note: 'Only with several phones without a network', ja: '始まったら、まず1回高く跳んでください。同じ瞬間を見つける手がかりになります。', en: 'After the start, jump high once. It helps to find the same moment in all recordings.' },
  'live.soon': { note: 'During the countdown', ja: 'まもなく始まります。スマホに触らないでください。', en: 'About to begin. Do not touch the phone.' },
  'live.now': { note: 'During the recording', ja: '記録しています', en: 'Recording' },
  'live.stop': { note: 'Button that stops the countdown or the recording', ja: '止める', en: 'Stop' },
  'live.leave': { note: 'Question when somebody leaves during a recording, or while joints are looked for in it. The button that answers yes is “Delete”, because “Stop” keeps what was recorded', ja: '記録をやめて戻りますか。この記録は消えます。', en: 'Leave now? This recording will be lost.' },
  'live.on': { note: 'The other button of that question', ja: '続ける', en: 'Go on' },

  // ---- calculation
  'calc.joints': { note: 'After the recording: joints are looked for in the pictures', ja: '映像から関節を見つけています', en: 'Finding the joints in the pictures' },
  'calc.solve': { note: 'After that: the movement is calculated', ja: '立体の動きを計算しています', en: 'Calculating the movement' },
  'calc.stay': { note: 'Below both lines before', ja: 'この画面を開いたままにしてください。', en: 'Keep this page open.' },
  'calc.compare': { note: 'While two movements are compared', ja: '2つの動きを比べています', en: 'Comparing the two movements' },

  // ---- several phones: giving and collecting files
  'track.title': { note: 'Heading: this phone has done its part', ja: 'この端末の分ができました', en: 'This phone is done' },
  'track.text': { note: 'Below the heading before. The minute and second are those of the clock when the joints were seen', ja: '計算する1台へ、このファイルを渡してください。関節の位置、撮ったときの時計の分と秒、スマホの傾きが入っています。映像、日付、何時かは入っていません。', en: 'Give this file to the phone that calculates. It holds the places of the joints, the minute and second of the clock, and how the phone was tilted, but no pictures, no day and no hour.' },
  'track.share': { note: 'Button that hands the file to another app', ja: 'ファイルを渡す', en: 'Give the file' },
  'track.keep': { note: 'Button: this phone is the one that calculates', ja: 'この端末で計算する', en: 'Calculate on this phone' },
  'gather.title': { note: 'Heading of the screen that collects 2 to 4 files', ja: 'ファイルを集める', en: 'Collect the files' },
  'gather.text': { note: 'Below the heading before. Files of different takes must not be mixed, even if the movement was the same', ja: 'いっしょに撮った端末のファイルを、2〜4個選びます。同じ動きでも、別の回のファイルは混ぜないでください。', en: 'Choose the files of 2 to 4 phones that filmed together. Do not mix files of different takes, even of the same movement.' },
  'gather.add': { note: 'Button that opens the list of files of the phone', ja: 'ファイルを選ぶ', en: 'Choose files' },
  'gather.here': { note: 'Above buttons for recordings that this phone has made itself. Each shows a day and a length', ja: 'この端末で撮ったもの', en: 'Filmed with this phone' },
  'gather.file': { note: 'One of the collected files. {n} is its number, {seconds} its length with the unit', ja: '端末{n}・{seconds}', en: 'Phone {n}, {seconds}' },
  'gather.drop': { note: 'Button beside a file, read aloud only. {n} is its number', ja: '端末{n}を外す', en: 'Remove phone {n}' },
  'gather.go': { note: 'Button that starts the calculation', ja: '計算する', en: 'Calculate' },

  // ---- one movement
  'view.own': { note: 'Heading above a movement that was just recorded or was saved', ja: '記録した動き', en: 'The movement' },
  'view.received': { note: 'Heading above a movement from a link or file', ja: '届いた動き', en: 'A movement for you' },
  'view.unknown': { note: 'Below the heading before', ja: '誰が作ったかは確認していません。', en: 'Nobody has checked who made it.' },
  'view.from': { note: 'Beside a mark, a saved entry or a movement that came from somebody else', ja: 'リンクかファイルから', en: 'from a link or file' },
  'view.try': { note: 'Large button: record the same movement and compare', ja: '自分も撮って比べる', en: 'Record yours and compare' },
  'view.save': { note: 'Button: keep it on this device', ja: '保存', en: 'Save' },
  'view.send': { note: 'Button: send it to somebody', ja: '送る', en: 'Send' },
  'view.example': { note: 'Button: the next recording is compared with this one', ja: '手本にする', en: 'Use as example' },
  'view.with': { note: 'Large button: compare with the example that was chosen before', ja: '手本と比べる', en: 'Compare with the example' },
  'view.again': { note: 'Button: record again', ja: '撮り直す', en: 'Record again' },
  'facts.seconds': { note: 'In a table about the movement', ja: '長さ', en: 'Length' },
  'facts.cameras': { note: 'In the same table: number of views, a mirror counts as one', ja: '見た方向の数', en: 'Views' },
  'facts.error': { note: 'In the same table: by how much places can be off, for example about 4 cm', ja: '位置のずれの目安', en: 'Places can be off by about' },
  'facts.measured': { note: 'In the same table: a share in percent', ja: '2方向以上から測れた割合', en: 'Measured from two views' },
  'facts.claimed': { note: 'Above that table, for a movement that came from somebody else', ja: '下の数字は、届いたファイルに書いてあるものです。作った人は、どんな数字でも書き込めます。', en: 'These numbers are written in the file. Whoever made it can write anything there.' },
  'facts.body': { note: 'In the details about a movement', ja: '体格は標準の体に置き換えてあります。身長や手足の長さは書かれていません。跳んだ動きがあれば、身長はおおよそ推定できます。', en: 'It is shown on a standard body. The height and the lengths of arms and legs are not written in it. From a jump, the height can be estimated.' },
  'facts.ownBody': { note: 'The same place, for movements from other programs', ja: '手足の長さは本人のものです。', en: 'The lengths of arms and legs are those of the person.' },
  'facts.guess': { note: 'In the details about a movement', ja: '斜線の部分は測れていません。前後の動きから補っています。', en: 'Hatched parts were not measured. They were filled in from the moments before and after.' },
  'note.cut': { note: 'Remark on a recording that can be used', ja: '全身が見えていない時間がありました。', en: 'The whole body was not seen all the time.' },
  'note.unused': { note: 'Remark on a recording with several phones, before the reason. {n} is the number of the phone in the list of files', ja: '端末{n}の記録は使いませんでした。', en: 'The recording of phone {n} was not used.' },
  'note.crowd': { note: 'Remark on a recording that can be used', ja: 'ほかの人も映っていました。本人の動きになっているか確かめてください。', en: 'Somebody else was in the picture. Check that this is the right person.' },
  'note.mixed': { note: 'Remark on a recording at a mirror that can be used', ja: '本人と鏡の像が画面の中で近づきすぎた時間がありました。本人の動きになっているか確かめてください。', en: 'You and your reflection were very close together in the picture for some time. Check that this is your own movement.' },
  'note.unwatched': { note: 'The same: this phone has no motion sensor, or its use was not allowed', ja: 'このスマホは、記録中に動いたかどうかを測れません。動いた場合は撮り直してください。', en: 'This phone cannot tell whether it moved during the recording. If it did, record again.' },

  // ---- opening
  'open.title': { note: 'Heading of the screen that opens files and links', ja: 'ファイルやリンクを開く', en: 'Open a file or link' },
  'open.file': { note: 'Large button that opens the list of files of the phone', ja: 'ファイルを選ぶ', en: 'Choose a file' },
  'open.paste': { note: 'Name of a field for a link', ja: 'または、届いたリンクをここに貼り付けます', en: 'Or paste the link that you received' },
  'open.go': { note: 'Button beside that field', ja: '開く', en: 'Open' },

  // ---- comparing
  'pair.title': { note: 'Heading of the comparison. It has to say with what, because the sentences below only say higher or lower', ja: '手本との比較', en: 'Compared with the example' },
  'pair.choose': { note: 'Heading of the screen on which two movements are chosen', ja: '比べる2つを選ぶ', en: 'Choose two movements' },
  'pair.example': { note: 'Name of the first of the two', ja: '手本', en: 'Example' },
  'pair.attempt': { note: 'Name of the second of the two', ja: '比べる動き', en: 'Movement to compare' },
  'pair.empty': { note: 'Nothing was chosen yet', ja: 'まだ選んでいません', en: 'Not chosen yet' },
  'pair.file': { note: 'Button: choose a file or paste a link', ja: 'ファイル・リンク', en: 'File or link' },
  'pair.record': { note: 'Button: record it now', ja: '記録する', en: 'Record' },
  'pair.saved': { note: 'Above small pictures of saved movements that can be chosen', ja: '保存した動きから選ぶ', en: 'Or choose a saved one' },
  'pair.go': { note: 'Large button', ja: '比べる', en: 'Compare' },
  'pair.found': { note: 'Heading of the list of differences', ja: '手本との違い（測定の誤差より大きいもの）', en: 'Differences from the example, larger than the error of measurement' },
  'pair.none': { note: 'Instead of the list', ja: '測定の誤差より大きい違いはありませんでした。それより小さい違いがあるかどうかは分かりません。', en: 'No difference was larger than the error of measurement. Whether there are smaller ones cannot be told.' },
  'pair.noneBoth': { note: 'Instead of the list, when one of the two also does something that the other one does not, or a part could not be compared', ja: '2人が同じ動きをした部分には、測定の誤差より大きい違いはありませんでした。それより小さい違いがあるかどうかは分かりません。', en: 'Where both did the same, no difference was larger than the error of measurement. Whether there are smaller ones cannot be told.' },
  'pair.hardly': { note: 'Below the list of differences. {joints} is a list with shares of the time, such as left elbow (23 %), left wrist (31 %)', ja: '測れた時間が半分に満たない関節: {joints}。残りの時間に違いがあったかどうかは分かりません。', en: 'Compared for less than half of the time: {joints}. Whether they differ in the rest of it cannot be told.' },
  'pair.only': { note: 'Heading of a list: something that one of the two left out or added', ja: '片方だけにある動き', en: 'Done by only one of the two' },
  'pair.onlyExample': { note: 'In that list. {seconds} is how long it lasts, for example 2.2 s', ja: '「手本」だけにある動き、{seconds}間', en: 'Only in the example, for {seconds}' },
  'pair.onlyAttempt': { note: 'The same for the other movement', ja: '「比べる動き」だけにある動き、{seconds}間', en: 'Only in the movement to compare, for {seconds}' },
  'pair.judge': { note: 'Below the list of differences', ja: '違いは誤りとは限りません。直すかどうかは、先生が決めることです。', en: 'A difference is not a mistake. Whether to change it is for the teacher to say.' },
  'pair.tempo': { note: 'Heading of the list of parts with another speed', ja: '手本と比べた速さ', en: 'Speed compared with the example' },
  'pair.unseen': { note: 'In the details. {joints} is a list such as left hand, right hand', ja: '十分に測れず、比べられなかった関節: {joints}', en: 'Not measured well enough to be compared: {joints}' },
  'pair.refused': { note: 'Heading when two movements cannot be compared; the reason follows', ja: 'この2つは比べられません', en: 'These two cannot be compared' },
  'pair.notYet': { note: 'Heading when nobody could try to compare them, for example without a network; the reason follows', ja: 'まだ比べていません', en: 'Not compared yet' },
  'pair.shows': { note: 'Below both headings before', ja: '表示しているのは、比べる動きです。', en: 'The figure shows the movement to compare.' },
  'pair.received': { note: 'Below the heading of the comparison. {parts} is a list such as example, marks', ja: '届いたもの（誰が作ったかは確認していません）: {parts}', en: 'Received, and nobody has checked who made it: {parts}' },
  'pair.whole': { note: 'Button that ends the repetition of a stretch and shows the whole movement', ja: '全体を見る', en: 'Show all of it' },
  'diff.higher': { note: 'A difference: the joint of the learner is higher. {joint} is for example left elbow, {size} for example 12 cm', ja: '{joint}: {size}高い', en: '{joint}: {size} higher' },
  'diff.lower': { note: 'The same: lower', ja: '{joint}: {size}低い', en: '{joint}: {size} lower' },
  'diff.forward': { note: 'The same: away from the place in the example, mostly in the direction the body faces', ja: '{joint}: 主に前へ{size}ずれている', en: '{joint}: {size} away, mostly to the front' },
  'diff.back': { note: 'The same: mostly to the back', ja: '{joint}: 主に後ろへ{size}ずれている', en: '{joint}: {size} away, mostly to the back' },
  'diff.outward': { note: 'The same: mostly away from the middle of the body', ja: '{joint}: 主に外側へ{size}ずれている', en: '{joint}: {size} away, mostly outwards' },
  'diff.inward': { note: 'The same: mostly towards the middle of the body', ja: '{joint}: 主に内側へ{size}ずれている', en: '{joint}: {size} away, mostly inwards' },
  'diff.left': { note: 'The same: mostly to the left of the body', ja: '{joint}: 主に本人の左へ{size}ずれている', en: '{joint}: {size} away, mostly to the left of the body' },
  'diff.right': { note: 'The same: mostly to the right of the body', ja: '{joint}: 主に本人の右へ{size}ずれている', en: '{joint}: {size} away, mostly to the right of the body' },
  'diff.bent': { note: 'A difference: {joint} is an elbow or a knee, {size} is an angle such as 25°', ja: '{joint}: {size}多く曲がっている', en: '{joint}: bent {size} more' },
  'diff.straight': { note: 'The same: less bent', ja: '{joint}: {size}伸びている', en: '{joint}: bent {size} less' },
  'diff.turnedLeft': { note: 'A difference of the whole body. {size} is an angle', ja: '体の向き: 本人の左へ{size}多く回っている', en: 'Whole body: turned {size} further to its left' },
  'diff.turnedRight': { note: 'The same to the right', ja: '体の向き: 本人の右へ{size}多く回っている', en: 'Whole body: turned {size} further to its right' },
  'diff.limit': { note: 'Below a difference. {size} is a length or an angle', ja: 'ここで見分けられる最小の違い: {size}', en: 'Smallest difference that can be told here: {size}' },
  'tempo.faster': { note: 'A part of the movement. {percent} is for example 20 %', ja: '{percent}速い', en: '{percent} faster' },
  'tempo.slower': { note: 'The same', ja: '{percent}遅い', en: '{percent} slower' },
  'tempo.allFaster': { note: 'Under the heading about speed: the learner keeps this speed all along. {percent} is for example 20 %', ja: '全体に{percent}速い', en: 'All of it is {percent} faster' },
  'tempo.allSlower': { note: 'The same: slower', ja: '全体に{percent}遅い', en: 'All of it is {percent} slower' },
  'tempo.parts': { note: 'Below that sentence, above a list of parts that are faster or slower still', ja: '下に並ぶのは、その速さとの違いです。', en: 'The parts below are compared with that speed.' },
  'tempo.longer': { note: 'At one moment the learner waits. {seconds} has its unit', ja: '{seconds}長く止まっている', en: 'Waits {seconds} longer' },
  'tempo.shorter': { note: 'The same: waits less', ja: '止まる時間が{seconds}短い', en: 'Waits {seconds} less' },
  'time.at': { note: 'In front of a difference: {from} is the time in the movement of the learner, for example 2.4 s', ja: '{from}', en: 'At {from}' },
  'time.span': { note: 'The same with beginning and end, both with their unit', ja: '{from}〜{to}', en: '{from} to {to}' },

  // ---- marks of the teacher
  'mark.title': { note: 'Heading of the list of marks, whoever has set them', ja: '印', en: 'Marks' },
  'mark.new': { note: 'Heading that opens the form for a new mark', ja: '印を付ける', en: 'Set a mark' },
  'mark.how': { note: 'Above the form for a new mark', ja: '人形の関節を押すか、場所を選びます。印は、人形が止まっている瞬間に付きます。', en: 'Tap a joint of the figure, or choose a place. The mark is set at the moment at which the figure stands still.' },
  'mark.joint': { note: 'Name of a list of joints', ja: '場所', en: 'Place' },
  'mark.whole': { note: 'First entry of that list', ja: '全身', en: 'Whole body' },
  'mark.text': { note: 'Name of a field for a short text', ja: 'ひとこと（なくてもよい）', en: 'A few words, if you like' },
  'mark.add': { note: 'Button. {time} is the moment, for example 2.4 s', ja: '{time}に印を付ける', en: 'Set a mark at {time}' },
  'mark.delete': { note: 'Button beside a mark, read aloud only. {n} is its number', ja: '印{n}を消す', en: 'Delete mark {n}' },
  'mark.sure': { note: 'Question before a mark is deleted', ja: 'この印を消しますか。元に戻せません。', en: 'Delete this mark? This cannot be undone.' },
  'mark.full': { note: 'No more marks fit. {n} is how many do', ja: '印は{n}個までです。', en: 'No more than {n} marks fit.' },
  'mark.send': { note: 'Button below the marks: send all of it back', ja: '印を付けて送り返す', en: 'Send it back with the marks' },

  // ---- sending
  'send.title': { note: 'Heading of the window for sending', ja: '送る前に', en: 'Before you send it' },
  'send.holds': { note: 'Below the heading before. {parts} is a list such as example, movement to compare, marks: 2', ja: '送るもの: {parts}', en: 'What is sent: {parts}' },
  'send.warn': { note: 'Warning in that window', ja: 'リンクやファイルを受け取った人は、誰でも中身を見られます。動き方から本人だと分かることがあります。', en: 'Everybody who gets the link or file can see what is in it. How somebody moves can show who it is.' },
  'send.consent': { note: 'A box that has to be ticked', ja: '記録された本人が、送ることに同意しています', en: 'The person who was recorded agrees to this' },
  'send.consentTwo': { note: 'The same box when an example and an attempt are sent', ja: '記録された人は全員、送ることに同意しています', en: 'Everybody who was recorded agrees to this' },
  'send.link': { note: 'Button that hands the link to another app, for example a messenger', ja: 'リンクを送る', en: 'Send the link' },
  'send.copy': { note: 'Button', ja: 'リンクをコピー', en: 'Copy the link' },
  'send.copied': { note: 'Said after copying', ja: 'コピーしました。メッセージに貼り付けてください。', en: 'Copied. Paste it into a message.' },
  'send.byHand': { note: 'Copying was refused; the link is selected in a field', ja: 'リンクを選択しました。長押ししてコピーしてください。', en: 'The link is selected. Press long to copy it.' },
  'send.file': { note: 'Button that sends or stores a file', ja: 'ファイルで渡す', en: 'As a file' },
  'send.size': { note: 'Length of the link. {letters} is a number', ja: 'リンクの長さ: {letters}文字', en: 'Length of the link: {letters} characters' },
  'send.long': { note: 'Behind the length when it is large', ja: 'この長さのリンクは、アプリによっては途中で切れます。ファイルのほうが確実です。', en: 'Some apps cut links this long. A file is safer.' },
  'send.inside': { note: 'In the window for sending', ja: '動きのデータはリンクの中に入っています。このサイトのサーバーには届きません。', en: 'The movement is inside the link. The server of this site never gets it.' },
  'send.message': { note: 'Text that goes with the link', ja: '動きを見てください。', en: 'Have a look at this movement.' },
  'send.stored': { note: 'Said after a file was stored among the downloads', ja: 'ファイルを端末に保存しました。', en: 'The file was stored on this device.' },
  'send.other': { note: 'Name of a list: file formats for other programs', ja: 'ほかのソフト用の形式', en: 'Formats for other programs' },
  'send.history': { note: 'In the details of a movement that came by a link', ja: 'このリンクは、このブラウザの閲覧履歴に残ります。ほかの人も使う端末では、見終わったら履歴から消してください。', en: 'This link stays in the history of this browser. If others use the device, delete it there afterwards.' },

  // ---- what can go wrong
  'trouble.title': { note: 'Heading above one of the sentences that follow', ja: 'うまくいきませんでした', en: 'That did not work' },
  'trouble.again': { note: 'Button below a sentence about something that may work the next time', ja: 'もう一度試す', en: 'Try again' },
  'trouble.unknown': { note: 'Something unexpected', ja: '続けられませんでした。ページを読み込み直してください。', en: 'It was not possible to go on. Load the page again.' },
  'trouble.refused': { note: 'The solver refused for a reason that this page does not know', ja: 'この記録からは計算できませんでした。置き方を確かめて、撮り直してください。', en: 'Nothing could be calculated from this recording. Check the places and record again.' },
  'trouble.no_level': { note: 'The solver could not place the phone, and the tilt that would have helped is not known', ja: '計算できませんでした。スマホの傾きが分からないため、難しくなっています。置き方を確かめるか、別のスマホを使ってください。', en: 'Nothing could be calculated. Without the tilt of the phone it is harder. Check the places, or use another phone.' },
  'trouble.link': { note: 'A link that cannot be read', ja: 'このリンクは開けません。途中で切れていることがあります。最後までコピーするか、ファイルで送ってもらってください。', en: 'This link cannot be opened. It may have been cut. Copy all of it, or ask for the file.' },
  'trouble.file': { note: 'A file that cannot be read', ja: 'このファイルは開けません。壊れているか、別の種類のファイルです。', en: 'This file cannot be opened. It is damaged or of another kind.' },
  'trouble.trackWanted': { note: 'Somebody opened another file where that of one of several phones was needed', ja: 'これは、撮った端末のファイル（.rgk）ではありません。', en: 'This is not the file of a phone that filmed (.rgk).' },
  'trouble.many': { note: 'More files than possible', ja: 'ファイルは4個までです。', en: 'No more than 4 files can be used.' },
  'trouble.twice': { note: 'The same file was chosen twice', ja: '同じファイルが2つあります。', en: 'The same file was chosen twice.' },
  'trouble.camera.insecure': { note: 'The address of the page does not begin with https', ja: 'このアドレスではカメラを使えません。httpsで始まるアドレスで開いてください。', en: 'The camera cannot be used at this address. Open one that begins with https.' },
  'trouble.camera.old': { note: 'The browser has no camera for pages', ja: 'このブラウザでは記録できません。', en: 'This browser cannot record.' },
  'trouble.elsewhere': { note: 'Below a sentence about the camera, above a button that copies the link. Many people open links inside a messenger, whose browser has no camera', ja: '別のアプリの中で開いていませんか。リンクをコピーして、新しい版のSafariかChromeで開いてください。', en: 'Is this page open inside another app? Copy the link and open it in an up-to-date Safari or Chrome.' },
  'trouble.copied': { note: 'Said after that button', ja: 'コピーしました。開きたいブラウザのアドレス欄に貼り付けてください。', en: 'Copied. Paste it into the address line of the other browser.' },
  'trouble.camera.denied': { note: 'The camera was not allowed', ja: 'カメラが許可されていません。ブラウザの設定で、このページのカメラを許可してください。', en: 'The camera is not allowed. Allow it for this page in the settings of the browser.' },
  'trouble.camera.failed': { note: 'The camera did not open; the browser does not say why', ja: 'カメラを開けませんでした。カメラを許可し、カメラを使うほかのアプリを閉じてください。', en: 'The camera did not open. Allow it, and close other apps that use it.' },
  'trouble.camera.ended': { note: 'The camera stopped by itself', ja: 'カメラが止まりました。', en: 'The camera stopped.' },
  'trouble.pose.missing': { note: 'A file is missing on the server', ja: '関節を見つけるファイルがこのサイトにありません。サイトの管理者に連絡してください。', en: 'This site lacks the file that finds joints. Contact its operator.' },
  'trouble.pose.unsafe': { note: 'The site does not forbid connections to other addresses, so nothing starts', ja: 'このサイトの安全設定を確認できないため、カメラを使いません。ページを読み込み直してください。', en: 'The safety settings of this site cannot be confirmed, so the camera is not used. Load the page again.' },
  'trouble.pose.failed': { note: 'The program that finds joints did not start or stopped', ja: '関節を見つけるプログラムが動きません。ほかのアプリを閉じて、もう一度試してください。', en: 'The program that finds joints does not run. Close other apps and try again.' },
  'trouble.pose.network': { note: 'The connection broke while loading', ja: 'プログラムを読み込めませんでした。通信を確認してください。', en: 'The programs could not be loaded. Check the connection.' },
  'trouble.take.turned': { note: 'After a recording', ja: '記録の途中でスマホの向きが変わりました。固定して撮り直してください。', en: 'The phone was turned during the recording. Fix it and record again.' },
  'trouble.take.moved': { note: 'After a recording', ja: '記録の途中でスマホが動きました。固定して撮り直してください。', en: 'The phone moved during the recording. Fix it and record again.' },
  'trouble.take.stopped': { note: 'After a recording', ja: '記録の途中で映像が止まりました。この画面を開いたまま撮り直してください。', en: 'The camera stopped during the recording. Keep this page open and record again.' },
  'trouble.take.dark': { note: 'After a recording. {rate} is a number', ja: '映像が1秒に{rate}コマしかありません。明るい場所で撮り直してください。', en: 'The camera gave only {rate} pictures a second. Record again where there is more light.' },
  'trouble.take.slow': { note: 'After a recording', ja: 'この端末では計算が追いつきません。ほかのアプリを閉じるか、短く撮ってください。', en: 'This device is too slow. Close other apps or record a shorter movement.' },
  'trouble.take.part': { note: 'After a recording', ja: '計算が途中で止まりました。もう一度撮ってください。', en: 'The calculation stopped half way. Record again.' },
  'trouble.take.person': { note: 'After a recording', ja: '本人の全身が見えている時間が足りません。頭から足まで映るように置いてください。', en: 'The whole person was not seen for long enough. Place the phone so that it sees head and feet.' },
  'trouble.take.reflection': { note: 'After a recording', ja: '鏡の像の全身が見えている時間が足りません。鏡の両端のうち、スマホから遠いほうの端の前に立ってください。', en: 'The whole reflection was not seen for long enough. Stand in front of the end of the mirror that is farther from the phone.' },
  'trouble.take.crowd': { note: 'After a recording', ja: 'ほかの人が同じくらい大きく映っています。画面の外へ出てもらってください。', en: 'Somebody else is as large in the picture. Ask them to step out of it.' },
  'trouble.too_long': { note: 'The calculation was given up after some minutes', ja: '計算に時間がかかりすぎるため、止めました。置き方を確かめて撮り直してください。', en: 'The calculation took too long and was stopped. Check the places and record again.' },
  'trouble.save': { note: 'A movement could not be saved on this device', ja: 'この端末に保存できませんでした。ファイルで残してください。', en: 'It could not be saved on this device. Store it as a file.' },
});

/**
 * English for the players of motion-player.js and motion-pair.js. Their Japanese
 * and the names of the words stand in motion-words.js and motion-pair.js.
 */
const PLAYER = Object.freeze({
  views: ['Read aloud: a group of buttons that turn the figure', 'View'], front: ['Button that turns the figure; very short', 'Front'], left: ['The same: the left side of the body that is shown', 'Left'],
  right: ['The same', 'Right'], back: ['The same', 'Back'], top: ['The same: from above', 'Top'],
  seeFront: ['Read aloud for the button before', 'See the front'], seeLeft: ['The same', 'See the left side'], seeRight: ['The same', 'See the right side'], seeBack: ['The same', 'See the back'], seeTop: ['The same', 'See it from above'],
  legendLeft: ['Beside the colour of the left arm and leg', 'Left'], legendRight: ['Beside the colour of the right arm and leg', 'Right'], legendEstimated: ['Beside the hatching for what was not measured', 'Estimated'],
  play: ['Button', 'Play'], pause: ['Button', 'Stop'], stepBack: ['Read aloud: one picture back', 'One frame back'], stepForward: ['The same', 'One frame forward'],
  speed: ['Read aloud: a list of speeds', 'Speed'], speed1: ['First entry of that list', 'Normal'], speed2: ['Half as fast', '1/2'], speed4: ['The same', '1/4'], speed10: ['The same', '1/10'],
  trails: ['Button that shows the ways of hands and feet; very short', 'Trails'], showTrails: ['Read aloud for the button before', 'Show the ways of hands and feet'],
  time: ['Read aloud: the time line', 'Time'], seconds: ['Read aloud: a moment. {time} is a number', '{time} seconds'], clock: ['The clock, and every other time in seconds. {time} is a number', '{time} s'],
  figure: ['Read aloud for the figure. {ctrl} is "Ctrl+" or empty', 'Figure that shows the movement. Drag it, or use the arrow keys up and down and Shift with left and right to turn it, {ctrl}wheel or + and - for the size, left and right for the time'],
  blind: ['The figure cannot be drawn', 'This device cannot show figures in 3D. Update the browser or use another device.'], lost: ['The figure disappeared', 'The figure can no longer be shown.'], again: ['Button after that', 'Show it again'],
  loading: ['While a movement is loaded', 'Loading'], unreachable: ['Loading failed', 'This movement could not be loaded.'], unreadable: ['The data are damaged', 'This movement cannot be played.'],
  estimated: ['Name of a joint that was not measured. {joint} is the name', '{joint} (estimated)'],
  head: ['A joint', 'Head'], nose: ['A joint: it shows where the face looks', 'Face'], leftShoulder: ['A joint', 'Left shoulder'], rightShoulder: ['A joint', 'Right shoulder'], leftElbow: ['A joint', 'Left elbow'], rightElbow: ['A joint', 'Right elbow'],
  leftWrist: ['A joint', 'Left wrist'], rightWrist: ['A joint', 'Right wrist'], leftHand: ['A joint', 'Left hand'], rightHand: ['A joint', 'Right hand'], leftHip: ['A joint', 'Left hip'], rightHip: ['A joint', 'Right hip'],
  leftKnee: ['A joint', 'Left knee'], rightKnee: ['A joint', 'Right knee'], leftAnkle: ['A joint', 'Left ankle'], rightAnkle: ['A joint', 'Right ankle'], leftHeel: ['A joint', 'Left heel'], rightHeel: ['A joint', 'Right heel'], leftToe: ['A joint', 'Left toes'], rightToe: ['A joint', 'Right toes'],
  pairFigure: ['Read aloud for two figures. {ctrl} is "Ctrl+" or empty', 'Two figures at the same moment of the movement. Drag them, or use the arrow keys up and down and Shift with left and right to turn them, {ctrl}wheel or + and - for the size, left and right for the time'],
  teacher: ['Name of the first of two figures', 'Example'], learner: ['Name of the second of two figures', 'Learner'], modes: ['Read aloud: two ways to show both', 'How to show both'], laid: ['Read aloud: button, one on the other', 'Lay them on each other'], beside: ['Read aloud: button, side by side', 'Side by side'],
  marks: ['Read aloud: stretches on the time line', 'Where the two differ'], mark: ['Read aloud: one of these stretches. {joint} is a name, {from} and {to} are numbers', 'Difference: {joint}, from {from} to {to} seconds'], hips: ['Middle of both hips', 'Hips'], body: ['The whole body', 'Whole body'],
});
const JAPANESE = { ...PAIR_WORDS, figure: PLAYER_WORDS.figure, pairFigure: PAIR_WORDS.figure };

/** Sentences of the solver, the comparison and the storage, which have their words where they arise. */
const OTHERS = Object.freeze({ ...OFFLINE_REASONS, ...ENGINE_REASONS, ...REASONS });

/** Everything that has to be translated, as { key: { note, ja, en } }. */
export function table() {
  const player = Object.entries(PLAYER).map(([key, [note, en]]) => [`player.${key}`, { note, ja: JAPANESE[key], en }]);
  const reasons = Object.entries(OTHERS).map(([key, { ja, en }]) => [`reason.${key}`, { note: 'Why something did not work, or a remark on a result', ja, en }]);
  return { ...WORDS, ...Object.fromEntries([...player, ...reasons]) };
}

/** Languages that can be chosen, each by its own name. */
export const LANGUAGES = Object.freeze({ ja: '日本語', en: 'English', ...Object.fromEntries(Object.entries(MORE).map(([code, { name }]) => [code, name])) });
const RIGHT_TO_LEFT = new Set(['ar', 'ckb', 'dv', 'fa', 'he', 'ps', 'sd', 'ug', 'ur', 'yi']);

/** The first language that somebody reads and this page speaks; English if there is none. */
export function languageFor(wanted, known = Object.keys(LANGUAGES)) {
  for (const tag of wanted) {
    const parts = tag.split('-');
    for (let n = parts.length; n; n--) {
      const found = known.find(code => code.toLowerCase() === parts.slice(0, n).join('-').toLowerCase());
      if (found) return found;
    }
  }
  return 'en';
}

/** All words in one language, with numbers and units as they are written there. */
export class Speech {
  /** tags are the languages of the browser: somebody in London writes numbers and days as in London. */
  constructor(code, tags = []) {
    this.code = code;
    this.words = table();
    this.direction = RIGHT_TO_LEFT.has(code) ? 'rtl' : 'ltr';
    this.tag = tags.find(tag => tag.toLowerCase().startsWith(`${code.toLowerCase()}-`)) ?? code;
  }
  has(key) { return Object.hasOwn(this.words, key); }
  /** The words of any-languages.js, as soon as they were loaded. */
  get own() { return learned[this.code] ?? {}; }
  /** The words of a key with its values. A number is written as in this language. */
  say(key, values = {}) {
    const text = this.own[key] ?? this.words[key]?.[this.code] ?? this.words[key]?.en;
    if (text === undefined) throw new Error(`no words for ${key}`);
    return fill(text, Object.fromEntries(Object.entries(values).map(([name, value]) => [name, typeof value === 'number' ? this.number(value) : value])));
  }
  /** One sentence for an error, a Trouble or a refusal of the solver. */
  sorry(error) {
    const own = [`trouble.${error?.key}`, `trouble.${error?.reason ?? error?.code}`, `reason.${error?.key}`, `reason.${error?.reason ?? error?.code}`].find(key => this.has(key));
    // A solver that is newer than this page may have reasons of its own.
    return this.say(own ?? (error?.name === 'EngineError' ? 'trouble.refused' : 'trouble.unknown'), error?.values);
  }
  /** The words for MotionPlayer or, with pair, for PairPlayer. */
  player(pair = false) {
    const words = Object.fromEntries(Object.keys(PLAYER).map(key => [key, this.say(`player.${key}`)]));
    return { ...words, lang: this.tag, figure: pair ? words.pairFigure : words.figure };
  }
  /** Name of a joint by its number in the files, 20 for the hips, -1 for the whole body. */
  joint(number) { return this.say(`player.${[...Object.keys(JOINT), 'hips'][number] ?? 'body'}`); }

  number(value, options) { return new Intl.NumberFormat(this.tag, options).format(value); }
  /** A number with its unit, which must not be torn apart at the end of a line. Japanese and Chinese write no space between them. */
  unit(value, unit, digits = 0) {
    const text = this.number(value, { style: 'unit', unit, unitDisplay: unit === 'degree' ? 'narrow' : 'short', minimumFractionDigits: digits, maximumFractionDigits: digits });
    return text.replace(/\s/g, /^(ja|zh)/.test(this.code) ? '' : '\u00a0');
  }
  /** Written as on the clock of the player. */
  seconds(value, digits = 1) { return this.say('player.clock', { time: this.number(value, { minimumFractionDigits: digits, maximumFractionDigits: digits }) }).replace(' ', '\u00a0'); }
  length(millimetres) { return this.unit(millimetres / 10, 'centimeter'); }
  metres(value) { return this.unit(value, 'meter'); }
  angle(degrees) { return this.unit(degrees, 'degree'); }
  percent(value) { return this.number(value / 100, { style: 'percent' }); }
  megabytes(bytes) { return this.unit(bytes / 1e6, 'megabyte', bytes < 1e7 ? 1 : 0); }
  date(time) { return new Intl.DateTimeFormat(this.tag, { dateStyle: 'medium', timeStyle: 'short' }).format(time); }
  /** With 24 hours in every language: people compare it between phones, and these may speak different ones. */
  clock(time) { return new Intl.DateTimeFormat(this.tag, { hour: '2-digit', minute: '2-digit', second: '2-digit', hourCycle: 'h23' }).format(time); }
  list(parts) { return Intl.ListFormat ? new Intl.ListFormat(this.tag, { type: 'conjunction' }).format(parts) : parts.join(', '); }
}
