# rangle: movement pages for any file server

Put the whole content of this folder on any web server that serves files over HTTPS, at any address, also in a sub-folder. No program, database or setting is needed there. Then open the address of the folder.

- To try it on your own computer: `python3 -m http.server 8000`, then open `http://127.0.0.1:8000/`. A page opened directly from the disk (`file://`) does not work.
- Without HTTPS browsers allow neither the camera nor storing the pages for use without a network. The own computer is the only exception.
- Everything is calculated on the device of the visitor. The pages contact no other address than yours.
- Everybody who can put pages on the same address (`https://name`) can read what visitors have saved, whatever the folder. That is how browsers work. Use an address of your own, not a folder on one that is shared with others.
- A server that compresses `.wasm` saves each new visitor about 3 MB. Pages of other sites cannot show these in a frame.
- After the first visit the pages open without a network. When you replace files, replace all of them: `motion-offline.js` holds a list with their sizes and checksums, and devices keep the old version until the new one is complete.
- Licences: `LICENSE`, `viewer/THIRD_PARTY_LICENSES.txt`, `viewer/engine/LICENSE`, `viewer/pose/LICENSE` and `viewer/pose/NOTICE`.

# rangle: どのファイルサーバーにも置ける動きのページ

このフォルダーの中身を全部、HTTPSでファイルを配れるウェブサーバーに置きます。場所はどこでもよく、下の階層でもかまいません。プログラム、データベース、設定は要りません。置いたら、そのフォルダーのアドレスを開きます。

- 手元のPCで試すには、`python3 -m http.server 8000`を実行して`http://127.0.0.1:8000/`を開きます。ディスクから直接開いたページ（`file://`）は動きません。
- HTTPSでない場所では、カメラも、通信なしで使うための保存も、ブラウザが許可しません。例外は自分のPCだけです。
- 計算はすべて、見る人の端末の中で行います。置いた場所以外とは通信しません。
- 同じアドレス（`https://名前`）にページを置ける人は、フォルダーが違っても、見る人が保存した動きを読めます。ブラウザの仕組みによるものです。ほかの人と共用のアドレスの下ではなく、自分だけのアドレスに置いてください。
- サーバーが`.wasm`を圧縮して送ると、初めて開く人の受信量が約3MB減ります。ほかのサイトのページの枠（iframe）の中には表示できません。
- 1度開いた後は、通信がなくても開けます。ファイルを入れ替えるときは、全部を入れ替えてください。`motion-offline.js`に大きさと照合値の一覧があり、端末は新しい版がそろうまで前の版を使います。
- ライセンス: `LICENSE`、`viewer/THIRD_PARTY_LICENSES.txt`、`viewer/engine/LICENSE`、`viewer/pose/LICENSE`、`viewer/pose/NOTICE`
