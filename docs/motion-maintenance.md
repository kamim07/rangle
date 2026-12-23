# 動き機能の保守

何を変えても、最後に次を通す。忘れた手順の多くは、落ちた検査の文に出る。CIも同じ検査をする。画面を開く検査は、PlaywrightとChromiumがない所では飛ばされ、それでも合格に見える（`npm install --global playwright && playwright install chromium`）。

```bash
go vet ./... && go test ./motion/... ./cmd/... ./internal/takes
npm ci --prefix apps/web/viewer && npm test --prefix apps/web/viewer
python3 clients/python/test_rgm.py && python3 scripts/motion_reference.test.py   # 2つめはnumpyが要る
```

## 画面の言葉と言語

言葉は`apps/web/viewer/src`の`any-words*.js`と`motion-words.js`にある。項目を足したら、全部の言語に足す。言語の足し方は`any-languages.js`の先頭にある。

忘れると、`any-words.test.js`と`any-languages.test.js`が、抜けた項目、壊れた`{ }`、小さい画面からはみ出す言葉を示す。

## 断る理由と限界

理由と日英の文は、`motion/problem.go`（復元）と`motion/compare/words.go`（比較）だけに書く。写しは次で作り直す。ほかの言語の文は`any-words-*.js`に足す。

```bash
go test ./motion -run TestReasonsAreShared -motion.update            # testdata/motion/reasons.json
go test ./motion/compare -run TestReasonsAreShared -compare.update   # testdata/motion/compare-reasons.json
node apps/web/viewer/pack-reasons.mjs                                # 画面が読む写し
```

忘れると、`TestReasonsAreShared`と`any-words.test.js`が落ちる。

限界の数値は、`motion/`の各ファイルに、決めた理由と一緒にある。変えたら測り直し、[精度](motion-accuracy.md#再現する)の表を置き換える。同じ値を写している画面とスクリプトには、もとのファイル名が書いてある（`grep -rnE '[ (/][a-z_]+\.go\b' apps/web/viewer/src scripts`）。

## ファイル形式

**出した形式は変えない。** 古いファイルは、いつまでも同じ動きに読めなければならない。変えるときは先頭の印（RGMは1バイト目、RGKは8文字）を新しくし、古い読み手には拒否させる。読み飛ばしてよい欄は作らない。

1. [仕様書](motion-format.en.md)に書く。
2. 3つの実装を直す: `motion/motion.go`（非圧縮形）・`compact.go`（圧縮形）・`track.go`（RGK）、`apps/web/viewer/src/motion-codec.js`、`clients/python/rgm.py`。
3. 見本を`testdata/motion`と`testdata/motion/edge`に足す。すでにある見本は書き換えない。

忘れると、`TestSharedFixtures`、`motion-codec.test.js`、`test_rgm.py`が落ちる。3つとも、全部の見本を同じバイト列に読めるかを調べる。

## 依存しているもの

| もの | 変える場所 | そのあと |
| --- | --- | --- |
| Go | `go.mod`、`Dockerfile`の2か所、`ml/Dockerfile` | 下の「静的なページ」を作り直す |
| Goの部品 | `go get 名前@版 && go mod tidy` | 冒頭の検査 |
| three.js、esbuild | `npm install --save-exact --prefix apps/web/viewer 名前@版`。three.jsの版は`build.mjs`のライセンス表示にも書く | 冒頭の検査と「静的なページ」 |
| MediaPipe | 同じ命令で`@mediapipe/tasks-vision` | 「静的なページ」と、実写での測り直し |
| 姿勢モデル | `fetch-pose.mjs`の`MODELS`に、版の付いたアドレス、大きさ、SHA-256。違えば`npm run fetch-pose`が断る | 同上 |

MediaPipeは、起動して約1分後に利用状況を開発元へ送ろうとする。`check-static.mjs`は、それが止まることを確かめる。**版を上げたら必ず実行する。** `connect-src 'self'`はどのページでも外さない。

## 静的なページ

```bash
cd apps/web/viewer && npm run fetch-pose && npm run build:static
node check-static.mjs && node check-anywhere.mjs
```

`check-anywhere.mjs`は、本物の計算と姿勢モデルを使い、通信を切って`anywhere.html`を確かめる。`--pictures=`に鏡の前の人の連番JPEGのフォルダーを渡すと、記録までする。できた`dist-motion`を、フォルダーごと全部入れ替える。端末は、一覧の照合値が変わったことを見て新しい版を受け取る。欠けたファイルは`build:static`が名前を出す。ページを増やすときは`build-offline.mjs`の`GROUPS.pages`に足す。Dockerでは`--build-arg RANGLE_MOTION=true`が同じことをする。
