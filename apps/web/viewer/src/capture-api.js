/**
 * All traffic of the capture page. Bodies are JSON, with one exception: a joint
 * track, whose size is fixed by its number of frames. Nothing else is sent.
 */

export const SENTENCES = {
  not_authenticated: 'ログインの期限が切れました。もう一度ログインしてください。',
  publisher_access_denied: 'この操作を行う権限がありません。',
  service_unavailable: 'いまは使えません。少し待ってから、もう一度試してください。',
  rate_limited: '短い時間に何度も試されています。1分ほど待ってください。',
  session_limit: 'ほかの記録でいっぱいです。1分ほど待ってから、もう一度押してください。',
  session_full: 'つなげるのは4台までです。使わない端末を抜いてください。',
  record_running: '前の記録がまだ終わっていません。',
  session_ending: 'この準備はまもなく終わるため、新しい記録は始められません。準備を終えて、もう一度始めてください。',
  record_limit: '保存していない記録が5つあります。準備を終えてから、もう一度始めてください。',
  tracks_missing: '2台以上のデータがまだ届いていません。',
  busy: 'サーバーが別の計算をしています。少し待ってから、もう一度押してください。',
  api_overloaded: 'サーバーが混み合っています。少し待ってから、もう一度押してください。',
  invalid_track: 'データの形式が正しくないため、サーバーが受け取りませんでした。',
  track_outside_record: 'データの時刻が記録と合いません。撮り直してください。',
  record_solved: 'この記録の計算はもう終わっています。次の記録から参加してください。',
  not_solved: '計算の結果がありません。もう一度記録してください。',
  already_stored: 'この記録はもう保存してあります。',
  guardian_link_required: '18歳未満の記録です。先に保護者のリンクを作ってください。',
  viewer_limit: 'この記録には、これ以上リンクを作れません。',
};
const BY_STATUS = {
  400: '入力した内容を確認してください。', 401: SENTENCES.not_authenticated, 403: SENTENCES.publisher_access_denied,
  404: '見つかりません。期限が切れたか、終了しています。', 409: 'いまの状態ではできません。画面を読み込み直してください。',
  413: 'データが大きすぎます。', 422: 'この記録は使えません。撮り直してください。', 429: SENTENCES.rate_limited, 503: SENTENCES.service_unavailable,
};

/** message can be shown to people; status is 0 when the server was not reached. */
export class ServerError extends Error {
  constructor(status, code, message, retryAfter = 0) {
    super(message);
    this.status = status;
    this.code = code;
    this.retryAfter = retryAfter;
  }
}

async function refusal(response) {
  const body = await response.json().catch(() => ({}));
  const code = typeof body.error === 'string' ? body.error : '';
  // Only the solver explains itself in Japanese; other errors are codes.
  const message = typeof body.message === 'string' && body.message ? body.message : SENTENCES[code] ?? BY_STATUS[response.status] ?? 'サーバーで問題が起きました。少し待ってください。';
  return new ServerError(response.status, code, message, Math.min(Number(response.headers.get('Retry-After')) || 0, 30));
}

/**
 * Sends one request and returns the parsed reply, or null without a body.
 * trip receives the times of departure and arrival, for comparing clocks.
 */
export async function send(method, path, { json, track, token, trip, keepalive = false, patience = 15000 } = {}) {
  const headers = {};
  if (token) headers.Authorization = `Bearer ${token}`;
  if (json !== undefined) headers['Content-Type'] = 'application/json';
  if (track) headers['Content-Type'] = 'application/octet-stream';
  let response;
  const sent = performance.now();
  try {
    response = await fetch(path, { method, headers, body: track ?? (json === undefined ? undefined : JSON.stringify(json)), cache: 'no-store',
      redirect: 'error', referrerPolicy: 'no-referrer', credentials: token ? 'omit' : 'same-origin', keepalive, signal: AbortSignal.timeout(patience) });
  } catch {
    throw new ServerError(0, 'unreachable', '通信できませんでした。電波の状態を確認してください。');
  }
  trip?.(sent, performance.now());
  if (!response.ok) throw await refusal(response);
  if (response.status === 204) return null;
  try { return await response.json(); } catch { throw new ServerError(0, 'cut_short', '通信が途中で切れました。もう一度試してください。'); }
}

/** What a capture device may ask. The token exists only in this object. */
export class DeviceLine {
  constructor(clock) { this.clock = clock; this.token = ''; }
  async join(code) {
    const reply = await send('POST', '/api/v1/motion/join', { json: { code } });
    this.token = reply.token;
    return reply;
  }
  /** Replies carry the server's time, so each one also compares the clocks. */
  async heard(method, path, options) {
    let times;
    const reply = await send(method, path, { ...options, token: this.token, trip: (...both) => { times = both; } });
    this.clock.add(...times, reply.now);
    return reply;
  }
  now() { return this.heard('GET', '/api/v1/motion/device', { patience: 5000 }); }
  report(status) { return this.heard('PUT', '/api/v1/motion/device/status', { json: status, patience: 5000 }); }
  upload(number, track) { return send('PUT', `/api/v1/motion/device/records/${number}`, { track, token: this.token, patience: 30000 }); }
  /** Also works while the page is being closed. */
  async leave() {
    const token = this.token;
    this.token = '';
    if (token) await send('DELETE', '/api/v1/motion/device', { token, keepalive: true }).catch(() => {});
  }
}

/** What the staff member who runs the recording may ask. */
export class StaffLine {
  constructor(account) { this.root = `/api/v1/publishers/${encodeURIComponent(account)}/motion`; }
  static async me() { return send('GET', '/api/v1/publisher-auth/me'); }
  at(...parts) { return [this.root, ...parts.map(encodeURIComponent)].join('/'); }

  openSession(trip) { return send('POST', this.at('sessions'), { json: {}, trip }); }
  /** Without results the answer stays small: they are most of it, and a page that asks every second has them. */
  session(id, trip, results = true) { return send('GET', `${this.at('sessions', id)}${results ? '' : '?results=0'}`, { trip, patience: 5000 }); }
  closeSession(id) { return send('DELETE', this.at('sessions', id)); }
  record(id, seconds) { return send('POST', this.at('sessions', id, 'records'), { json: { seconds } }); }
  solve(id, number, stature) { return send('POST', this.at('sessions', id, 'records', number, 'solve'), { json: { stature_cm: stature }, patience: 60000 }); }

  save(take) { return send('POST', this.at('takes'), { json: take }); }
  takes(cursor = '') { return send('GET', this.at('takes') + (cursor ? `?cursor=${encodeURIComponent(cursor)}` : '')); }
  take(id) { return send('GET', this.at('takes', id)); }
  stop(id) { return send('DELETE', this.at('takes', id)); }
  invite(id, viewer) { return send('POST', this.at('takes', id, 'viewers'), { json: viewer }); }
  uninvite(id, viewer) { return send('DELETE', this.at('takes', id, 'viewers', viewer)); }
}
