/* BurstCalc UI — JavaScript vanilla ES2022, tanpa dependensi, tanpa inline handler. */
(() => {
  'use strict';

  // ── Konstanta ────────────────────────────────────────────────────────────
  const STORAGE_KEYS = {
    presets: 'burstcalc.presets.v1',
    journal: 'burstcalc.journal.v1',
    settings: 'burstcalc.settings.v1',
  };
  const MAX_PRESETS = 100;
  const MAX_JOURNAL = 200;
  const DEBOUNCE_MS = 150;
  const TOKEN_IDLE_MS = 5 * 60 * 1000;
  const MAX_IMPORT_BYTES = 2 * 1024 * 1024;
  const VIEWS = ['calc', 'presets', 'journal', 'apply', 'help'];
  const SNIPPET_KEYS = ['rateLimit', 'pppProfile', 'hotspotProfile', 'simpleQueue', 'radius', 'staticIp'];
  const FORMAT_META = {
    'rate-limit': { label: 'Rate-limit', ext: 'txt' },
    'ppp-profile': { label: 'Profil PPP', ext: 'rsc' },
    'hotspot-profile': { label: 'Profil Hotspot', ext: 'rsc' },
    'simple-queue': { label: 'Simple Queue', ext: 'rsc' },
    'radius': { label: 'RADIUS', ext: 'txt' },
    'static-ip': { label: 'IP Statis', ext: 'rsc' },
  };
  const FORMAT_KEYS = Object.keys(FORMAT_META);
  const KIND_LABEL = { ppp: 'Profil PPP', hotspot: 'Profil Hotspot', queue: 'Simple Queue' };
  const TARGET_PATHS = {
    ppp: 'api/v1/router/ppp-profiles',
    hotspot: 'api/v1/router/hotspot-profiles',
    queue: 'api/v1/router/simple-queues',
  };
  const APPLY_PATHS = {
    ppp: 'api/v1/router/apply/ppp-profile',
    hotspot: 'api/v1/router/apply/hotspot-profile',
    queue: 'api/v1/router/apply/simple-queue',
  };
  const QUEUE_FIELDS = ['max-limit', 'burst-limit', 'burst-threshold', 'burst-time', 'limit-at', 'priority'];
  const UUID_RE = /^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$/;
  const PROFILE_RE = /^[A-Za-z0-9._-]{1,64}$/;
  const USERNAME_RE = /^[A-Za-z0-9._@-]{1,64}$/;
  const MAC_RE = /^([0-9A-Fa-f]{2}[:-]){5}[0-9A-Fa-f]{2}$/;
  const IPV4_RE = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/;

  const FALLBACK_INPUT = {
    profileName: 'contoh-5m',
    upload: { maxKbps: 5000, burstRatioPct: 200 },
    download: { maxKbps: 10000, burstRatioPct: 200 },
    thresholdPct: 75, limitAtPct: 50, burstTimeSec: 8, priority: 8,
    username: '', targetIpv4: '', macAddress: '',
  };

  const $ = (id) => document.getElementById(id);

  function h(tag, attrs, ...children) {
    const node = document.createElement(tag);
    if (attrs) {
      for (const [k, v] of Object.entries(attrs)) {
        if (v == null || v === false) continue;
        if (k === 'class') node.className = v;
        else if (k === 'text') node.textContent = v;
        else if (k === 'on') { for (const [ev, fn] of Object.entries(v)) node.addEventListener(ev, fn); }
        else if (k === 'dataset') Object.assign(node.dataset, v);
        else if (v === true) node.setAttribute(k, '');
        else node.setAttribute(k, String(v));
      }
    }
    const append = (c) => {
      if (c == null || c === false) return;
      if (Array.isArray(c)) { c.forEach(append); return; }
      node.append(c.nodeType ? c : document.createTextNode(String(c)));
    };
    children.forEach(append);
    return node;
  }

  function clear(node) { while (node.firstChild) node.removeChild(node.firstChild); }

  function uuid() {
    if (window.crypto && typeof window.crypto.randomUUID === 'function') return window.crypto.randomUUID();
    const b = new Uint8Array(16);
    if (window.crypto && window.crypto.getRandomValues) window.crypto.getRandomValues(b);
    else for (let i = 0; i < 16; i++) b[i] = Math.floor(Math.random() * 256);
    b[6] = (b[6] & 0x0f) | 0x40; b[8] = (b[8] & 0x3f) | 0x80;
    const x = Array.from(b, (v) => v.toString(16).padStart(2, '0')).join('');
    return `${x.slice(0, 8)}-${x.slice(8, 12)}-${x.slice(12, 16)}-${x.slice(16, 20)}-${x.slice(20)}`;
  }

  function nowIso() { return new Date().toISOString(); }

  function stamp() {
    const d = new Date(), p = (n) => String(n).padStart(2, '0');
    return `${d.getFullYear()}${p(d.getMonth() + 1)}${p(d.getDate())}-${p(d.getHours())}${p(d.getMinutes())}${p(d.getSeconds())}`;
  }

  function formatLocalTime(iso) {
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return String(iso || '-');
    try {
      return new Intl.DateTimeFormat('id-ID', { dateStyle: 'medium', timeStyle: 'medium' }).format(d) + ' (waktu lokal)';
    } catch (_) { return d.toLocaleString() + ' (waktu lokal)'; }
  }

  function truncate(s, max) { s = String(s || ''); return s.length > max ? s.slice(0, max - 1) + '…' : s; }
  function isPrintable(s, max) {
    if (typeof s !== 'string' || s.length > max) return false;
    for (let i = 0; i < s.length; i++) {
      const c = s.charCodeAt(i);
      if (c < 0x20 || c > 0x7e) return false;
    }
    return true;
  }

  function toast(message, isError) {
    const region = $('toast-region');
    if (!region) return;
    const node = h('div', { class: 'toast' + (isError ? ' is-error' : ''), text: message });
    region.append(node);
    setTimeout(() => { node.remove(); }, isError ? 5000 : 3200);
  }

  async function api(path, opts = {}) {
    const headers = {};
    const init = { method: opts.method || 'GET', headers, cache: 'no-store' };
    if (opts.body !== undefined) {
      headers['Content-Type'] = 'application/json';
      init.body = JSON.stringify(opts.body);
    }
    if (opts.token !== undefined) headers['Authorization'] = 'Bearer ' + opts.token;
    let res;
    try {
      res = await fetch(path, init);
    } catch (_) {
      setOffline(true);
      const err = new Error('Server BurstCalc tidak terjangkau. Periksa koneksi lalu coba lagi.');
      err.code = 'network_error'; err.status = 0;
      throw err;
    }
    setOffline(false);
    let data = null;
    let text = '';
    try { text = await res.text(); } catch (_) { /* abaikan */ }
    if (text) { try { data = JSON.parse(text); } catch (_) { data = null; } }
    if (!res.ok) {
      const e = (data && data.error) ? data.error : {};
      const err = new Error(e.message || `Permintaan gagal (HTTP ${res.status}).`);
      err.status = res.status;
      err.code = e.code || 'http_error';
      err.details = e.details;
      err.requestId = e.requestId || res.headers.get('X-Request-Id') || '';
      err.retryAfter = res.headers.get('Retry-After');
      throw err;
    }
    return data;
  }

  function setOffline(offline) {
    const banner = $('conn-banner');
    if (banner) banner.hidden = !offline;
  }

  async function copyText(text, okMessage) {
    try {
      if (navigator.clipboard && window.isSecureContext) {
        await navigator.clipboard.writeText(text);
      } else {
        const ta = h('textarea', { readonly: true, class: 'visually-hidden' });
        ta.value = text;
        document.body.append(ta);
        ta.select();
        const ok = document.execCommand('copy');
        ta.remove();
        if (!ok) throw new Error('copy gagal');
      }
      toast(okMessage || 'Tersalin ke clipboard.');
    } catch (_) {
      toast('Gagal menyalin otomatis. Pilih teks lalu salin manual.', true);
    }
  }

  function downloadFile(filename, content, mime) {
    const blob = new Blob([content], { type: mime || 'text/plain;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const a = h('a', { href: url, download: filename, class: 'visually-hidden' });
    document.body.append(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(url), 1500);
  }

  function downloadText(filename, text) { downloadFile(filename, text, 'text/plain;charset=utf-8'); }
  function downloadJson(filename, value) { downloadFile(filename, JSON.stringify(value, null, 2) + '\n', 'application/json;charset=utf-8'); }

  function safeFilenamePart(s) { return String(s || 'burstcalc').replace(/[^A-Za-z0-9._-]/g, '_').slice(0, 64) || 'burstcalc'; }

  // ── Format angka & queue (mirror aturan server) ──────────────────────────
  function fmtRate(kbps) {
    if (!Number.isFinite(kbps) || kbps <= 0) return '0';
    return (kbps >= 1000 && kbps % 1000 === 0) ? `${kbps / 1000}M` : `${kbps}k`;
  }
  function fmtRateK(kbps) { return (!Number.isFinite(kbps) || kbps <= 0) ? '0' : `${kbps}k`; }
  function fmtRatePair(rx, tx) { return `${fmtRate(rx)}/${fmtRate(tx)}`; }
  function fmtRatePairK(rx, tx) { return `${fmtRateK(rx)}/${fmtRateK(tx)}`; }
  function displayRate(kbps, alwaysK) { return `${alwaysK ? fmtRateK(kbps) : fmtRate(kbps)} (${kbps} kbps)`; }

  function queueValues(result) {
    const i = result.input, u = result.upload, d = result.download;
    return [
      ['max-limit', fmtRatePair(u.maxKbps, d.maxKbps)],
      ['burst-limit', fmtRatePair(u.burstKbps, d.burstKbps)],
      ['burst-threshold', fmtRatePairK(u.thresholdKbps, d.thresholdKbps)],
      ['burst-time', `${i.burstTimeSec}s/${i.burstTimeSec}s`],
      ['limit-at', fmtRatePairK(u.limitAtKbps, d.limitAtKbps)],
      ['priority', String(i.priority)],
    ];
  }
  function queueString(result) { return queueValues(result).map(([k, v]) => `${k}=${v}`).join(' '); }
  function parseQueueString(raw) {
    const map = {};
    for (const tok of String(raw || '').trim().split(/\s+/)) {
      const idx = tok.indexOf('=');
      if (idx > 0) map[tok.slice(0, idx)] = tok.slice(idx + 1);
    }
    return map;
  }
  function newValueForTarget(kind, result) {
    return kind === 'queue' ? queueString(result) : result.snippets.rateLimit;
  }
  function diffRowsForTarget(kind, result, currentValue) {
    const next = newValueForTarget(kind, result);
    if (kind !== 'queue') {
      const old = String(currentValue || '');
      return [{ field: 'rate-limit', old, next, changed: old.trim() !== next.trim() }];
    }
    const oldMap = parseQueueString(currentValue);
    return queueValues(result).map(([field, val]) => ({ field, old: oldMap[field] ?? '(tidak ada)', next: val, changed: (oldMap[field] ?? '') !== val }));
  }

  // ── State ────────────────────────────────────────────────────────────────
  const state = {
    meta: null,
    bootstrapped: false,
    defaultPresets: [],
    presets: [],
    presetsCorruptRaw: null,
    journal: [],
    journalCorruptRaw: null,
    settings: { view: 'calc', targetKind: 'ppp' },
    settingsWritable: true,
    currentView: 'calc',
    input: null,
    result: null,
    resultValid: false,
    snippetFormat: 'rate-limit',
    calcSeq: 0,
    calcTimer: null,
    token: '',
    tokenTimer: null,
    targets: [],
    targetsKind: '',
    selectedTargetId: '',
    selectedTarget: null,
    targetsLoading: false,
    applyBusy: false,
    restoreCandidate: null,
    modalCleanup: null,
    journalFilter: 'all',
  };

  // ── Penyimpanan lokal ────────────────────────────────────────────────────
  function readStorage(key) {
    let raw;
    try { raw = window.localStorage.getItem(key); } catch (_) { return { status: 'empty', raw: null, value: null }; }
    if (raw == null) return { status: 'empty', raw: null, value: null };
    try {
      const parsed = JSON.parse(raw);
      if (!parsed || typeof parsed !== 'object' || parsed.schemaVersion !== 1) return { status: 'corrupt', raw, value: null };
      return { status: 'ok', raw, value: parsed };
    } catch (_) { return { status: 'corrupt', raw, value: null }; }
  }

  function writeStorage(key, value) {
    try { window.localStorage.setItem(key, JSON.stringify(value)); return true; }
    catch (_) { toast('Penyimpanan browser penuh atau diblokir; data tidak tersimpan.', true); return false; }
  }

  function loadStoredData() {
    const p = readStorage(STORAGE_KEYS.presets);
    if (p.status === 'ok' && Array.isArray(p.value.presets)) {
      state.presets = p.value.presets.filter(validStoredPreset);
      // Bila isi tidak konsisten, anggap korup agar tidak tertimpa diam-diam.
      if (state.presets.length !== p.value.presets.length) { state.presets = []; state.presetsCorruptRaw = p.raw; }
    } else if (p.status === 'corrupt') { state.presetsCorruptRaw = p.raw; state.presets = []; }

    const j = readStorage(STORAGE_KEYS.journal);
    if (j.status === 'ok' && Array.isArray(j.value.entries)) {
      state.journal = j.value.entries.filter(validStoredJournal);
      if (state.journal.length !== j.value.entries.length) { state.journal = []; state.journalCorruptRaw = j.raw; }
    } else if (j.status === 'corrupt') { state.journalCorruptRaw = j.raw; state.journal = []; }

    const s = readStorage(STORAGE_KEYS.settings);
    if (s.status === 'ok') {
      const v = (VIEWS.includes(s.value.view) ? s.value.view : 'calc');
      const k = (KIND_LABEL[s.value.targetKind] ? s.value.targetKind : 'ppp');
      state.settings = { view: v, targetKind: k };
    } else if (s.status === 'corrupt') {
      state.settingsWritable = false;
    }
  }

  function savePresets() {
    if (state.presetsCorruptRaw != null) return false;
    return writeStorage(STORAGE_KEYS.presets, { schemaVersion: 1, presets: state.presets });
  }
  function saveJournal() {
    if (state.journalCorruptRaw != null) return false;
    return writeStorage(STORAGE_KEYS.journal, { schemaVersion: 1, entries: state.journal });
  }
  function saveSettings() {
    if (!state.settingsWritable) return;
    writeStorage(STORAGE_KEYS.settings, {
      schemaVersion: 1, view: state.currentView, targetKind: state.settings.targetKind,
    });
  }

  function validStoredPreset(p) {
    return !!p && typeof p === 'object' && p.schemaVersion === 1 && UUID_RE.test(String(p.id || '')) &&
      typeof p.name === 'string' && p.name.trim().length >= 1 && p.name.length <= 64 &&
      typeof p.updatedAt === 'string' && validateInputShape(p.input).length === 0;
  }
  function validStoredJournal(e) {
    return !!e && typeof e === 'object' && e.schemaVersion === 1 && UUID_RE.test(String(e.id || '')) &&
      ['calc', 'apply', 'restore'].includes(e.kind) && typeof e.createdAt === 'string' && !Number.isNaN(Date.parse(e.createdAt)) &&
      typeof e.summary === 'string' && e.summary.length <= 160 && validResultShape(e.result);
  }

  // ── Validasi sisi klien untuk import/backup ──────────────────────────────
  function isIntIn(v, lo, hi) { return Number.isInteger(v) && v >= lo && v <= hi; }
  function validIPv4(s) {
    const m = IPV4_RE.exec(s); if (!m) return false;
    for (let i = 1; i <= 4; i++) { const n = Number(m[i]); if (n < 0 || n > 255) return false; if (m[i].length > 1 && m[i][0] === '0') return false; }
    return true;
  }
  function validateInputShape(input) {
    const errs = [];
    if (!input || typeof input !== 'object') return ['input'];
    if (typeof input.profileName !== 'string' || !PROFILE_RE.test(input.profileName)) errs.push('profileName');
    for (const dir of ['upload', 'download']) {
      const d = input[dir];
      if (!d || typeof d !== 'object') { errs.push(dir); continue; }
      if (!isIntIn(d.maxKbps, 64, 10000000)) errs.push(dir + '.maxKbps');
      if (!isIntIn(d.burstRatioPct, 100, 400)) errs.push(dir + '.burstRatioPct');
    }
    if (!isIntIn(input.thresholdPct, 10, 95)) errs.push('thresholdPct');
    if (!isIntIn(input.limitAtPct, 1, 100)) errs.push('limitAtPct');
    if (!isIntIn(input.burstTimeSec, 1, 60)) errs.push('burstTimeSec');
    if (!isIntIn(input.priority, 1, 8)) errs.push('priority');
    if (typeof input.username !== 'string' || (input.username !== '' && !USERNAME_RE.test(input.username))) errs.push('username');
    if (typeof input.targetIpv4 !== 'string' || (input.targetIpv4 !== '' && !validIPv4(input.targetIpv4))) errs.push('targetIpv4');
    if (typeof input.macAddress !== 'string' || (input.macAddress !== '' && !MAC_RE.test(input.macAddress))) errs.push('macAddress');
    return errs;
  }
  function validResultShape(r) {
    if (!r || typeof r !== 'object') return false;
    if (validateInputShape(r.input).length > 0) return false;
    for (const dir of ['upload', 'download']) {
      const d = r[dir];
      if (!d || !['maxKbps', 'burstKbps', 'thresholdKbps', 'limitAtKbps'].every((k) => Number.isInteger(d[k]) && d[k] >= 0)) return false;
    }
    if (!r.snippets || typeof r.snippets !== 'object') return false;
    if (!SNIPPET_KEYS.every((k) => typeof r.snippets[k] === 'string')) return false;
    if (!Array.isArray(r.warnings) || !r.warnings.every((w) => typeof w === 'string')) return false;
    return typeof r.resultId === 'string';
  }

  // ── Tampilan calc ────────────────────────────────────────────────────────
  function readFormInput() {
    const kbps = (id) => {
      const raw = $(id).value.trim(); if (raw === '') return 0;
      const n = Number(raw); return Number.isFinite(n) ? Math.round(n * 1000) : 0;
    };
    const int = (id) => {
      const raw = $(id).value.trim(); if (raw === '') return 0;
      const n = Number(raw); return Number.isFinite(n) ? Math.round(n) : 0;
    };
    return {
      profileName: $('f-profileName').value.trim(),
      upload: { maxKbps: kbps('f-uploadMax'), burstRatioPct: int('f-uploadRatio') },
      download: { maxKbps: kbps('f-downloadMax'), burstRatioPct: int('f-downloadRatio') },
      thresholdPct: int('f-thresholdPct'),
      limitAtPct: int('f-limitAtPct'),
      burstTimeSec: int('f-burstTimeSec'),
      priority: int('f-priority'),
      username: $('f-username').value.trim(),
      targetIpv4: $('f-targetIpv4').value.trim(),
      macAddress: $('f-macAddress').value.trim(),
    };
  }

  function fillForm(input) {
    const inp = input || FALLBACK_INPUT;
    $('f-profileName').value = inp.profileName || '';
    $('f-uploadMax').value = inp.upload.maxKbps ? String(inp.upload.maxKbps / 1000) : '';
    $('f-downloadMax').value = inp.download.maxKbps ? String(inp.download.maxKbps / 1000) : '';
    $('f-uploadRatio').value = String(inp.upload.burstRatioPct || 200);
    $('f-downloadRatio').value = String(inp.download.burstRatioPct || 200);
    $('f-thresholdPct').value = String(inp.thresholdPct || 75);
    $('f-limitAtPct').value = String(inp.limitAtPct || 50);
    $('f-burstTimeSec').value = String(inp.burstTimeSec || 8);
    $('f-priority').value = String(inp.priority || 8);
    $('f-username').value = inp.username || '';
    $('f-targetIpv4').value = inp.targetIpv4 || '';
    $('f-macAddress').value = inp.macAddress || '';
    updateRangeOutputs();
    clearCalcErrors();
  }

  function updateRangeOutputs() {
    $('out-uploadRatio').textContent = $('f-uploadRatio').value + '%';
    $('out-downloadRatio').textContent = $('f-downloadRatio').value + '%';
    $('out-thresholdPct').textContent = $('f-thresholdPct').value + '%';
    $('out-limitAtPct').textContent = $('f-limitAtPct').value + '%';
  }

  const FIELD_INPUT_MAP = {
    'profileName': 'f-profileName',
    'upload.maxKbps': 'f-uploadMax', 'upload.burstRatioPct': 'f-uploadRatio',
    'download.maxKbps': 'f-downloadMax', 'download.burstRatioPct': 'f-downloadRatio',
    'thresholdPct': 'f-thresholdPct', 'limitAtPct': 'f-limitAtPct',
    'burstTimeSec': 'f-burstTimeSec', 'priority': 'f-priority',
    'username': 'f-username', 'targetIpv4': 'f-targetIpv4', 'macAddress': 'f-macAddress',
  };
  const FIELD_LABEL_MAP = {
    'profileName': 'Nama profil', 'upload.maxKbps': 'Upload max', 'upload.burstRatioPct': 'Rasio burst upload',
    'download.maxKbps': 'Download max', 'download.burstRatioPct': 'Rasio burst download',
    'thresholdPct': 'Threshold', 'limitAtPct': 'Limit-at', 'burstTimeSec': 'Burst time',
    'priority': 'Priority', 'username': 'Username', 'targetIpv4': 'Target IPv4', 'macAddress': 'MAC address',
  };

  function clearCalcErrors() {
    for (const id of Object.values(FIELD_INPUT_MAP)) {
      const n = $(id); if (n) n.removeAttribute('aria-invalid');
    }
    $('calc-errors').hidden = true;
    clear($('calc-error-list'));
  }

  function showCalcErrors(details) {
    clearCalcErrors();
    const list = $('calc-error-list');
    const errs = Array.isArray(details) ? details : [];
    if (!errs.length) {
      $('calc-errors').hidden = false;
      list.append(h('li', { text: 'Input tidak valid.' }));
      return;
    }
    for (const fe of errs) {
      const field = String(fe.field || '');
      const id = FIELD_INPUT_MAP[field];
      if (id) { const n = $(id); if (n) n.setAttribute('aria-invalid', 'true'); }
      const label = FIELD_LABEL_MAP[field] || field || 'Input';
      list.append(h('li', { text: `${label}: ${fe.message || 'tidak valid'}` }));
    }
    $('calc-errors').hidden = false;
  }

  function setCalcStatus(text, cls) {
    const n = $('calc-status');
    n.textContent = text;
    n.className = 'status-note' + (cls ? ' ' + cls : '');
  }

  function renderResult(result) {
    state.result = result;
    const u = result.upload, d = result.download;
    $('rate-limit-value').textContent = result.snippets.rateLimit;
    $('sum-upload-max').textContent = displayRate(u.maxKbps, false);
    $('sum-upload-burst').textContent = displayRate(u.burstKbps, false);
    $('sum-upload-threshold').textContent = displayRate(u.thresholdKbps, true);
    $('sum-upload-limit').textContent = displayRate(u.limitAtKbps, true);
    $('sum-download-max').textContent = displayRate(d.maxKbps, false);
    $('sum-download-burst').textContent = displayRate(d.burstKbps, false);
    $('sum-download-threshold').textContent = displayRate(d.thresholdKbps, true);
    $('sum-download-limit').textContent = displayRate(d.limitAtKbps, true);
    $('sum-result-id').textContent = 'ResultID: ' + result.resultId;

    const warn = $('calc-warnings');
    if (Array.isArray(result.warnings) && result.warnings.length) {
      warn.textContent = result.warnings.join(' ');
      warn.hidden = false;
    } else { warn.hidden = true; warn.textContent = ''; }

    $('calc-fatal').hidden = true;
    $('result-stale-note').hidden = true;
    renderSnippet();
  }

  function selectSnippetFormat(format) {
    if (!FORMAT_KEYS.includes(format)) format = 'rate-limit';
    state.snippetFormat = format;
    for (const btn of document.querySelectorAll('.snippet-tab')) {
      const active = btn.dataset.format === format;
      btn.setAttribute('aria-selected', active ? 'true' : 'false');
      btn.tabIndex = active ? 0 : -1;
    }
    $('snippet-panel').setAttribute('aria-labelledby', 'tab-' + format);
    renderSnippet();
  }

  function currentSnippet() {
    const r = state.result;
    if (!r) return '';
    const key = {
      'rate-limit': 'rateLimit', 'ppp-profile': 'pppProfile', 'hotspot-profile': 'hotspotProfile',
      'simple-queue': 'simpleQueue', 'radius': 'radius', 'static-ip': 'staticIp',
    }[state.snippetFormat];
    return (r.snippets && r.snippets[key]) || '';
  }

  function renderSnippet() {
    const text = currentSnippet();
    $('snippet-code').textContent = text || 'Snippet akan tampil setelah perhitungan berhasil.';
    const meta = FORMAT_META[state.snippetFormat];
    $('snippet-meta').textContent = state.result ? `${meta ? meta.label : state.snippetFormat} · hasil ${state.result.input.profileName}` : '';
  }

  function scheduleCalc() {
    state.resultValid = false;
    updateApplyPreview();
    const offline = !$('conn-banner').hidden;
    if (state.result) $('result-stale-note').hidden = !offline;
    setCalcStatus('Menunggu perubahan…', '');
    clearTimeout(state.calcTimer);
    state.calcTimer = setTimeout(runCalc, DEBOUNCE_MS);
  }

  async function runCalc() {
    clearTimeout(state.calcTimer);
    const seq = ++state.calcSeq;
    const input = readFormInput();
    state.input = input;
    state.resultValid = false;
    updateApplyPreview();
    setCalcStatus('Menghitung…', '');
    try {
      const result = await api('api/v1/calc', { method: 'POST', body: input });
      if (seq !== state.calcSeq) return;
      state.resultValid = true;
      clearCalcErrors();
      $('result-stale-note').hidden = true;
      renderResult(result);
      setCalcStatus('Hasil terbaru.', 'is-ok');
      updateApplyPreview();
    } catch (err) {
      if (seq !== state.calcSeq) return;
      state.resultValid = false;
      if (err.code === 'validation_failed') {
        showCalcErrors(err.details);
        setCalcStatus('Input belum valid.', 'is-error');
        $('calc-fatal').hidden = true;
        $('result-stale-note').hidden = !state.result;
        if (state.result) {
          $('calc-fatal').textContent = 'Perbaiki input di atas. Hasil yang tampil masih dari input valid sebelumnya.';
          $('calc-fatal').hidden = false;
        }
      } else if (err.status === 0) {
        setCalcStatus('Server tidak terjangkau.', 'is-error');
        $('calc-fatal').hidden = true;
        $('result-stale-note').hidden = !state.result;
      } else {
        setCalcStatus('Perhitungan gagal.', 'is-error');
        $('calc-fatal').textContent = err.message + (err.requestId ? ` (request ID: ${err.requestId})` : '');
        $('calc-fatal').hidden = false;
      }
      renderSnippet();
      updateApplyPreview();
    }
  }

  // ── Preset ───────────────────────────────────────────────────────────────
  function quickRatePreview(input) {
    try {
      const u = input.upload, d = input.download;
      const burst = (x) => Math.floor((x.maxKbps * x.burstRatioPct + 50) / 100);
      const thr = (x) => Math.floor((x.maxKbps * input.thresholdPct + 50) / 100);
      const lim = (x) => Math.floor((x.maxKbps * input.limitAtPct + 50) / 100);
      const bt = input.burstTimeSec;
      return `${fmtRatePair(u.maxKbps, d.maxKbps)} ${fmtRatePair(burst(u), burst(d))} ` +
        `${fmtRatePairK(thr(u), thr(d))} ${bt}/${bt} ${input.priority} ${fmtRatePairK(lim(u), lim(d))}`;
    } catch (_) { return ''; }
  }

  function loadInputIntoCalc(input) {
    fillForm(input);
    switchView('calc');
    setCalcStatus('Menghitung…', '');
    runCalc();
  }

  function saveQuickPreset(nameRaw) {
    const name = String(nameRaw || '').trim();
    if (name.length < 1 || name.length > 64) { toast('Nama preset harus 1–64 karakter.', true); return false; }
    if (!state.resultValid || !state.result) { toast('Hitung input yang valid terlebih dahulu sebelum menyimpan preset.', true); return false; }
    if (state.presetsCorruptRaw != null) { toast('Data preset lama tidak dikenali. Unduh atau reset dulu sebelum menyimpan preset baru.', true); return false; }
    if (state.presets.length >= MAX_PRESETS) { toast(`Batas ${MAX_PRESETS} preset sudah tercapai. Hapus satu preset dulu.`, true); return false; }
    const lower = name.toLowerCase();
    if (state.presets.some((p) => p.name.toLowerCase() === lower)) {
      toast(`Preset dengan nama "${name}" sudah ada (nama unik tanpa membedakan huruf besar/kecil).`, true); return false;
    }
    const preset = { schemaVersion: 1, id: uuid(), name, input: structuredCloneCompat(state.result.input), updatedAt: nowIso() };
    state.presets.unshift(preset);
    if (!savePresets()) { state.presets.shift(); return false; }
    renderPresets();
    toast(`Preset "${name}" disimpan.`);
    return true;
  }

  function structuredCloneCompat(v) { return JSON.parse(JSON.stringify(v)); }

  function renderPresets() {
    // Banner data korup.
    const pWarn = $('presets-storage-warning');
    pWarn.hidden = state.presetsCorruptRaw == null;
    if (state.presetsCorruptRaw != null) {
      $('presets-warning-text').textContent = 'Data preset lama memakai schema tidak dikenal atau rusak sehingga tidak ditimpa. Unduh data lama sebelum reset.';
    }

    // Preset bawaan.
    const defList = $('default-presets-list');
    clear(defList);
    if (!state.defaultPresets.length) {
      defList.append(h('div', { class: 'empty-state', text: 'Preset bawaan belum dimuat dari server.' }));
    }
    for (const p of state.defaultPresets) {
      defList.append(h('div', { class: 'item-card' },
        h('div', { class: 'item-head' },
          h('div', null, h('div', { class: 'item-title', text: p.name }), h('div', { class: 'item-meta', text: `Bawaan server · profil ${p.input.profileName}` })),
          h('span', { class: 'badge badge-info', text: 'Bawaan' }),
        ),
        h('div', { class: 'item-value', text: quickRatePreview(p.input) }),
        h('div', { class: 'item-actions' },
          h('button', { type: 'button', class: 'btn btn-small btn-primary', text: 'Pakai preset', on: { click: () => loadInputIntoCalc(p.input) } }),
          h('button', { type: 'button', class: 'btn btn-small', text: 'Salin ke preset saya', on: { click: () => { $('preset-name-input').value = p.name; $('preset-add-form').requestSubmit(); } } }),
        ),
      ));
    }

    // Preset pengguna.
    const list = $('user-presets-list');
    clear(list);
    const q = $('preset-search').value.trim().toLowerCase();
    const filtered = state.presets.filter((p) => !q || p.name.toLowerCase().includes(q));
    $('preset-count').textContent = `${state.presets.length}/${MAX_PRESETS}`;
    if (!state.presets.length) {
      list.append(h('div', { class: 'empty-state', text: 'Belum ada preset saya. Hitung di kalkulator lalu simpan preset.' }));
    } else if (!filtered.length) {
      list.append(h('div', { class: 'empty-state', text: `Tidak ada preset yang cocok dengan "${q}".` }));
    }
    for (const p of filtered) {
      list.append(h('div', { class: 'item-card' },
        h('div', { class: 'item-head' },
          h('div', null, h('div', { class: 'item-title', text: p.name }), h('div', { class: 'item-meta', text: `Profil ${p.input.profileName} · diperbarui ${formatLocalTime(p.updatedAt)}` })),
          h('span', { class: 'badge badge-soft', text: 'Saya' }),
        ),
        h('div', { class: 'item-value', text: quickRatePreview(p.input) }),
        h('div', { class: 'item-actions' },
          h('button', { type: 'button', class: 'btn btn-small btn-primary', text: 'Pakai', on: { click: () => loadInputIntoCalc(p.input) } }),
          h('button', {
            type: 'button', class: 'btn btn-small', text: 'Timpa dengan input ini',
            on: { click: () => {
              if (!state.resultValid || !state.result) { toast('Hitung input valid terlebih dahulu sebelum menimpa preset.', true); return; }
              if (!window.confirm(`Timpa preset "${p.name}" dengan input kalkulator saat ini?`)) return;
              p.input = structuredCloneCompat(state.result.input); p.updatedAt = nowIso();
              savePresets(); renderPresets(); toast(`Preset "${p.name}" diperbarui.`);
            } },
          }),
          h('button', {
            type: 'button', class: 'btn btn-small btn-danger', text: 'Hapus',
            on: { click: () => {
              if (!window.confirm(`Hapus preset "${p.name}"?`)) return;
              state.presets = state.presets.filter((x) => x.id !== p.id);
              savePresets(); renderPresets(); toast(`Preset "${p.name}" dihapus.`);
            } },
          }),
        ),
      ));
    }
  }

  function buildBackup() {
    return { schemaVersion: 1, exportedAt: nowIso(), presets: state.presets, journal: state.journal };
  }

  function exportBackup() {
    downloadJson(`burstcalc-backup-${stamp()}.json`, buildBackup());
    $('presets-backup-note').textContent = 'Backup JSON berisi preset dan journal telah dibuat.';
    toast('Backup JSON diekspor.');
  }

  async function importBackupFile(file) {
    if (!file) return;
    if (file.size > MAX_IMPORT_BYTES) { toast('File backup melebihi 2 MiB.', true); return; }
    let obj;
    try { obj = JSON.parse(await file.text()); }
    catch (_) { toast('File bukan JSON yang valid.', true); return; }
    if (!obj || typeof obj !== 'object' || Array.isArray(obj)) { toast('Struktur backup tidak dikenali.', true); return; }
    if (obj.schemaVersion !== 1) { toast('Schema version backup tidak didukung (wajib 1). Data lama tidak diubah.', true); return; }
    if (!Array.isArray(obj.presets) || !Array.isArray(obj.journal)) { toast('Backup wajib memuat array presets dan journal.', true); return; }
    if (obj.presets.length > MAX_PRESETS || obj.journal.length > MAX_JOURNAL) {
      toast(`Backup melebihi batas (${MAX_PRESETS} preset, ${MAX_JOURNAL} journal). Data lama tidak diubah.`, true); return;
    }
    const seenNames = new Set();
    for (const p of obj.presets) {
      if (!validStoredPreset(p)) { toast('Backup memuat preset tidak valid atau di luar rentang. Data lama tidak diubah.', true); return; }
      const key = p.name.toLowerCase();
      if (seenNames.has(key)) { toast('Backup memuat nama preset duplikat. Data lama tidak diubah.', true); return; }
      seenNames.add(key);
    }
    for (const e of obj.journal) {
      if (!validStoredJournal(e)) { toast('Backup memuat entri journal tidak valid atau di luar rentang. Data lama tidak diubah.', true); return; }
    }
    if (state.presetsCorruptRaw != null || state.journalCorruptRaw != null) {
      if (!window.confirm('Data lokal lama berstatus tidak dikenali dan belum diunduh. Tetap impor backup dan ganti data lama?')) return;
    } else if (!window.confirm('Impor backup akan mengganti semua preset dan journal di browser ini. Lanjutkan?')) return;
    state.presets = obj.presets.map((p) => ({ ...p, name: p.name.trim() }));
    state.journal = obj.journal.slice();
    state.presetsCorruptRaw = null; state.journalCorruptRaw = null;
    savePresets(); saveJournal();
    renderPresets(); renderJournal();
    $('presets-backup-note').textContent = 'Backup berhasil diimpor.';
    toast('Backup berhasil diimpor.');
  }

  function resetKey(key) {
    try { window.localStorage.removeItem(key); } catch (_) { /* abaikan */ }
  }

  function resetAllLocal() {
    if (!window.confirm('Reset semua data lokal (preset, journal, pengaturan)? Tindakan ini tidak dapat dibatalkan.')) return;
    resetKey(STORAGE_KEYS.presets); resetKey(STORAGE_KEYS.journal); resetKey(STORAGE_KEYS.settings);
    state.presets = []; state.journal = []; state.presetsCorruptRaw = null; state.journalCorruptRaw = null;
    state.settings = { view: state.currentView, targetKind: 'ppp' };
    state.settingsWritable = true;
    $('target-kind').value = 'ppp';
    state.journalFilter = 'all'; $('journal-filter').value = 'all';
    renderPresets(); renderJournal(); saveSettings();
    toast('Data lokal berhasil direset.');
  }

  // ── Journal ──────────────────────────────────────────────────────────────
  function addJournal(entry) {
    if (state.journalCorruptRaw != null) {
      toast('Journal lama tidak dikenali dan belum direset; entri baru tidak disimpan.', true);
      return false;
    }
    const full = {
      schemaVersion: 1, id: uuid(), createdAt: nowIso(), kind: entry.kind,
      summary: truncate(entry.summary, 160), result: entry.result,
      targetKind: entry.targetKind || '', targetName: entry.targetName || '',
      previousValue: entry.previousValue || '', appliedValue: entry.appliedValue || '',
    };
    state.journal.unshift(full);
    if (state.journal.length > MAX_JOURNAL) state.journal.length = MAX_JOURNAL;
    saveJournal();
    renderJournal();
    return true;
  }

  function renderJournal() {
    const jWarn = $('journal-storage-warning');
    jWarn.hidden = state.journalCorruptRaw == null;
    const list = $('journal-list');
    clear(list);
    const filter = state.journalFilter;
    const entries = state.journal.filter((e) => filter === 'all' || e.kind === filter);
    $('journal-count').textContent = `${state.journal.length} entri`;
    if (!state.journal.length) {
      list.append(h('div', { class: 'empty-state', text: 'Journal masih kosong. Catat hasil hitung atau lakukan apply untuk mulai mencatat.' }));
      return;
    }
    if (!entries.length) {
      list.append(h('div', { class: 'empty-state', text: `Tidak ada entri dengan filter "${filter}".` }));
      return;
    }
    const kindBadge = (kind) => {
      if (kind === 'apply') return h('span', { class: 'badge badge-info', text: 'Apply' });
      if (kind === 'restore') return h('span', { class: 'badge badge-warn', text: 'Restore' });
      return h('span', { class: 'badge badge-soft', text: 'Hitung' });
    };
    for (const e of entries) {
      const r = e.result;
      const valueBox = h('div', { class: 'item-value', text: r.snippets.rateLimit });
      const detailChildren = [
        h('div', { class: 'item-meta', text: `Profil ${r.input.profileName} · ResultID ${r.resultId}` }),
        h('pre', { class: 'snippet-pre' }, h('code', { text: r.snippets.rateLimit })),
      ];
      if (e.kind !== 'calc') {
        detailChildren.push(h('div', { class: 'item-meta', text: `Target: ${KIND_LABEL[e.targetKind] || e.targetKind || '-'} · ${e.targetName || '-'}` }));
        detailChildren.push(h('pre', { class: 'snippet-pre' }, h('code', { text: `lama: ${e.previousValue || '-'}\nbaru: ${e.appliedValue || '-'}` })));
      }
      const card = h('div', { class: 'item-card' },
        h('div', { class: 'item-head' },
          h('div', null, h('div', { class: 'item-title', text: e.summary }), h('div', { class: 'item-meta', text: formatLocalTime(e.createdAt) })),
          kindBadge(e.kind),
        ),
        valueBox,
        h('details', { class: 'journal-detail' }, h('summary', { text: 'Lihat detail hasil' }), ...detailChildren),
      );
      list.append(card);
    }
  }

  function journalCalcResult() {
    if (!state.resultValid || !state.result) { toast('Hitung input valid terlebih dahulu sebelum mencatat journal.', true); return; }
    const r = state.result;
    if (addJournal({ kind: 'calc', summary: `Hitung ${r.input.profileName}: ${r.snippets.rateLimit}`, result: r })) {
      toast('Hasil hitung dicatat ke journal.');
    }
  }

  // ── Apply: token admin di memori ─────────────────────────────────────────
  function tokenUi() {
    $('token-clear-btn').disabled = !state.token;
    $('token-use-btn').disabled = state.applyBusy;
    $('reload-targets-btn').disabled = state.applyBusy || state.targetsLoading;
    $('open-apply-modal-btn').disabled = true; // dihitung ulang oleh updateApplyPreview
    $('target-kind').disabled = state.applyBusy;
  }

  function setTokenStatus(text) { $('token-status').textContent = text; }

  function touchToken() {
    if (!state.token) return;
    clearTimeout(state.tokenTimer);
    state.tokenTimer = setTimeout(() => {
      clearToken('Token dihapus otomatis setelah 5 menit tanpa aktivitas. Masukkan ulang token untuk melanjutkan.');
      toast('Token admin dihapus otomatis karena tidak ada aktivitas selama 5 menit.');
    }, TOKEN_IDLE_MS);
  }

  function useToken() {
    const value = $('token-input').value.trim();
    if (!value) { toast('Token admin wajib diisi.', true); $('token-input').focus(); return; }
    if (/[\s\u0000-\u001f\u007f]/.test(value)) { toast('Token admin tidak boleh memuat spasi atau karakter kontrol.', true); return; }
    const changed = value !== state.token;
    state.token = value;
    $('token-input').value = '';
    if (changed) resetTargetArea();
    touchToken();
    setTokenStatus('Token ada di memori. Dihapus otomatis setelah 5 menit tanpa aktivitas. Tidak pernah ditulis ke localStorage, journal, atau export.');
    setApplyError(null);
    tokenUi();
    updateApplyPreview();
    toast('Token admin disimpan di memori.');
  }

  function clearToken(reason) {
    state.token = '';
    clearTimeout(state.tokenTimer);
    state.tokenTimer = null;
    if (state.modalCleanup) closeModal();
    setTokenStatus(reason || 'Token dihapus dari memori.');
    resetTargetArea();
    tokenUi();
    updateApplyPreview();
  }

  function handleAuthError(err) {
    if (err.status === 401 || err.code === 'unauthorized') {
      clearToken('Token ditolak server (401). Masukkan token admin yang benar.');
      setApplyError({ message: 'Token admin tidak valid atau belum dimasukkan.', code: err.code, requestId: err.requestId });
      return true;
    }
    if (err.code === 'token_locked') {
      const sec = err.retryAfter || (err.details && err.details.retryAfterSeconds) || 300;
      clearToken(`Terlalu banyak percobaan token gagal. Coba lagi ${sec} detik lagi.`);
      setApplyError({ message: err.message, code: err.code, requestId: err.requestId, hint: `Coba lagi setelah ${sec} detik.` });
      return true;
    }
    return false;
  }

  // ── Apply: status, target, error, outcome ────────────────────────────────
  function setApplyError(err) {
    const box = $('apply-error');
    clear(box);
    if (!err) { box.hidden = true; return; }
    box.append(h('strong', { text: err.code === 'token_locked' ? 'Akses dikunci sementara.' : 'Permintaan gagal.' }));
    box.append(h('div', { text: err.message + (err.code ? ` (${err.code})` : '') + (err.requestId ? ` · request ID ${err.requestId}` : '') }));
    if (err.hint) box.append(h('div', { text: err.hint }));
    box.hidden = false;
  }

  function resetTargetArea() {
    state.targets = [];
    state.targetsKind = '';
    state.selectedTargetId = '';
    state.targetsLoading = false;
    state.applyBusy = false;
    state.restoreCandidate = null;
    clear($('target-list'));
    $('router-status').hidden = true;
    clear($('router-status'));
    $('targets-status').textContent = state.token ? 'Pilih jenis target lalu tekan Muat target.' : 'Masukkan token lalu muat target.';
    setApplyError(null);
    hideOutcome();
    tokenUi();
    updateApplyPreview();
  }

  function routerStatusErrorText(err) {
    if (err.status === 0) return 'Server BurstCalc tidak terjangkau.';
    return err.message + (err.code ? ` (${err.code})` : '');
  }

  function renderRouterStatus(st) {
    const box = $('router-status');
    clear(box);
    box.hidden = false;
    const ok = !!st.connected;
    box.append(h('span', { class: 'dot ' + (ok ? 'is-ok' : 'is-error'), 'aria-hidden': 'true' }));
    const parts = [ok ? 'RouterOS API terhubung' : 'RouterOS API tidak terhubung'];
    if (st.identity) parts.push(`identitas ${st.identity}`);
    if (typeof st.latencyMs === 'number') parts.push(`latensi ${st.latencyMs} ms`);
    if (st.checkedAt) parts.push(`dicek ${formatLocalTime(st.checkedAt)}`);
    box.append(h('span', { text: parts.join(' · ') }));
    if (st.error) box.append(h('span', { class: 'badge badge-danger', text: st.error }));
  }

  function renderRouterStatusFailure(err) {
    const box = $('router-status');
    clear(box);
    box.hidden = false;
    box.append(h('span', { class: 'dot is-error', 'aria-hidden': 'true' }));
    box.append(h('span', { text: 'Status RouterOS API gagal dibaca: ' + routerStatusErrorText(err) }));
  }

  async function loadRouterStatus() {
    if (!state.token || !applyEnabled()) return;
    try {
      const st = await api('api/v1/router/status', { token: state.token });
      touchToken();
      renderRouterStatus(st || {});
    } catch (err) {
      if (handleAuthError(err)) return;
      renderRouterStatusFailure(err);
    }
  }

  function applyEnabled() { return !!(state.meta && state.meta.applyEnabled); }

  function updateApplyAvailability() {
    const enabled = applyEnabled();
    const notice = $('apply-disabled-notice');
    const area = $('apply-enabled-area');
    area.hidden = !enabled;
    notice.hidden = enabled;
    if (!enabled) {
      notice.textContent = state.meta
        ? 'Fitur apply dinonaktifkan di server (APPLY_ENABLED=false). Kalkulator dan snippet tetap dapat digunakan.'
        : 'Status fitur apply belum dapat dipastikan karena server belum menjangkau. Kalkulator dan snippet tetap dapat digunakan saat server tersedia.';
      if (state.token) clearToken('Token dihapus karena fitur apply tidak aktif.');
    }
    tokenUi();
    updateApplyPreview();
  }

  function renderTargets() {
    const list = $('target-list');
    clear(list);
    if (state.targetsLoading) {
      list.append(h('div', { class: 'empty-state', text: 'Memuat target dari RouterOS…' }));
      return;
    }
    if (!state.targetsKind) { return; }
    if (!state.targets.length) {
      list.append(h('div', { class: 'empty-state', text: 'Tidak ada target existing untuk jenis ini.' }));
      return;
    }
    for (const t of state.targets) {
      const selectable = !t.dynamic && String(t.name || '').trim() !== '';
      const checked = state.selectedTargetId === t.id && selectable;
      const inputId = 'target-radio-' + String(t.id).replace(/[^A-Za-z0-9_-]/g, '_');
      const badges = h('div', { class: 'badge-row' },
        t.dynamic ? h('span', { class: 'badge badge-danger', text: 'dynamic' }) : null,
        t.disabled ? h('span', { class: 'badge badge-warn', text: 'nonaktif' }) : null,
        !String(t.name || '').trim() ? h('span', { class: 'badge badge-danger', text: 'tanpa nama' }) : null,
      );
      const radio = h('input', { type: 'radio', name: 'target-choice', id: inputId, value: t.id, disabled: !selectable });
      radio.checked = checked;
      radio.addEventListener('change', () => {
        if (!selectable) return;
        state.selectedTargetId = t.id;
        state.selectedTarget = t;
        state.restoreCandidate = null;
        hideOutcome();
        renderTargets();
        updateApplyPreview();
      });
      const label = h('label', { class: 'target-option' + (checked ? ' is-selected' : '') + (selectable ? '' : ' is-disabled'), for: inputId },
        radio,
        h('div', { class: 'target-body' },
          h('span', { class: 'target-name', text: String(t.name || '').trim() || '(tanpa nama)' }),
          h('span', { class: 'item-meta', text: `.id=${t.id}` }),
          h('code', { class: 'target-value', text: t.currentValue || '(kosong)' }),
          badges,
          selectable ? null : h('span', { class: 'hint', text: 'Tidak dapat dipilih: target dynamic atau tanpa nama.' }),
        ),
      );
      list.append(label);
    }
  }

  async function loadTargets(opts = {}) {
    if (!applyEnabled()) return;
    if (!state.token) { setApplyError({ message: 'Masukkan token admin terlebih dahulu sebelum memuat target.' }); return; }
    const kind = $('target-kind').value;
    if (!KIND_LABEL[kind]) return;
    const preserve = !!opts.preserveOutcome;
    state.targetsLoading = true;
    if (!preserve) {
      state.restoreCandidate = null;
      hideOutcome();
      setApplyError(null);
      state.targets = [];
      state.targetsKind = kind;
      state.selectedTargetId = '';
      state.selectedTarget = null;
    }
    $('targets-status').textContent = 'Memuat target dari RouterOS…';
    renderTargets();
    tokenUi();
    updateApplyPreview();
    touchToken();
    try {
      const data = await api(TARGET_PATHS[kind], { token: state.token });
      touchToken();
      const targets = Array.isArray(data && data.targets) ? data.targets : [];
      state.targets = targets;
      state.targetsKind = kind;
      state.targetsLoading = false;
      const still = targets.find((t) => t.id === state.selectedTargetId && !t.dynamic && String(t.name || '').trim() !== '');
      if (still) state.selectedTarget = still;
      else { state.selectedTargetId = ''; state.selectedTarget = null; }
      $('targets-status').textContent = `${targets.length} target ditemukan. Pilih satu target existing untuk di-update.`;
      renderTargets();
      tokenUi();
      updateApplyPreview();
      if (!preserve && !opts.skipStatus) loadRouterStatus();
    } catch (err) {
      state.targetsLoading = false;
      if (handleAuthError(err)) return;
      state.targets = [];
      state.selectedTargetId = '';
      state.selectedTarget = null;
      $('targets-status').textContent = 'Gagal memuat target.';
      renderTargets();
      setApplyError({
        message: err.message, code: err.code, requestId: err.requestId,
        hint: err.status === 0 ? 'Periksa koneksi ke server BurstCalc lalu coba lagi.' : 'Pastikan RouterOS API dapat dijangkau dan kredensialnya benar.',
      });
      tokenUi();
      updateApplyPreview();
    }
  }

  function hideOutcome() {
    const box = $('apply-outcome');
    box.hidden = true;
    clear(box);
  }

  function showOutcome(kind, title, text, extra) {
    const box = $('apply-outcome');
    clear(box);
    box.hidden = false;
    const banner = h('div', { class: 'banner ' + (kind === 'ok' ? 'banner-ok' : kind === 'error' ? 'banner-error' : 'banner-info'), role: kind === 'error' ? 'alert' : 'status' },
      h('strong', { text: title }),
      h('div', { text: text }),
    );
    if (extra && extra.details) banner.append(h('div', { class: 'hint', text: extra.details }));
    if (extra && extra.requestId) banner.append(h('div', { class: 'hint', text: 'Request ID: ' + extra.requestId }));
    box.append(banner);
    if (extra && extra.values && extra.values.length) {
      box.append(h('div', { class: 'item-value', text: extra.values.join('\n') }));
    }
    if (extra && extra.restore) {
      const btn = h('button', { type: 'button', class: 'btn btn-danger', text: 'Restore nilai lama sekarang', id: 'restore-offer-btn' });
      btn.addEventListener('click', () => offerRestore());
      box.append(h('div', { class: 'row-actions' }, btn));
      box.append(h('p', { class: 'hint', text: 'Restore akan mengembalikan nilai lama yang tercatat sebelumnya, hanya jika nilai saat ini masih sama dengan hasil read-back.' }));
    }
  }

  function selectedTarget() {
    return state.targets.find((t) => t.id === state.selectedTargetId) || null;
  }

  function updateApplyPreview() {
    const box = $('apply-preview');
    const btn = $('open-apply-modal-btn');
    if (!box || !btn) return;
    clear(box);
    const enabled = applyEnabled();
    const target = enabled ? selectedTarget() : null;
    const resultOk = state.resultValid && !!state.result;
    let changedCount = 0;
    let rows = [];
    if (!enabled) {
      box.append(h('p', { class: 'hint', text: 'Apply tidak aktif.' }));
    } else if (!target) {
      box.append(h('p', { class: 'hint', text: state.token ? 'Pilih target existing dari daftar di atas.' : 'Masukkan token admin lalu muat dan pilih target.' }));
    } else {
      box.append(h('div', null, h('strong', { text: `${KIND_LABEL[target.kind] || target.kind}: ${target.name}` }), h('span', { class: 'item-meta', text: ` (.id=${target.id})` })));
      if (!resultOk) {
        box.append(h('p', { class: 'hint', text: 'Hitung input yang valid di kalkulator terlebih dahulu. Jika input diubah saat server tidak terjangkau, apply dinonaktifkan sampai hasil baru terverifikasi.' }));
      } else {
        rows = diffRowsForTarget(target.kind, state.result, target.currentValue);
        changedCount = rows.filter((r) => r.changed).length;
        box.append(h('div', { class: 'item-value', text: `Nilai lama: ${target.currentValue || '(kosong)'}\nNilai baru: ${newValueForTarget(target.kind, state.result)}` }));
        box.append(h('p', { class: 'hint', text: changedCount > 0 ? `${changedCount} field akan berubah. Konfirmasi lewat modal diff sebelum apply.` : 'Tidak ada field yang berubah; apply tidak diperlukan.' }));
      }
    }
    const usable = enabled && !!target && resultOk && changedCount > 0 && !!state.token && !state.applyBusy && !state.targetsLoading && !state.modalCleanup;
    btn.disabled = !usable;
    btn.textContent = state.applyBusy ? 'Memproses apply…' : 'Terapkan & verifikasi…';
    $('reload-targets-btn').disabled = state.applyBusy || state.targetsLoading || !state.token || !enabled;
    $('target-kind').disabled = state.applyBusy;
    $('token-use-btn').disabled = state.applyBusy;
    $('token-clear-btn').disabled = state.applyBusy || !state.token;
  }

  // ── Modal diff wajib ─────────────────────────────────────────────────────
  function closeModal() {
    const cleanup = state.modalCleanup;
    state.modalCleanup = null;
    $('modal-root').replaceChildren();
    updateApplyPreview();
    if (cleanup) cleanup();
  }

  function openDiffModal(target, rows, changedCount) {
    if (state.modalCleanup) closeModal();
    const previousFocus = document.activeElement;
    const isDefault = String(target.name).toLowerCase() === 'default';
    const modalRoot = $('modal-root');
    const titleId = 'diff-modal-title';

    const table = h('table', { class: 'diff-table' },
      h('thead', null, h('tr', null, h('th', { text: 'Field' }), h('th', { text: 'Nilai lama' }), h('th', { text: 'Nilai baru' }))),
      h('tbody', null, ...rows.map((r) => h('tr', { class: r.changed ? 'is-changed' : '' },
        h('td', null, r.field, r.changed ? h('div', { class: 'hint', text: 'berubah' }) : h('div', { class: 'hint', text: 'tetap' })),
        h('td', null, h('code', { class: r.changed ? 'diff-old' : '', text: r.old })),
        h('td', null, h('code', { class: r.changed ? 'diff-new' : '', text: r.next })),
      ))),
    );

    let defaultCheck = null;
    const confirmBtn = h('button', { type: 'button', class: 'btn btn-primary', text: 'Terapkan sekarang' });
    confirmBtn.disabled = isDefault;
    const cancelBtn = h('button', { type: 'button', class: 'btn', text: 'Batal' });
    const closeBtn = h('button', { type: 'button', class: 'modal-close', 'aria-label': 'Tutup modal', text: '×' });

    const children = [
      h('div', { class: 'modal-head' },
        h('div', null, h('h2', { id: titleId, text: 'Konfirmasi apply' }), h('p', { class: 'hint', text: 'Periksa diff berikut sebelum mengubah RouterOS.' })),
        closeBtn,
      ),
      h('div', { class: 'item-card' },
        h('div', { class: 'item-meta', text: 'Target existing' }),
        h('div', { class: 'item-title', text: `${KIND_LABEL[target.kind] || target.kind}: ${target.name}` }),
        h('div', { class: 'item-meta', text: `.id=${target.id}` }),
      ),
      h('div', { class: 'banner banner-warn', role: 'note' },
        h('strong', { text: 'Semua user terdampak' }),
        h('div', { text: `Perubahan ini berlaku untuk semua user yang memakai ${KIND_LABEL[target.kind] || target.kind} "${target.name}". Objek existing di-update; tidak ada objek baru yang dibuat.` }),
      ),
      h('div', { class: 'hint', text: `${changedCount} field berubah dari ${rows.length} field yang diperiksa.` }),
      table,
    ];
    if (isDefault) {
      const cb = h('input', { type: 'checkbox', id: 'modal-default-confirm' });
      cb.addEventListener('change', () => { confirmBtn.disabled = !cb.checked; });
      defaultCheck = cb;
      children.push(h('label', { class: 'check-row', for: 'modal-default-confirm' }, cb,
        h('span', { text: 'Saya memahami bahwa "default" adalah profil bersama dan semua user yang memakai profil default akan terdampak.' })));
    }
    children.push(h('div', { class: 'modal-actions' }, cancelBtn, confirmBtn));

    const modal = h('div', { class: 'modal', role: 'dialog', 'aria-modal': 'true', 'aria-labelledby': titleId, tabindex: '-1' }, ...children);
    const backdrop = h('div', { class: 'modal-backdrop' }, modal);

    const onKey = (ev) => {
      if (ev.key === 'Escape') { ev.preventDefault(); closeModal(); return; }
      if (ev.key !== 'Tab') return;
      const focusables = modal.querySelectorAll('button:not(:disabled), input:not(:disabled), [tabindex="0"]');
      if (!focusables.length) return;
      const first = focusables[0], last = focusables[focusables.length - 1];
      if (ev.shiftKey && document.activeElement === first) { ev.preventDefault(); last.focus(); }
      else if (!ev.shiftKey && document.activeElement === last) { ev.preventDefault(); first.focus(); }
    };
    backdrop.addEventListener('mousedown', (ev) => { if (ev.target === backdrop) closeModal(); });
    cancelBtn.addEventListener('click', closeModal);
    closeBtn.addEventListener('click', closeModal);
    confirmBtn.addEventListener('click', () => {
      if (isDefault && !(defaultCheck && defaultCheck.checked)) return;
      closeModal();
      performApply();
    });
    document.addEventListener('keydown', onKey);
    state.modalCleanup = () => {
      document.removeEventListener('keydown', onKey);
      if (previousFocus && typeof previousFocus.focus === 'function' && document.contains(previousFocus)) {
        try { previousFocus.focus(); } catch (_) { /* abaikan */ }
      }
    };
    modalRoot.replaceChildren(backdrop);
    modal.focus();
  }

  function openApplyModal() {
    if (state.applyBusy || state.modalCleanup) return;
    const target = selectedTarget();
    if (!applyEnabled() || !state.token) { toast('Masukkan token admin terlebih dahulu.', true); return; }
    if (!state.resultValid || !state.result) { toast('Hitung input valid terlebih dahulu sebelum apply.', true); return; }
    if (!target) { toast('Pilih target existing terlebih dahulu.', true); return; }
    const rows = diffRowsForTarget(target.kind, state.result, target.currentValue);
    const changedCount = rows.filter((r) => r.changed).length;
    if (changedCount === 0) { toast('Tidak ada field yang berubah; apply tidak diperlukan.', true); return; }
    openDiffModal(target, rows, changedCount);
  }

  // ── Apply & restore ──────────────────────────────────────────────────────
  function errorDetailText(err) {
    const parts = [err.message + (err.code ? ` (${err.code})` : '')];
    if (Array.isArray(err.details)) {
      parts.push(err.details.map((d) => `${d.field || 'input'}: ${d.message || 'tidak valid'}`).join('; '));
    } else if (err.details && typeof err.details === 'object') {
      const d = err.details;
      if (d.actualValue != null) parts.push(`nilai aktual di RouterOS: ${d.actualValue}`);
      if (d.readBackError) parts.push(`read-back: ${d.readBackError}`);
      if (d.currentValue != null) parts.push(`nilai saat ini: ${d.currentValue}`);
      if (d.retryAfterSeconds != null) parts.push(`coba lagi dalam ${d.retryAfterSeconds} detik`);
    }
    return parts.join(' · ');
  }

  async function refreshAfterMutation() {
    if (state.token && applyEnabled()) await loadTargets({ preserveOutcome: true, skipStatus: true });
  }

  async function performApply() {
    if (state.applyBusy) return;
    const target = selectedTarget();
    if (!target || !state.resultValid || !state.result || !state.token) { toast('Target atau hasil kalkulasi tidak siap.', true); return; }
    const kind = target.kind;
    const result = state.result;
    const rows = diffRowsForTarget(kind, result, target.currentValue);
    const changedCount = rows.filter((r) => r.changed).length;
    if (changedCount === 0) { toast('Tidak ada field yang berubah; apply tidak diperlukan.', true); return; }
    const newValue = newValueForTarget(kind, result);
    const previousValue = target.currentValue;
    const requestId = uuid();
    const payload = {
      clientRequestId: requestId, targetId: target.id, targetName: target.name,
      expectedValue: previousValue, input: structuredCloneCompat(result.input),
    };
    state.applyBusy = true;
    state.restoreCandidate = null;
    setApplyError(null);
    hideOutcome();
    updateApplyPreview();
    tokenUi();
    touchToken();
    try {
      const resp = await api(APPLY_PATHS[kind], { method: 'POST', body: payload, token: state.token });
      touchToken();
      const journalResult = resp.result || result;
      addJournal({
        kind: 'apply',
        summary: `Apply berhasil ke ${KIND_LABEL[kind] || kind} "${target.name}" (${changedCount} field berubah)`,
        result: journalResult, targetKind: kind, targetName: target.name,
        previousValue: resp.previousValue, appliedValue: resp.appliedValue,
      });
      showOutcome('ok', 'Apply berhasil dan terverifikasi read-back.', resp.replayed ? 'Respons berasal dari cache idempotensi (replayed); tidak ada set kedua ke RouterOS.' : 'Nilai baru sudah dibaca ulang dari RouterOS dan cocok.', {
        values: [`Target: ${KIND_LABEL[kind] || kind} "${resp.targetName}" (.id=${resp.targetId})`, `Nilai lama: ${resp.previousValue || '(kosong)'}`, `Nilai baru: ${resp.appliedValue}`],
      });
      toast('Apply berhasil dan terverifikasi.');
      state.applyBusy = false;
      updateApplyPreview();
      await refreshAfterMutation();
    } catch (err) {
      state.applyBusy = false;
      const authHandled = handleAuthError(err);
      if (!authHandled) {
        const detailText = errorDetailText(err);
        addJournal({
          kind: 'apply',
          summary: truncate(`Apply gagal (${err.code || 'error'}) ke ${KIND_LABEL[kind] || kind} "${target.name}": ${err.message}`, 160),
          result, targetKind: kind, targetName: target.name,
          previousValue, appliedValue: newValue,
        });
        let restore = false;
        if (err.code === 'verify_failed') {
          const d = (err.details && typeof err.details === 'object') ? err.details : {};
          const actual = (typeof d.actualValue === 'string' && d.actualValue.length > 0 && isPrintable(d.actualValue, 1024)) ? d.actualValue : newValue;
          const alreadyOld = actual.trim() === previousValue.trim();
          if (!alreadyOld) {
            state.restoreCandidate = { kind, targetId: target.id, targetName: target.name, previousValue, expectedValue: actual };
            restore = true;
          }
          showOutcome('error', 'Apply gagal verifikasi read-back.', detailText + (alreadyOld ? ' Nilai lama tampaknya masih terpasang, jadi restore tidak diperlukan.' : ' Anda dapat menawarkan restore nilai lama.'), {
            requestId: err.requestId, restore,
            values: [`Target: ${KIND_LABEL[kind] || kind} "${target.name}" (.id=${target.id})`, `Nilai lama: ${previousValue || '(kosong)'}`, `Nilai baru yang di-set: ${newValue}`, `Nilai aktual di RouterOS: ${actual}`],
          });
        } else {
          state.restoreCandidate = null;
          showOutcome('error', 'Apply gagal.', detailText, { requestId: err.requestId });
        }
        setApplyError(null);
        if (['stale_target', 'target_mismatch', 'target_not_found', 'target_dynamic'].includes(err.code)) {
          toast('Daftar target dimuat ulang karena kondisi target berubah.', true);
          updateApplyPreview();
          await refreshAfterMutation();
          return;
        }
      }
      updateApplyPreview();
      tokenUi();
    }
  }

  async function offerRestore() {
    const cand = state.restoreCandidate;
    if (!cand || state.applyBusy) return;
    if (!state.token) { toast('Token admin sudah tidak ada di memori. Masukkan ulang token lalu muat target.', true); return; }
    const ok = window.confirm(`Restore ${KIND_LABEL[cand.kind] || cand.kind} "${cand.targetName}" ke nilai lama?\n\nNilai saat ini (expected): ${cand.expectedValue}\nNilai lama yang dipulihkan: ${cand.previousValue}`);
    if (!ok) return;
    state.applyBusy = true;
    setApplyError(null);
    if (state.modalCleanup) closeModal();
    updateApplyPreview();
    tokenUi();
    touchToken();
    const payload = {
      clientRequestId: uuid(), targetKind: cand.kind, targetId: cand.targetId,
      targetName: cand.targetName, expectedValue: cand.expectedValue, previousValue: cand.previousValue,
    };
    try {
      const resp = await api('api/v1/router/restore', { method: 'POST', body: payload, token: state.token });
      touchToken();
      const baseResult = state.resultValid && state.result ? state.result : (state.result || null);
      if (baseResult) {
        addJournal({
          kind: 'restore', summary: `Restore berhasil ke ${KIND_LABEL[cand.kind] || cand.kind} "${cand.targetName}"`,
          result: baseResult, targetKind: cand.kind, targetName: cand.targetName,
          previousValue: resp.previousValue, appliedValue: resp.appliedValue,
        });
      } else {
        toast('Restore berhasil, tetapi journal tidak dapat dibuat tanpa hasil kalkulator.', true);
      }
      state.restoreCandidate = null;
      showOutcome('ok', 'Restore berhasil dan terverifikasi read-back.', 'Nilai lama sudah dipulihkan dan dibaca ulang dari RouterOS.', {
        values: [`Target: ${KIND_LABEL[cand.kind] || cand.kind} "${resp.targetName}" (.id=${resp.targetId})`, `Nilai sebelum restore: ${resp.previousValue || '(kosong)'}`, `Nilai terpulihkan: ${resp.appliedValue}`],
      });
      toast('Restore berhasil dan terverifikasi.');
      state.applyBusy = false;
      updateApplyPreview();
      await refreshAfterMutation();
    } catch (err) {
      state.applyBusy = false;
      if (!handleAuthError(err)) {
        const detailText = errorDetailText(err);
        if (state.result || state.resultValid) {
          addJournal({
            kind: 'restore', summary: truncate(`Restore gagal (${err.code || 'error'}) ke ${KIND_LABEL[cand.kind] || cand.kind} "${cand.targetName}": ${err.message}`, 160),
            result: state.result || null, targetKind: cand.kind, targetName: cand.targetName,
            previousValue: cand.expectedValue, appliedValue: cand.previousValue,
          });
        }
        showOutcome('error', 'Restore gagal.', detailText, {
          requestId: err.requestId, restore: err.code !== 'stale_target',
        });
        if (err.code === 'stale_target') {
          state.restoreCandidate = null;
          await refreshAfterMutation();
        }
      }
      updateApplyPreview();
      tokenUi();
    }
  }

  // ── View / hash routing ──────────────────────────────────────────────────
  function viewFromHash() {
    const m = /^#\/(calc|presets|journal|apply|help)$/.exec(location.hash);
    return m ? m[1] : null;
  }

  function applyView(view) {
    if (!VIEWS.includes(view)) view = 'calc';
    state.currentView = view;
    for (const sec of document.querySelectorAll('.view')) sec.hidden = sec.dataset.view !== view;
    for (const tab of document.querySelectorAll('.tab')) {
      if (tab.dataset.view === view) tab.setAttribute('aria-current', 'page');
      else tab.removeAttribute('aria-current');
    }
    if (view === 'apply') {
      updateApplyAvailability();
      updateApplyPreview();
      tokenUi();
    }
    saveSettings();
    window.scrollTo(0, 0);
  }

  function switchView(view) {
    if (!VIEWS.includes(view)) view = 'calc';
    if (location.hash !== '#/' + view) location.hash = '#/' + view;
    else applyView(view);
  }

  // ── Bootstrap & retry ────────────────────────────────────────────────────
  function fallbackPresets() { return []; }

  async function loadMetaAndPresets() {
    let ok = false;
    try {
      const meta = await api('api/v1/meta');
      if (meta && typeof meta === 'object') {
        state.meta = meta;
        ok = true;
        if (typeof meta.version === 'string' && meta.version) $('version-badge').textContent = 'v' + meta.version;
        let defs = Array.isArray(meta.defaultPresets) ? meta.defaultPresets : [];
        try {
          const pr = await api('api/v1/presets/defaults');
          if (pr && Array.isArray(pr.presets)) defs = pr.presets;
        } catch (_) { /* pakai defaultPresets dari meta */ }
        state.defaultPresets = defs.filter((p) => p && typeof p.name === 'string' && p.input && validateInputShape(p.input).length === 0);
        const defaults = (meta.defaults && validateInputShape(meta.defaults).length === 0) ? meta.defaults : FALLBACK_INPUT;
        if (!state.bootstrapped) { fillForm(defaults); state.bootstrapped = true; }
        setOffline(false);
      }
    } catch (err) {
      if (err && err.status === 0) setOffline(true);
    }
    if (!ok) {
      state.defaultPresets = state.defaultPresets.length ? state.defaultPresets : fallbackPresets();
      if (!state.bootstrapped) { fillForm(FALLBACK_INPUT); state.bootstrapped = true; }
    }
    updateApplyAvailability();
    renderPresets();
    updateApplyPreview();
    return ok;
  }

  async function bootstrap() {
    await loadMetaAndPresets();
    await runCalc();
    if (state.currentView === 'apply') {
      updateApplyAvailability();
      updateApplyPreview();
      tokenUi();
    }
  }

  async function retryConnection() {
    const ok = await loadMetaAndPresets();
    if (!ok) { setOffline(true); return; }
    if (state.currentView === 'apply' && applyEnabled() && state.token) {
      if (state.targets.length) await loadTargets({ preserveOutcome: true });
      else await loadTargets();
    }
    if (state.currentView === 'calc' || !state.result) {
      await runCalc();
    } else if (!state.resultValid && state.result) {
      // Hasil lama dipertahankan; jangan hitung ulang input apply yang belum valid.
      setCalcStatus('Server kembali terhubung. Periksa input kalkulator untuk memperbarui hasil.', '');
    }
  }

  // ── Event handler ────────────────────────────────────────────────────────
  function downloadSnippet() {
    const text = currentSnippet();
    if (!text) { toast('Belum ada snippet untuk diunduh.', true); return; }
    const profile = safeFilenamePart(state.result && state.result.input.profileName);
    const meta = FORMAT_META[state.snippetFormat] || { ext: 'txt' };
    downloadText(`${profile}-${state.snippetFormat}-${stamp()}.${meta.ext}`, text + '\n');
    toast('Snippet diunduh.');
  }

  function bindEvents() {
    // Kalkulator.
    $('calc-form').addEventListener('submit', (ev) => { ev.preventDefault(); runCalc(); });
    $('calc-form').addEventListener('input', (ev) => {
      updateRangeOutputs();
      if (ev.target && ev.target.removeAttribute) ev.target.removeAttribute('aria-invalid');
      scheduleCalc();
    });
    $('calc-form').addEventListener('change', (ev) => {
      updateRangeOutputs();
      if (ev.target && ev.target.removeAttribute) ev.target.removeAttribute('aria-invalid');
      scheduleCalc();
    });

    // Tab snippet + navigasi keyboard.
    const tabs = Array.from(document.querySelectorAll('.snippet-tab'));
    tabs.forEach((btn, idx) => {
      btn.addEventListener('click', () => selectSnippetFormat(btn.dataset.format));
      btn.addEventListener('keydown', (ev) => {
        let next = -1;
        if (ev.key === 'ArrowRight' || ev.key === 'ArrowDown') next = (idx + 1) % tabs.length;
        else if (ev.key === 'ArrowLeft' || ev.key === 'ArrowUp') next = (idx - 1 + tabs.length) % tabs.length;
        else if (ev.key === 'Home') next = 0;
        else if (ev.key === 'End') next = tabs.length - 1;
        if (next < 0) return;
        ev.preventDefault();
        selectSnippetFormat(tabs[next].dataset.format);
        tabs[next].focus();
      });
    });
    $('copy-rate-limit').addEventListener('click', () => {
      const text = state.result ? state.result.snippets.rateLimit : '';
      if (!text) { toast('Belum ada hasil untuk disalin.', true); return; }
      copyText(text, 'Rate-limit disalin.');
    });
    $('copy-snippet').addEventListener('click', () => {
      const text = currentSnippet();
      if (!text) { toast('Belum ada snippet untuk disalin.', true); return; }
      copyText(text, 'Snippet disalin.');
    });
    $('download-snippet').addEventListener('click', downloadSnippet);
    $('calc-journal-btn').addEventListener('click', journalCalcResult);

    // Simpan preset cepat.
    $('quick-preset-save').addEventListener('click', () => {
      if (saveQuickPreset($('quick-preset-name').value)) $('quick-preset-name').value = '';
    });
    $('quick-preset-name').addEventListener('keydown', (ev) => {
      if (ev.key === 'Enter') { ev.preventDefault(); if (saveQuickPreset($('quick-preset-name').value)) $('quick-preset-name').value = ''; }
    });

    // View preset.
    $('preset-add-form').addEventListener('submit', (ev) => {
      ev.preventDefault();
      if (saveQuickPreset($('preset-name-input').value)) $('preset-name-input').value = '';
    });
    $('preset-search').addEventListener('input', renderPresets);
    $('presets-download-old').addEventListener('click', () => {
      if (state.presetsCorruptRaw != null) downloadText(`burstcalc-presets-lama-${stamp()}.txt`, state.presetsCorruptRaw);
    });
    $('presets-reset-corrupt').addEventListener('click', () => {
      if (!window.confirm('Reset data preset lama yang tidak dikenali? Unduh dulu bila datanya masih dibutuhkan.')) return;
      resetKey(STORAGE_KEYS.presets);
      state.presets = []; state.presetsCorruptRaw = null;
      savePresets(); renderPresets();
      toast('Data preset direset.');
    });
    $('export-backup-btn').addEventListener('click', exportBackup);
    $('import-backup-trigger').addEventListener('click', () => $('import-backup-input').click());
    $('import-backup-input').addEventListener('change', async (ev) => {
      const file = ev.target.files && ev.target.files[0];
      ev.target.value = '';
      if (file) await importBackupFile(file);
    });
    $('reset-all-btn').addEventListener('click', resetAllLocal);

    // View journal.
    $('journal-filter').addEventListener('change', (ev) => { state.journalFilter = ev.target.value; renderJournal(); });
    $('journal-download-old').addEventListener('click', () => {
      if (state.journalCorruptRaw != null) downloadText(`burstcalc-journal-lama-${stamp()}.txt`, state.journalCorruptRaw);
    });
    $('journal-reset-corrupt').addEventListener('click', () => {
      if (!window.confirm('Reset journal lama yang tidak dikenali? Unduh dulu bila datanya masih dibutuhkan.')) return;
      resetKey(STORAGE_KEYS.journal);
      state.journal = []; state.journalCorruptRaw = null;
      saveJournal(); renderJournal();
      toast('Journal direset.');
    });
    $('journal-clear-btn').addEventListener('click', () => {
      if (!window.confirm('Kosongkan seluruh journal lokal? Tindakan ini tidak dapat dibatalkan.')) return;
      state.journal = []; state.journalCorruptRaw = null;
      resetKey(STORAGE_KEYS.journal);
      saveJournal(); renderJournal();
      $('journal-note').textContent = 'Journal dikosongkan.';
      toast('Journal dikosongkan.');
    });
    $('journal-export-btn').addEventListener('click', exportBackup);
    $('journal-import-trigger').addEventListener('click', () => $('journal-import-input').click());
    $('journal-import-input').addEventListener('change', async (ev) => {
      const file = ev.target.files && ev.target.files[0];
      ev.target.value = '';
      if (file) await importBackupFile(file);
    });

    // Apply: token.
    $('token-use-btn').addEventListener('click', useToken);
    $('token-input').addEventListener('keydown', (ev) => { if (ev.key === 'Enter') { ev.preventDefault(); useToken(); } });
    $('token-clear-btn').addEventListener('click', () => { clearToken('Token dihapus dari memori.'); toast('Token dihapus dari memori.'); });

    // Apply: target & modal.
    $('target-kind').addEventListener('change', (ev) => {
      if (state.applyBusy) return;
      const kind = ev.target.value;
      state.settings.targetKind = KIND_LABEL[kind] ? kind : 'ppp';
      saveSettings();
      state.selectedTargetId = '';
      state.selectedTarget = null;
      state.restoreCandidate = null;
      state.targets = [];
      state.targetsKind = '';
      state.targetsLoading = false;
      hideOutcome();
      setApplyError(null);
      $('targets-status').textContent = state.token ? 'Tekan Muat target untuk mengambil daftar terbaru.' : 'Masukkan token lalu muat target.';
      renderTargets();
      updateApplyPreview();
      if (state.token) loadTargets();
    });
    $('reload-targets-btn').addEventListener('click', () => {
      if (state.applyBusy) return;
      if (!state.token) { setApplyError({ message: 'Masukkan token admin terlebih dahulu sebelum memuat target.' }); return; }
      loadTargets();
    });
    $('open-apply-modal-btn').addEventListener('click', openApplyModal);
    $('retry-connection').addEventListener('click', retryConnection);

    // Aktivitas apa pun saat token ada memperpanjang idle timer 5 menit.
    document.addEventListener('pointerdown', () => { if (state.token) touchToken(); }, { passive: true });
    document.addEventListener('keydown', () => { if (state.token) touchToken(); });

    window.addEventListener('hashchange', () => {
      const v = viewFromHash() || 'calc';
      applyView(v);
    });
  }

  // ── Inisialisasi ─────────────────────────────────────────────────────────
  function init() {
    loadStoredData();
    $('target-kind').value = state.settings.targetKind || 'ppp';
    bindEvents();
    let initial = viewFromHash();
    if (!initial) initial = VIEWS.includes(state.settings.view) ? state.settings.view : 'calc';
    if (location.hash !== '#/' + initial) history.replaceState(null, '', '#/' + initial);
    applyView(initial);
    updateApplyAvailability();
    renderPresets();
    renderJournal();
    updateApplyPreview();
    bootstrap();
  }

  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', init);
  else init();
})();
