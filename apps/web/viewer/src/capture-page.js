import { StaffLine } from './capture-api.js';
import { DeviceRole } from './capture-device.js';
import { keepClear, readCode } from './capture-dom.js';
import { HostRole } from './capture-host.js';
import { $, say } from './dom.js';

/**
 *   capture.html                the staff member who runs the recording
 *   capture.html#join=XXXX-XXXX a phone or tablet that becomes a camera
 *   capture.html#session=…      the staff page after a reload
 *
 * Browsers never send the part after "#" with a request.
 */
const fragment = new URLSearchParams(location.hash.slice(1));
keepClear($('status'));

let host;

async function staff() {
  say($('status'), '確認しています');
  let me;
  try { me = await StaffLine.me(); } catch (error) { say($('status'), error.message); }
  if (me?.identity) {
    // After a login that had expired, begin afresh; the address keeps the session.
    if (host) return location.reload();
    $('welcome').hidden = true;
    host = new HostRole(me.identity, fragment.get('session'), me.demo === true);
    return;
  }
  $('welcome').hidden = false;
  if (me) say($('status'), me.available === false ? 'このサーバーでは、担当者のログインをいま使えません。' : 'ログインしていません。');
}

if (fragment.has('join')) {
  say($('title'), 'カメラとして参加');
  new DeviceRole(readCode(fragment.get('join')));
} else {
  $('recheck').addEventListener('click', () => { void staff(); });
  $('code-form').addEventListener('submit', event => {
    event.preventDefault();
    const code = readCode($('code-input').value);
    if (!code) { say($('status'), 'コードは8文字です。担当者の画面で確かめてください。'); return; }
    location.hash = `join=${code}`;
  });
  void staff();
}
addEventListener('hashchange', () => location.reload());
