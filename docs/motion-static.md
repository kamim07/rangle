# サーバーなし・通信なしで動きを復元する

復元の計算は、ブラウザの中で行える。端末の外へは何も送らない。計算の中身はサーバー版と同じ`motion`パッケージで、WebAssemblyに変換してある（`cmd/rangle-motion-web`）。

## 組み立てる

Goが要るのは計算プログラムを作るときだけ。`npm run build`はGoがなくても動く。

```bash
cd apps/web/viewer
npm ci
npm run fetch-pose     # 姿勢モデル（40MB）。人を撮るページに必要
npm run build:static   # dist-motion に全部をまとめる
node check-static.mjs  # Chromiumで一通り確かめる
```

`dist-motion`の中身を全部、HTTPSでファイルを配れるサーバーに置く。下の階層でもよく、特別なヘッダー、設定、データベースは要らない。

- HTTPSでない場所では、ブラウザがカメラと保存を許可しない。例外は自分のPCの中だけである。
- **同じアドレスにページを置ける人は、フォルダーが違っても、保存された動きを読める。** ほかの人と共用のアドレスには置かない。
- `.wasm`を圧縮して送るサーバーなら、初めて使う人の受信量が3MB以上減る。
- ほかのサイトの枠（iframe）の中には表示できない。
- 入れ替えるときは、フォルダーごと全部を入れ替える。

GitHub Pagesに置くときは、リポジトリのルートで次を実行する。作業中のファイルには触れない。履歴を残さず毎回1つのコミットに置き換えるので、リポジトリは大きくならない。最初の1回だけ、GitHubの「Settings → Pages」で`gh-pages`の`/ (root)`を選ぶ。

```bash
git=$PWD/.git; export GIT_INDEX_FILE=$(mktemp -u); touch apps/web/viewer/dist-motion/.nojekyll
git -C apps/web/viewer/dist-motion --git-dir=$git --work-tree=. add -Af .
git push -f origin $(git commit-tree $(git write-tree) -m "pages of $(git rev-parse --short HEAD)"):refs/heads/gh-pages
unset GIT_INDEX_FILE
```

`gh-pages`は公開専用の枝で、人が編集するものではない。同じ持ち主のほかのGitHub Pagesとアドレスを共有するので、そこに置いたページからも、保存された動きが読める。

Dockerでは、`RANGLE_MOTION=true`のときだけ計算プログラムを作り、gzip版と一緒に入れる。

## ページから使う

```js
import { Engine } from './viewer/engine.js';
import { Offline } from './viewer/offline.js';

const offline = await Offline.start();          // 使えないときはnull。その場合も計算はできる
await offline?.keep(['engine', 'pose'], { progress: (done, all) => { /* 表示を更新 */ } });

const engine = new Engine();
const { motion, report } = await engine.solve(tracks, { stature: 1.7, signal });
const file = await engine.export(motion, 'bvh'); // csv, trc, bvh, vrma, glb
engine.stop();                                   // メモリを返す
```

- 計算は別のWorkerで1件ずつ行う。ページの操作は止まらない。
- 途中でやめるには`AbortSignal`を渡す。Workerごと終わらせるので、すぐに止まる。別々の撮影を混ぜた記録は、普通の記録より数倍長くかかる。利用者がやめられるボタンを付ける。
- 計算プログラムが異常終了しても、ページは止まらない。呼び出し側にはエラーが返り、次の計算は新しいWorkerで始まる。
- 知らない指定は無視せずに断る。無視すると、頼まれたものと違う計算の結果を返すことになるため。
- エラーの`reason`で言葉を引く。復元できない理由は`testdata/motion/reasons.json`、読み込みや停止は`ENGINE_REASONS`、保存は`OFFLINE_REASONS`にあり、どれも日本語と英語を持つ。

## 通信がないとき

`motion-offline.js`（Service Worker）が、ファイルを端末に保存する。

| まとまり | 大きさ | 保存する時 |
| --- | --- | --- |
| `pages` 画面 | 0.6MB（圧縮するサーバーでは受信量0.2MB） | 最初に開いたとき |
| `engine` 計算プログラム | 4.8MB（gzipで1.3MB） | ページが`keep`を呼んだとき |
| `pose` 姿勢モデル | 54MB | ページが`keep`を呼んだとき |

- 保存するのは、大きさとSHA-256が一覧と合ったファイルだけ。途中で切れたら、続きから受け取る。ページを閉じて後で開いたときも同じ。つながったまま20秒何も届かなければ、つなぎ直す。
- 新しい版は、全部そろってから入れ替える。そろうまでは前の版が動く。変わっていないファイルは受け取り直さない。
- 記録、動き、リンクは保存しない。`status()`で保存量を表示でき、`forget()`で全部を消せる。`motion.html`には、保存量の表示と、消すボタンがある。
- ブラウザの判断で消されることがある。通信のない場所へ行く前に、`status()`で全部そろっているか確かめる。

## 外へ送らないことの確認

姿勢を読み取るライブラリは、起動後しばらくすると、使用状況を開発元へ送ろうとする。止めているのは`connect-src 'self'`というヘッダーの規則だが、Workerはページの規則に従わず、自分のスクリプトに付いた規則だけに従う。普通のファイルサーバーはこのヘッダーを付けないため、Service Workerが付ける。

`check-static.mjs`は、ヘッダーを付けないサーバーの下の階層にフォルダーを置き、Chromiumで75秒観察する。2026年12月の確認では、ライブラリが`odml.pa.googleapis.com`へ送ろうとし、ブラウザがすべて拒否した。通信を見張る中継にも、外部への接続は1件も現れなかった。Service Workerが使えない場合は、姿勢の読み取りをWorkerでは行わず、ページの中で行う。

## 測った結果

Chromium、4コアを他の計算と共有したPCでの値。混雑の影響を避けるため、処理装置を使った時間で示す。

| 記録 | 1回目 | 2回目 | サーバー版 |
| --- | --- | --- | --- |
| 実験室、3台、1.6秒 | 1.1秒 | 0.6秒 | 0.3秒 |
| 実在のダンサー、4台、6秒 | 1.9秒 | 1.7秒 | 0.6秒 |
| 人工の選手、4台、12秒 | 2.9秒 | 2.7秒 | 0.7秒 |
| 人工の選手、6台、30秒 | 6.0秒 | 4.7秒 | — |

- ページのメモリは、4台・12秒の記録で約70MB以下、6台・30秒で約90MB。`stop()`の後は40MB以下に戻る。
- 6台・29秒で、左右の取り違えが続く記録（見つけた中で最も重い例）は、断るまでにサーバー版で12秒かかる。
- 実際のスマホでは測っていない。
- 同じWorkerで8回続けて計算し、結果は毎回同じだった。

同じ記録からは、サーバー版と同じファイルができる。実在のダンサーの記録120件では、111件が1バイトも違わず、9件は同じ理由で断った。そのために`motion`パッケージは`math.Exp`を使わない。Goのこの関数は、サーバーの処理装置（amd64）でだけ別の作りで、最後の桁の違いが計算の途中で広がり、手首が最大191mmずれたことがある。ARMのサーバーでは確かめていない。

## 確かめていないこと

- 実際のスマートフォン、Safari、Firefoxでは動かしていない。
- 処理を遅くした測定は目安で、安い端末のメモリの制限は分からない。
- Dockerイメージ全体の組み立ては、この環境では実行していない。計算プログラムを作る段だけを、同じファイルで再現した。
