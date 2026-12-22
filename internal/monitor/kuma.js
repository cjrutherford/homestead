// Homestead's only way into Uptime Kuma (S567, ADR-071). The daemon runs this
// in Kuma's container with `node -e`; the request is JSON on stdin and the
// answer one JSON object on stdout. It uses Kuma's own socket API, never its
// database, and changes only monitors that carry the `homestead` tag.
//
// Before adding a version to VERIFIED, compare server/server.js (getMonitorList,
// getMonitor, getMonitorBeats, add, editMonitor, deleteMonitor, getTags, addTag,
// addMonitorTag, the autoLogin and loginRequired events) and
// Monitor.toJSON in server/model/monitor.js, /api/push in
// server/routers/api-router.js, and run
// HOMESTEAD_KUMA_TEST_IMAGE=<image> go test ./internal/monitor.
const VERIFIED = ['2.5.7', '2.5.13'];
const TAG = 'homestead';
// The tag's value is the key and the monitor's own ID (app:immich@12). A clone
// the owner makes copies the tag but gets another ID, so it stays theirs.
const VALUE = /^(group|(?:app|public|container|health):.+)@(\d+)$/;

const req = JSON.parse(require('fs').readFileSync(0, 'utf8'));
const version = require('/app/package.json').version;
const out = { ok: false, version, verified: VERIFIED.includes(version), actions: [], monitors: [], errors: [] };
const done = (extra) => {
  Object.assign(out, extra);
  process.stdout.write(JSON.stringify(out), () => process.exit(0));
};
const fail = (code, error) => done({ ok: false, code, error: String(error).slice(0, 300) });
setTimeout(() => fail('timeout', 'Uptime Kuma did not finish in time'), 45000);

const { io } = require('/app/node_modules/socket.io-client');
const socket = io('http://127.0.0.1:3001', { transports: ['websocket'], reconnection: false });
let list = {};
socket.on('monitorList', (m) => { list = m; });
socket.on('connect_error', (e) => fail('connect', e.message));
socket.on('loginRequired', () => fail('login', 'Uptime Kuma asks for its own login'));
socket.on('autoLogin', () => main().catch((e) => fail('error', e.message || e)));

async function call(event, ...args) {
  const answer = await new Promise((resolve, reject) => socket.timeout(15000).emit(event, ...args,
    (timedOut, value) => (timedOut ? reject(new Error(event + ' got no answer')) : resolve(value))));
  if (!answer || !answer.ok) throw new Error(event + ': ' + ((answer && answer.msg) || 'refused'));
  return answer;
}

const read = async () => { await call('getMonitorList'); return Object.values(list).sort((a, b) => a.id - b.id); };
const keyOf = (m) => {
  for (const t of m.tags || []) {
    const found = t.name === TAG && VALUE.exec(t.value || '');
    if (found && Number(found[2]) === m.id) return found[1];
  }
  return '';
};
function managed(monitors) {
  const byKey = new Map();
  for (const m of monitors) {
    const key = keyOf(m);
    if (key && !byKey.has(key)) byKey.set(key, m);
  }
  return byKey;
}

const headersOf = (d) => (d.host ? JSON.stringify({ Host: d.host }) : null);
// What Homestead keeps on a managed monitor. Everything else is the owner's.
const fields = (d, parent) => (d.type === 'group'
  ? { name: d.name, type: 'group' }
  : d.type === 'push' ? { name: d.name, type: 'push', parent }
  : { name: d.name, type: d.type, url: d.url, headers: headersOf(d), parent });
const differs = (m, want) => Object.keys(want).some((k) => (m[k] ?? null) !== (want[k] ?? null));

function fresh(d, parent) {
  return {
    interval: 60, retryInterval: 60, resendInterval: 0, maxretries: 2, timeout: 20, maxredirects: 0,
    accepted_statuscodes: d.accept && d.accept.length ? d.accept : ['200-299'],
    notificationIDList: {}, method: 'GET', conditions: [], kafkaProducerBrokers: [],
    kafkaProducerSaslOptions: { mechanism: 'None' }, rabbitmqNodes: [], active: true,
    // Homestead reports once a minute. Three missed reports mean it stopped.
    ...(d.type === 'push' ? { interval: 180, maxretries: 0, pushToken: require('crypto').randomBytes(16).toString('hex') } : {}),
    ...fields(d, parent),
  };
}

// Passes on what Homestead measured. A paused monitor takes no reports.
async function report(m, r) {
  const query = new URLSearchParams({ status: r.up ? 'up' : 'down', msg: r.text || 'OK' });
  const answer = await fetch('http://127.0.0.1:3001/api/push/' + m.pushToken + '?' + query, { signal: AbortSignal.timeout(10000) });
  if (!answer.ok) throw new Error('the report was refused with ' + answer.status);
}

async function main() {
  let monitors = await read();
  const have = managed(monitors);
  const desired = req.monitors || [];
  const write = req.mode === 'sync' && out.verified;
  let tagId;
  const step = async (op, key, name, run) => {
    const action = { op, key, name };
    out.actions.push(action);
    if (!write) return;
    try { await run(); action.done = true; } catch (e) { out.errors.push(key + ': ' + String(e.message || e).slice(0, 200)); }
  };
  const add = async (d, parent) => {
    if (tagId === undefined) {
      const tags = (await call('getTags')).tags.filter((t) => t.name === TAG).sort((a, b) => a.id - b.id);
      tagId = tags.length ? tags[0].id : (await call('addTag', { name: TAG, color: '#2563eb' })).tag.id;
    }
    const id = (await call('add', fresh(d, parent))).monitorID;
    try {
      await call('addMonitorTag', tagId, id, d.key + '@' + id);
    } catch (e) {
      // Untagged it would never be found again.
      await call('deleteMonitor', id, false);
      throw e;
    }
    return id;
  };
  let group = have.has('group') ? have.get('group').id : null;
  // The group first: the others go in it.
  for (const d of [...desired].sort((a, b) => (b.type === 'group') - (a.type === 'group'))) {
    const m = have.get(d.key);
    if (!m) {
      await step('add', d.key, d.name, async () => {
        const id = await add(d, group);
        if (d.type === 'group') group = id;
      });
    } else if (differs(m, fields(d, group))) {
      await step('update', d.key, d.name, async () => {
        const full = (await call('getMonitor', m.id)).monitor;
        await call('editMonitor', { ...full, ...fields(d, group) });
      });
    }
  }
  const wanted = new Set(desired.map((d) => d.key));
  for (const [key, m] of have) {
    if (!wanted.has(key)) await step('remove', key, m.name, () => call('deleteMonitor', m.id, false));
  }
  if (out.actions.some((a) => a.done)) monitors = await read();
  // Reports change no settings, so an unverified version gets them too.
  if (req.mode === 'sync') {
    for (const [key, m] of managed(monitors)) {
      const r = (req.reports || {})[key];
      if (!r || m.type !== 'push' || !m.active) continue;
      try { await report(m, r); } catch (e) { out.errors.push(key + ': ' + String(e.message || e).slice(0, 200)); }
    }
  }
  const ours = new Set([...managed(monitors).values()].map((m) => m.id));
  for (const m of monitors) {
    let beat;
    if (m.active) {
      // A day only when the last hour is empty: a day of beats is large.
      for (const hours of [1, 24]) {
        const beats = (await call('getMonitorBeats', m.id, hours)).data;
        beat = beats[beats.length - 1];
        if (beat) break;
      }
    }
    out.monitors.push({
      id: m.id, key: ours.has(m.id) ? keyOf(m) : '', name: m.name, type: m.type, active: Boolean(m.active),
      status: beat ? Number(beat.status) : -1, message: beat ? String(beat.msg || '').slice(0, 300) : '',
    });
  }
  done({ ok: true });
}
