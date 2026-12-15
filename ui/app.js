const $ = (id) => document.getElementById(id);
const deep = (o) => JSON.parse(JSON.stringify(o));
const UI_VERSION = '2026-12-15.4';
const RIFF_TONES = ['clean', 'overdrive', 'dist'];
const RIFF_TONE_LABELS = { clean: 'clean', overdrive: 'overdriven', dist: 'distorted' };
const PREVIEW_TARGET_RMS = 0.224;
const DEFAULT_TONE = {
  hpfHz: 70, hpfSlope: 12, lpfHz: 10500, lpfSlope: 24,
  lowShelfFreq: 160, lowShelfGain: 0,
  bells: [
    { freq: 630, gain: 0, q: 1.0 },
    { freq: 2500, gain: 0, q: 1.0 },
    { freq: 4000, gain: 0, q: 1.0 },
    { freq: 8000, gain: 0, q: 1.0 }
  ],
  tiltDbPerOct: 0, tiltStart: 500,
  highShelfFreq: 8000, highShelfGain: 0,
  guardThreshold: -30, guardLow: 300, guardHigh: 4500, guardKnee: 3,
  micPosition: 0, micDistance: 0
};
const state = {
  project: null, uploadedPath: null, spectrum: null, history: [], selectedIRs: new Set(),
  presets: { builtin: [], user: [] }, shaped: null, lastSynth: null, compare: null,
  tone: deep(DEFAULT_TONE), synthOpts: { lengthMs: 500, fadeMs: 50 },
  shapeTimer: null, analyzeTimer: null, lastWaveBuffer: null,
  audio: {
    ctx: null, inputGain: null, analyser: null, masterGain: null, limiter: null, convChain: null,
    liveStream: null, liveNode: null, riffSource: null, riffPlaying: false,
    demoBuffer: null, customBuffer: null, sourceType: 'demo', monitorOn: false,
    irDirty: true, irToken: 0, playToken: 0, compToken: 0, liveTimer: null, inputData: null, deviceId: ''
  }
};
function toast(msg, isErr) {
  const el = $('toast');
  el.textContent = msg;
  el.classList.toggle('error', !!isErr);
  el.classList.remove('hidden');
  clearTimeout(el._t);
  el._t = setTimeout(() => el.classList.add('hidden'), 3600);
}
function setGlobal(s) { $('globalStatus').textContent = s; }
function setPreview(s) { $('previewStatus').textContent = s; }
async function api(url, opts) {
  const res = await fetch(url, opts);
  const text = await res.text();
  let data = null;
  try { data = text ? JSON.parse(text) : null; } catch (e) { data = { error: text || res.statusText }; }
  if (!res.ok) throw new Error((data && data.error) || (res.status + ' ' + res.statusText));
  return data;
}
function getPath(obj, path) {
  return path.split('.').reduce((o, k) => (o == null ? o : o[k]), obj);
}
function setPath(obj, path, val) {
  const parts = path.split('.');
  let o = obj;
  for (let i = 0; i < parts.length - 1; i++) o = o[parts[i]];
  o[parts[parts.length - 1]] = val;
}
function normalizeTone(p) {
  const out = Object.assign(deep(DEFAULT_TONE), p || {});
  const bells = Array.isArray(out.bells) ? out.bells : [];
  out.bells = [0, 1, 2, 3].map((i) => {
    const b = Object.assign({ freq: 630, gain: 0, q: 1 }, bells[i] || {});
    if (!(b.q > 0)) b.q = 1;
    return b;
  });
  if (!(out.tiltStart > 0)) out.tiltStart = 500;
  const micUnit = (v) => (typeof v === 'number' && isFinite(v) && v >= 0 && v <= 1 ? v : 0);
  out.micPosition = micUnit(out.micPosition);
  out.micDistance = micUnit(out.micDistance);
  return out;
}
function getParams() { return normalizeTone(deep(state.tone)); }
function syncControlValues() {
  document.querySelectorAll('#toneControls [data-path]').forEach((el) => {
    const path = el.dataset.path;
    const val = path.startsWith('synth.') ? getPath(state.synthOpts, path.slice(6)) : getPath(state.tone, path);
    if (val !== undefined) {
      if (path === 'micPosition' || path === 'micDistance') el.value = String(Math.round(val * 100));
      else el.value = String(val);
    }
  });
}
function setTone(p, markDirty) {
  state.tone = normalizeTone(p);
  syncControlValues();
  if (markDirty !== false) onToneChanged();
}
function buildControls() {
  const groups = [
    { title: 'High-pass / Low-pass', desc: ['Removes everything below a frequency — cuts sub-rumble and tightens the tone. Try: 80–100 Hz.', 'Removes everything above a frequency — smooths a harsh top end. Try: 10–12 kHz.'], controls: [
      { path: 'hpfHz', label: 'HPF freq', unit: 'Hz', type: 'number', min: 20, max: 1000, step: 1 },
      { path: 'hpfSlope', label: 'HPF slope', unit: 'dB/oct', type: 'select', options: [6, 12, 18, 24] },
      { path: 'lpfHz', label: 'LPF freq', unit: 'Hz', type: 'number', min: 500, max: 20000, step: 50 },
      { path: 'lpfSlope', label: 'LPF slope', unit: 'dB/oct', type: 'select', options: [6, 12, 18, 24, 36, 48] }
    ] },
    { title: 'Low shelf', desc: 'Lifts or lowers ALL frequencies below a point at once. Try: −2 dB @ 160 Hz if the tone is too boomy.', controls: [
      { path: 'lowShelfFreq', label: 'Freq', unit: 'Hz', type: 'number', min: 40, max: 1000, step: 5 },
      { path: 'lowShelfGain', label: 'Gain', unit: 'dB', type: 'number', min: -24, max: 24, step: 0.1 }
    ] },
    { title: 'Bells', bells: true, desc: 'Bell = boost (+) or cut (−) one tone area. Frequency = where · Gain = how much · Q = how wide. Try: cut −4 dB @ 300 Hz to remove mud, or +3 dB @ 3 kHz for bite.' },
    { title: 'Tilt', desc: 'Pivots the whole tone in one slider: positive = brighter (more highs, less lows), negative = darker.', controls: [
      { path: 'tiltDbPerOct', label: 'Tilt', unit: 'dB/oct', type: 'number', min: -6, max: 6, step: 0.1 },
      { path: 'tiltStart', label: 'Start', unit: 'Hz', type: 'number', min: 100, max: 4000, step: 10 }
    ] },
    { title: 'High shelf', desc: 'Lifts or lowers ALL frequencies above a point. Try: −3 dB @ 8 kHz to tame fizz.', controls: [
      { path: 'highShelfFreq', label: 'Freq', unit: 'Hz', type: 'number', min: 1000, max: 16000, step: 100 },
      { path: 'highShelfGain', label: 'Gain', unit: 'dB', type: 'number', min: -24, max: 24, step: 0.1 }
    ] },
    { title: 'Soft floor guard', desc: "Keeps the IR's response from dropping too far inside the cab's core range (300–4500 Hz). Safe to leave at defaults.", note: 'Hard frequency edges at Low edge / High edge are intentional: the guard applies only inside that range.', controls: [
      { path: 'guardThreshold', label: 'Floor', unit: 'dB', type: 'number', min: -80, max: 0, step: 1 },
      { path: 'guardLow', label: 'Low edge', unit: 'Hz', type: 'number', min: 50, max: 2000, step: 10 },
      { path: 'guardHigh', label: 'High edge', unit: 'Hz', type: 'number', min: 1000, max: 12000, step: 100 },
      { path: 'guardKnee', label: 'Knee', unit: 'dB', type: 'number', min: 0, max: 12, step: 0.5 }
    ] },
    { title: 'Microphone', micPresets: true, desc: 'Simulates where a mic sits on a real cab: toward the edge = darker and smoother, pulled back = roomier. Defaults (center/close) = classic tight tone.', controls: [
      { path: 'micPosition', label: 'Position', unit: '% (0 center → 100 edge)', type: 'range', min: 0, max: 100, step: 1 },
      { path: 'micDistance', label: 'Distance', unit: '% (0 close → 100 room)', type: 'range', min: 0, max: 100, step: 1 }
    ] },
    { title: 'Synthesis', desc: 'IR file settings — 500 ms length and 50 ms fade are standard for guitar cabs; change only if your loader needs it.', controls: [
      { path: 'synth.lengthMs', label: 'Length', unit: 'ms', type: 'number', min: 50, max: 680, step: 10 },
      { path: 'synth.fadeMs', label: 'Fade', unit: 'ms', type: 'number', min: 0, max: 200, step: 1 }
    ] }
  ];
  const root = $('toneControls');
  root.innerHTML = '';
  const ctrlHtml = (c) => {
    const input = c.type === 'select'
      ? `<select data-path="${c.path}">${c.options.map((o) => `<option value="${o}">${o}</option>`).join('')}</select>`
      : c.type === 'range'
        ? `<input data-path="${c.path}" type="range" min="${c.min}" max="${c.max}" step="${c.step}">`
        : `<input data-path="${c.path}" type="number" min="${c.min}" max="${c.max}" step="${c.step}">`;
    return `<label class="ctrl"><span>${c.label} <span class="unit">${c.unit || ''}</span></span>${input}</label>`;
  };
  const MIC_PRESETS = [
    { name: 'Center', pos: 0, dist: 0 },
    { name: 'Off-axis', pos: 45, dist: 15 },
    { name: 'Edge', pos: 100, dist: 25 },
    { name: 'Room', pos: 60, dist: 100 }
  ];
  groups.forEach((g) => {
    const div = document.createElement('div');
    div.className = 'tone-group';
    let html = `<h4>${g.title}</h4>`;
    const descs = Array.isArray(g.desc) ? g.desc : (g.desc ? [g.desc] : []);
    descs.forEach((d) => { html += `<div class="small muted">${escapeHtml(d)}</div>`; });
    if (g.note) html += `<div class="small muted guard-note" title="${escapeHtml(g.note)}">${escapeHtml(g.note)}</div>`;
    if (g.micPresets) {
      html += `<label class="ctrl"><span>Preset</span><select id="micPreset">${MIC_PRESETS.map((m, i) => `<option value="${i}">${escapeHtml(m.name)} (${m.pos}/${m.dist})</option>`).join('')}</select></label>`;
    }
    if (g.bells) {
      for (let i = 0; i < 4; i++) {
        html += `<div class="bell-box"><div class="small muted">Bell ${i + 1}</div>` +
          ctrlHtml({ path: `bells.${i}.freq`, label: 'Freq', unit: 'Hz', type: 'number', min: 40, max: 16000, step: 10 }) +
          ctrlHtml({ path: `bells.${i}.gain`, label: 'Gain', unit: 'dB', type: 'number', min: -24, max: 24, step: 0.1 }) +
          ctrlHtml({ path: `bells.${i}.q`, label: 'Q', unit: '', type: 'number', min: 0.1, max: 10, step: 0.05 }) + '</div>';
      }
    } else {
      html += g.controls.map(ctrlHtml).join('');
    }
    div.innerHTML = html;
    root.appendChild(div);
  });
  root.addEventListener('input', onControlEvent);
  root.addEventListener('change', onControlEvent);
  const micSel = $('micPreset');
  if (micSel) {
    micSel.addEventListener('change', () => {
      const m = MIC_PRESETS[Number(micSel.value)];
      if (!m) return;
      state.tone.micPosition = m.pos / 100;
      state.tone.micDistance = m.dist / 100;
      syncControlValues();
      onToneChanged();
    });
  }
  syncControlValues();
}
function onControlEvent(e) {
  const el = e.target.closest('[data-path]');
  if (!el) return;
  const path = el.dataset.path;
  const val = Number(el.value);
  if (!Number.isFinite(val)) return;
  if (path.startsWith('synth.')) setPath(state.synthOpts, path.slice(6), val);
  else if (path === 'micPosition' || path === 'micDistance') setPath(state.tone, path, val / 100);
  else setPath(state.tone, path, val);
  onToneChanged();
}
function onToneChanged() {
  scheduleShape();
  state.audio.irDirty = true;
  if (previewActive()) scheduleLiveIR();
}
function renderPresets() {
  const sel = $('presetSelect');
  const prev = sel.value;
  sel.innerHTML = '';
  const addGroup = (label, list, prefix) => {
    if (!list.length) return;
    const og = document.createElement('optgroup');
    og.label = label;
    list.forEach((p, i) => {
      const o = document.createElement('option');
      o.value = prefix + i;
      o.textContent = p.name;
      og.appendChild(o);
    });
    sel.appendChild(og);
  };
  addGroup('Built-in', state.presets.builtin || [], 'builtin:');
  addGroup('User', state.presets.user || [], 'user:');
  if (prev) sel.value = prev;
  if (!sel.value && sel.options.length) sel.selectedIndex = 0;
}
function loadSelectedPreset() {
  const val = $('presetSelect').value;
  if (!val) return;
  const [kind, idxStr] = val.split(':');
  const list = kind === 'user' ? state.presets.user : state.presets.builtin;
  const preset = list && list[Number(idxStr)];
  if (!preset) { toast('preset not found', true); return; }
  setTone(preset.params);
  $('presetStatus').textContent = `loaded ${preset.name}`;
  $('presetName').value = kind === 'user' ? preset.name : '';
  if (!$('irName').value) $('irName').value = preset.name.toLowerCase();
  toast(`Preset loaded: ${preset.name}`);
}
async function savePreset() {
  const name = $('presetName').value.trim();
  if (!name) { toast('enter a preset name', true); return; }
  try {
    const resp = await api('/api/presets', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ name, params: getParams() })
    });
    state.presets.user = resp.user || [];
    renderPresets();
    const idx = state.presets.user.findIndex((p) => p.name.toLowerCase() === name.toLowerCase());
    if (idx >= 0) $('presetSelect').value = 'user:' + idx;
    $('presetStatus').textContent = `saved ${name}`;
    toast(`Preset saved: ${name}`);
  } catch (e) { toast('save preset: ' + e.message, true); }
}
function fitCanvas(canvas) {
  const rect = canvas.getBoundingClientRect();
  const dpr = window.devicePixelRatio || 1;
  const w = Math.max(1, Math.round(rect.width));
  const h = Math.max(1, Math.round(rect.height));
  if (canvas.width !== Math.round(w * dpr) || canvas.height !== Math.round(h * dpr)) {
    canvas.width = Math.round(w * dpr);
    canvas.height = Math.round(h * dpr);
  }
  const ctx = canvas.getContext('2d');
  ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
  ctx.clearRect(0, 0, w, h);
  return { ctx, w, h };
}
function scheduleShape() {
  clearTimeout(state.shapeTimer);
  state.shapeTimer = setTimeout(updateShape, 60);
}
async function updateShape() {
  if (!state.project || !state.spectrum) return;
  try {
    const resp = await api('/api/shape', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ project: state.project, params: getParams() })
    });
    state.shaped = resp;
    drawSpectrum();
  } catch (e) { setGlobal('shape error: ' + e.message); }
}
const LOG_MIN = Math.log(20), LOG_MAX = Math.log(20000);
function freqX(f, left, plotW) {
  return left + (Math.log(Math.max(20, Math.min(20000, f))) - LOG_MIN) / (LOG_MAX - LOG_MIN) * plotW;
}
function drawAxes(ctx, w, h, left, top, plotW, plotH, minDb, maxDb) {
  ctx.font = '11px ui-monospace, monospace';
  ctx.lineWidth = 1;
  ctx.strokeStyle = 'rgba(139,155,176,0.16)';
  ctx.fillStyle = '#7f90a8';
  const dbTicks = [-60, -40, -20, 0, 20, 30].filter((d) => d >= minDb && d <= maxDb);
  dbTicks.forEach((d) => {
    const y = top + (maxDb - d) / (maxDb - minDb) * plotH;
    ctx.beginPath(); ctx.moveTo(left, y); ctx.lineTo(left + plotW, y); ctx.stroke();
    ctx.textAlign = 'right'; ctx.textBaseline = 'middle';
    ctx.fillText(d + ' dB', left - 6, y);
  });
  const fTicks = [20, 50, 100, 200, 500, 1000, 2000, 5000, 10000, 20000];
  fTicks.forEach((f) => {
    const x = freqX(f, left, plotW);
    ctx.beginPath(); ctx.moveTo(x, top); ctx.lineTo(x, top + plotH); ctx.stroke();
    ctx.textAlign = 'center'; ctx.textBaseline = 'top';
    const label = f >= 1000 ? (f / 1000) + 'k' : String(f);
    ctx.fillText(label, x, top + plotH + 5);
  });
}
function drawSpectrum() {
  const { ctx, w, h } = fitCanvas($('spectrumCanvas'));
  const left = 48, top = 16, right = 14, bottom = 26;
  const plotW = w - left - right, plotH = h - top - bottom;
  const minDb = -60, maxDb = 30;
  drawAxes(ctx, w, h, left, top, plotW, plotH, minDb, maxDb);
  const yOf = (db) => top + (maxDb - Math.max(minDb, Math.min(maxDb, db))) / (maxDb - minDb) * plotH;
  if (state.spectrum && state.spectrum.bands && state.spectrum.centers) {
    const bands = state.spectrum.bands, centers = state.spectrum.centers;
    ctx.save();
    ctx.beginPath();
    centers.forEach((f, i) => {
      const x = freqX(f, left, plotW), y = yOf(bands[i]);
      if (i === 0) ctx.moveTo(x, y); else ctx.lineTo(x, y);
    });
    ctx.strokeStyle = '#60a5fa'; ctx.lineWidth = 2.2; ctx.stroke();
    ctx.lineTo(freqX(centers[centers.length - 1], left, plotW), yOf(minDb));
    ctx.lineTo(freqX(centers[0], left, plotW), yOf(minDb));
    ctx.closePath();
    ctx.fillStyle = 'rgba(96,165,250,0.09)'; ctx.fill();
    centers.forEach((f, i) => {
      ctx.beginPath(); ctx.arc(freqX(f, left, plotW), yOf(bands[i]), 2.4, 0, Math.PI * 2);
      ctx.fillStyle = '#93c5fd'; ctx.fill();
    });
    ctx.restore();
  }
  if (state.shaped && state.shaped.freqs && state.shaped.db) {
    const freqs = state.shaped.freqs, db = state.shaped.db;
    ctx.save();
    ctx.beginPath();
    freqs.forEach((f, i) => {
      const x = freqX(f, left, plotW), y = yOf(db[i]);
      if (i === 0) ctx.moveTo(x, y); else ctx.lineTo(x, y);
    });
    ctx.strokeStyle = '#f59e0b'; ctx.lineWidth = 2.4; ctx.stroke();
    ctx.restore();
  }
  ctx.textAlign = 'left'; ctx.textBaseline = 'top';
  ctx.fillStyle = '#9fb0c7'; ctx.font = '11px ui-monospace, monospace';
  ctx.fillText('Hz', left + plotW - 16, top + plotH + 5);
  if (!state.spectrum) {
    ctx.fillStyle = '#7f90a8'; ctx.font = '13px Inter, sans-serif'; ctx.textAlign = 'center'; ctx.textBaseline = 'middle';
    ctx.fillText('Analyze a song to see its measured spectrum', left + plotW / 2, top + plotH / 2);
  }
}
function drawWaveform(buffer) {
  const canvas = $('waveformCanvas');
  const { ctx, w, h } = fitCanvas(canvas);
  ctx.strokeStyle = 'rgba(139,155,176,0.25)';
  ctx.beginPath(); ctx.moveTo(0, h / 2); ctx.lineTo(w, h / 2); ctx.stroke();
  if (!buffer || !buffer.length) return;
  const data = buffer.getChannelData(0);
  const n = data.length;
  const mid = h / 2, amp = h * 0.42;
  let peak = 0;
  for (let i = 0; i < n; i++) { const a = Math.abs(data[i]); if (a > peak) peak = a; }
  ctx.strokeStyle = '#5eead4'; ctx.lineWidth = 1.4;
  ctx.beginPath();
  for (let x = 0; x < w; x++) {
    const i0 = Math.floor(x / w * n), i1 = Math.max(i0 + 1, Math.floor((x + 1) / w * n));
    let mn = 1, mx = -1;
    for (let i = i0; i < i1 && i < n; i++) { if (data[i] < mn) mn = data[i]; if (data[i] > mx) mx = data[i]; }
    ctx.moveTo(x + 0.5, mid - mx * amp);
    ctx.lineTo(x + 0.5, mid - mn * amp);
  }
  ctx.stroke();
  const ms = (buffer.duration * 1000).toFixed(0);
  $('waveformInfo').textContent = `IR waveform · ${ms} ms · peak ${(20 * Math.log10(peak || 1e-9)).toFixed(2)} dBFS`;
}
function renderBandTable(result) {
  state.lastSynth = result;
  const names = result.tableNames || [];
  const table = result.bandTable || [];
  const wrap = $('bandTableWrap');
  let html = '<table><thead><tr><th>IR</th><th>Peak dBFS</th><th>RMS dBFS</th>';
  names.forEach((n) => { html += `<th>${n} Hz</th>`; });
  html += '</tr></thead><tbody><tr>';
  html += `<td>${escapeHtml(result.wav || 'ir')}</td><td>${Number(result.peakDb).toFixed(2)}</td><td>${Number(result.rmsDb).toFixed(2)}</td>`;
  table.forEach((v) => { html += `<td>${Number(v).toFixed(2)}</td>`; });
  html += '</tr></tbody></table>';
  wrap.innerHTML = html;
  $('irMeta').textContent = `${result.wav} · effective ${Number(result.lengthMs || 0).toFixed(3)} ms / ${result.lengthSamples || ''} samples · fade ${Number(result.fadeMs || 0).toFixed(3)} ms / ${result.fadeSamples || ''} samples · peak sample ${result.verification ? result.verification.peakSample : '-'} · tail energy ${result.verification ? Number(result.verification.energyAfter50ms).toExponential(2) : '-'} · bands are per-bin transfer estimates`;
  const dl = $('downloadLink');
  dl.href = result.url + '&download=1';
  dl.textContent = 'download ' + (result.wav || 'WAV');
  dl.classList.remove('hidden');
  if (!result.live) {
    $('synthStatus').textContent = `✓ ${result.wav} saved — download it and load it into your amp sim (peak ${Number(result.peakDb).toFixed(2)} dB, level ${Number(result.rmsDb).toFixed(2)} dB)`;
  }
}
function escapeHtml(s) {
  return String(s).replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
}
function renderHistory() {
  const root = $('historyList');
  root.innerHTML = '';
  if (!state.history.length) {
    root.innerHTML = '<div class="small muted">Your synthesized IRs will appear here.</div>';
    return;
  }
  state.history.forEach((h) => {
    const row = document.createElement('div');
    row.className = 'history-item';
    const cb = document.createElement('input');
    cb.type = 'checkbox'; cb.checked = state.selectedIRs.has(h.name);
    cb.addEventListener('change', () => {
      if (cb.checked) state.selectedIRs.add(h.name); else state.selectedIRs.delete(h.name);
      $('compareStatus').textContent = state.selectedIRs.size ? `${state.selectedIRs.size} selected` : 'Tick IRs in the history list first';
    });
    const name = document.createElement('div');
    name.className = 'name';
    name.innerHTML = `<div>${escapeHtml(h.name)}</div><div class="meta">${(h.size / 1024).toFixed(1)} KB · ${escapeHtml(h.modTime || '')}</div>`;
    const link = document.createElement('a');
    link.href = `/api/wav/${encodeURIComponent(h.name)}?project=${encodeURIComponent(state.project || '')}&download=1`;
    link.textContent = 'download';
    link.setAttribute('download', h.name);
    row.appendChild(cb); row.appendChild(name); row.appendChild(link);
    root.appendChild(row);
  });
}
async function refreshHistory() {
  if (!state.project) { state.history = []; renderHistory(); return; }
  try {
    const resp = await api('/api/history?project=' + encodeURIComponent(state.project));
    state.history = resp.history || [];
    const names = new Set(state.history.map((h) => h.name));
    state.selectedIRs.forEach((n) => { if (!names.has(n)) state.selectedIRs.delete(n); });
    renderHistory();
  } catch (e) { toast('history: ' + e.message, true); }
}
const COMPARE_COLORS = ['#5eead4', '#f59e0b', '#60a5fa', '#fb7185', '#a78bfa', '#34d399', '#f472b6', '#facc15'];
function drawCompare() {
  const canvas = $('compareCanvas');
  const { ctx, w, h } = fitCanvas(canvas);
  const left = 48, top = 16, right = 14, bottom = 26;
  const plotW = w - left - right, plotH = h - top - bottom;
  const minDb = -30, maxDb = 30;
  drawAxes(ctx, w, h, left, top, plotW, plotH, minDb, maxDb);
  if (!state.compare || !state.compare.items || !state.compare.items.length) return;
  const centers = state.compare.centers || [];
  const yOf = (db) => top + (maxDb - Math.max(minDb, Math.min(maxDb, db))) / (maxDb - minDb) * plotH;
  state.compare.items.forEach((item, idx) => {
    ctx.beginPath();
    item.curve.forEach((v, i) => {
      const x = freqX(centers[i], left, plotW), y = yOf(v);
      if (i === 0) ctx.moveTo(x, y); else ctx.lineTo(x, y);
    });
    ctx.strokeStyle = COMPARE_COLORS[idx % COMPARE_COLORS.length];
    ctx.lineWidth = 2; ctx.stroke();
  });
  ctx.font = '11px ui-monospace, monospace'; ctx.textAlign = 'left'; ctx.textBaseline = 'top';
  state.compare.items.forEach((item, idx) => {
    ctx.fillStyle = COMPARE_COLORS[idx % COMPARE_COLORS.length];
    ctx.fillText(item.name, left + 8, top + 6 + idx * 14);
  });
}
function renderCompare() {
  drawCompare();
  const root = $('compareTable');
  if (!state.compare || !state.compare.items || !state.compare.items.length) {
    root.innerHTML = '<div class="small muted">Tick IRs above, then press \'Compare selected\'.</div>';
    return;
  }
  const names = state.compare.tableNames || [];
  let html = '<table><thead><tr><th>IR</th><th>Peak dBFS</th><th>RMS dBFS</th>';
  names.forEach((n) => { html += `<th>${n}</th>`; });
  html += '</tr></thead><tbody>';
  state.compare.items.forEach((item) => {
    html += `<tr><td>${escapeHtml(item.name)}</td><td>${Number(item.peakDb).toFixed(2)}</td><td>${Number(item.rmsDb).toFixed(2)}</td>`;
    item.table.forEach((v) => { html += `<td>${Number(v).toFixed(2)}</td>`; });
    html += '</tr>';
  });
  html += '</tbody></table>';
  root.innerHTML = html;
  $('compareStatus').textContent = `${state.compare.items.length} IR(s) compared`;
}
async function doCompare() {
  if (!state.project) { toast('analyze a song first', true); return; }
  let files = Array.from(state.selectedIRs);
  if (!files.length) {
    if (!state.history.length) { toast('no IRs in history', true); return; }
    files = state.history.map((h) => h.name);
  }
  try {
    $('compareStatus').textContent = 'comparing...';
    const resp = await api('/api/compare?project=' + encodeURIComponent(state.project) + '&files=' + encodeURIComponent(files.join(',')));
    state.compare = resp;
    renderCompare();
  } catch (e) { $('compareStatus').textContent = 'error'; toast('compare: ' + e.message, true); }
}
function setProjectUI(id) {
  $('projectPill').textContent = id ? id : 'no project';
}
function setAnalyzeStatus(msg, pct) {
  $('analyzeStatus').textContent = msg;
  if (pct !== undefined) $('analyzeProgress').style.width = Math.max(0, Math.min(100, pct)) + '%';
}
async function handleUploadFile(file) {
  if (!file) return;
  setGlobal('Uploading ' + file.name);
  setAnalyzeStatus('Uploading ' + file.name + '...', 0);
  try {
    const fd = new FormData();
    fd.append('file', file, file.name);
    const resp = await api('/api/upload', { method: 'POST', body: fd });
    state.project = resp.project;
    state.uploadedPath = resp.path;
    setProjectUI(resp.project);
    $('filePath').value = resp.path;
    setAnalyzeStatus('Uploaded ' + resp.name + ' (' + (resp.size / 1048576).toFixed(2) + ' MB). Analyzing...', 2);
    await analyzeSong();
  } catch (e) { setAnalyzeStatus('Upload failed: ' + e.message); toast('upload: ' + e.message, true); setGlobal('error'); }
}
function sleep(ms) { return new Promise((r) => setTimeout(r, ms)); }
async function analyzeSong() {
  const path = $('filePath').value.trim();
  if (!path) { toast('Drop a song above or click the dropzone to choose one', true); return; }
  const channel = $('channel').value;
  const force = $('forceAnalyze').checked;
  const body = { path, channel, force, async: true };
  if (state.project && (path === state.uploadedPath || (state.spectrum && path === state.spectrum.source))) body.project = state.project;
  $('analyzeBtn').disabled = true;
  setAnalyzeStatus('Reading your file...', 1);
  setGlobal('analyzing');
  try {
    const resp = await api('/api/analyze', {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body)
    });
    if (resp && resp.jobId) {
      let job = null;
      for (let i = 0; i < 3600; i++) {
        await sleep(150);
        job = await api('/api/analyze/status?job=' + encodeURIComponent(resp.jobId));
        if (job.phase === 'analyzing' && job.totalWindows > 0) {
          const pct = 5 + 90 * (job.windowsProcessed / job.totalWindows);
          setAnalyzeStatus(`Analyzing tone... ${Math.round(pct)}%`, pct);
          setGlobal(`Analyzing ${job.windowsProcessed}/${job.totalWindows}`);
        } else if (job.phase === 'decoding') {
          setAnalyzeStatus('Preparing audio...', 3);
        }
        if (job.done) break;
      }
      if (!job || !job.done) throw new Error('analysis timeout');
      if (job.error) throw new Error(job.error);
      onAnalyzed(job.result);
    } else {
      onAnalyzed(resp);
    }
  } catch (e) {
    setAnalyzeStatus('Analysis failed: ' + e.message);
    toast('analyze: ' + e.message, true);
    setGlobal('error');
  } finally {
    $('analyzeBtn').disabled = false;
  }
}
function suggestIrName(src) {
  const base = String(src || '').split(/[\\/]/).pop() || '';
  const stem = base.replace(/\.[^.]+$/, '');
  const cleaned = stem.toLowerCase().replace(/\s+/g, '-').trim();
  return cleaned ? cleaned + '-ir' : '';
}
function onAnalyzed(resp) {
  if (!resp || !resp.spectrum) return;
  state.project = resp.project;
  state.spectrum = resp.spectrum;
  state.uploadedPath = null;
  state.shaped = null;
  state.selectedIRs.clear();
  setProjectUI(resp.project);
  $('filePath').value = resp.spectrum.source || $('filePath').value;
  const irField = $('irName');
  if (irField && !irField.value.trim()) {
    const suggested = suggestIrName(resp.spectrum.source || $('filePath').value || resp.project);
    if (suggested) irField.value = suggested;
  }
  if (resp.spectrum.channel) $('channel').value = resp.spectrum.channel;
  const note = resp.note || resp.spectrum.note || '';
  setAnalyzeStatus(
    `Analyzed ${resp.project} · channel ${resp.spectrum.channel} · ${resp.spectrum.windows} windows selected of ${resp.spectrum.totalWindows} · ${resp.spectrum.date}${resp.cached ? ' · cached' : ''}${note ? ' · ' + note : ''}`,
    100
  );
  setGlobal('spectrum ready');
  state.audio.irDirty = true;
  updateShape();
  refreshHistory();
  if (previewActive()) scheduleLiveIR();
  toast('Analysis ready: ' + resp.project + (note ? ' — ' + note : ''));
}
async function doSynthesize() {
  if (!state.project || !state.spectrum) { toast('analyze a song first', true); return; }
  const name = ($('irName').value || $('presetName').value || 'ir').trim() || 'ir';
  const paramsSnapshot = JSON.stringify(getParams());
  const optsSnapshot = JSON.stringify(state.synthOpts);
  const token = ++state.audio.irToken;
  $('synthBtn').disabled = true;
  $('synthStatus').textContent = 'Synthesizing...';
  setGlobal('synthesizing');
  try {
    const resp = await api('/api/synth', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ project: state.project, params: JSON.parse(paramsSnapshot), name, live: false, lengthMs: state.synthOpts.lengthMs, fadeMs: state.synthOpts.fadeMs })
    });
    renderBandTable(resp);
    await refreshHistory();
    if (token === state.audio.irToken) {
      const buffer = await loadBufferFromURL(resp.url);
      if (token === state.audio.irToken) {
        applyIRBuffer(buffer, !state.audio.convChain, resp.micApplied ? null : JSON.parse(paramsSnapshot));
        state.lastWaveBuffer = buffer;
        drawWaveform(buffer);
        const sameParams = JSON.stringify(getParams()) === paramsSnapshot && JSON.stringify(state.synthOpts) === optsSnapshot;
        if (sameParams) state.audio.irDirty = false;
      }
    }
    setGlobal('IR synthesized');
    toast('✓ ' + resp.wav + ' saved');
  } catch (e) {
    $('synthStatus').textContent = 'Synthesis failed: ' + e.message;
    toast('synth: ' + e.message, true);
    setGlobal('error');
  } finally { $('synthBtn').disabled = false; }
}
async function loadState() {
  try {
    const st = await api('/api/state');
    if (st.presets) state.presets = { builtin: st.presets.builtin || [], user: st.presets.user || [] };
    renderPresets();
    if (st.demo) $('demoInfo').textContent = `${Number(st.demo.duration || 0).toFixed(2)}s · recorded guitar riff · clean / overdrive / distortion · loop`;
    if (st.active) {
      state.project = st.active;
      setProjectUI(st.active);
      if (st.spectrum) {
        state.spectrum = st.spectrum;
        state.history = st.history || [];
        $('filePath').value = st.spectrum.source || '';
        $('channel').value = st.spectrum.channel || 'side';
        const note = st.spectrum.note || '';
        setAnalyzeStatus(`Loaded ${st.active} · channel ${st.spectrum.channel} · ${st.spectrum.windows} windows · ${st.spectrum.date}${note ? ' · ' + note : ''}`, 100);
        renderHistory();
        updateShape();
      } else {
        setAnalyzeStatus('Project loaded but no spectrum.json yet. Click Analyze.');
      }
    } else {
      setAnalyzeStatus('No active project. Enter a path or drop a song file, then click Analyze.');
    }
  } catch (e) { setAnalyzeStatus('State load failed: ' + e.message); toast('state: ' + e.message, true); }
}
function previewActive() { return state.audio.riffPlaying || state.audio.monitorOn; }
function ensureAudio() {
  if (!state.audio.ctx) {
    const AC = window.AudioContext || window.webkitAudioContext;
    const ctx = new AC({ latencyHint: 'interactive' });
    state.audio.ctx = ctx;
    state.audio.inputGain = ctx.createGain();
    state.audio.inputGain.gain.value = 1;
    state.audio.analyser = ctx.createAnalyser();
    state.audio.analyser.fftSize = 2048;
    state.audio.analyser.smoothingTimeConstant = 0.82;
    state.audio.masterGain = ctx.createGain();
    state.audio.masterGain.gain.value = Number($('masterVolume').value);
    state.audio.limiter = ctx.createDynamicsCompressor();
    state.audio.limiter.threshold.value = -1;
    state.audio.limiter.knee.value = 0;
    state.audio.limiter.ratio.value = 20;
    state.audio.limiter.attack.value = 0.003;
    state.audio.limiter.release.value = 0.25;
    state.audio.inputGain.connect(state.audio.analyser);
    state.audio.masterGain.connect(state.audio.limiter);
    state.audio.limiter.connect(ctx.destination);
    state.audio.inputData = new Uint8Array(state.audio.analyser.frequencyBinCount);
    updateLatencyInfo();
  }
  return state.audio.ctx;
}
function updateLatencyInfo() {
  const el = $('latencyInfo');
  if (!el) return;
  const ctx = state.audio.ctx;
  if (!ctx) { el.classList.add('hidden'); return; }
  const base = ctx.baseLatency;
  const out = ctx.outputLatency;
  if (typeof base !== 'number' || typeof out !== 'number' || !isFinite(base) || !isFinite(out)) {
    el.classList.add('hidden');
    return;
  }
  const ms = base * 1000 + out * 1000;
  el.textContent = `latency ~${ms.toFixed(1)} ms`;
  el.classList.remove('hidden');
}
async function resumeAudio() {
  const ctx = ensureAudio();
  if (ctx.state === 'suspended') await ctx.resume();
  return ctx;
}
function decodeArrayBuffer(buf) {
  return new Promise((resolve, reject) => {
    ensureAudio().decodeAudioData(buf, resolve, reject);
  });
}
async function loadBufferFromURL(url) {
  const res = await fetch(url, { cache: 'no-store' });
  if (!res.ok) throw new Error('audio fetch failed ' + res.status);
  return decodeArrayBuffer(await res.arrayBuffer());
}
function bufferRms(buffer) {
  if (!buffer) return 0;
  let sum = 0, n = 0;
  for (let ch = 0; ch < buffer.numberOfChannels; ch++) {
    const data = buffer.getChannelData(ch);
    for (let i = 0; i < data.length; i++) sum += data[i] * data[i];
    n += data.length;
  }
  if (!n) return 0;
  return Math.sqrt(sum / n);
}
function currentSourceBuffer() {
  const a = state.audio;
  if (a.sourceType === 'live') return null;
  return a.sourceType === 'custom' ? a.customBuffer : a.demoBuffer;
}
let compBufferId = 0;
const compBufferIds = new WeakMap();
const compCache = new Map();
function compBufferKey(buf) {
  if (!buf) return '0';
  if (!compBufferIds.has(buf)) compBufferIds.set(buf, ++compBufferId);
  return String(compBufferIds.get(buf));
}
function fallbackCompGain(srcRms, irRms) {
  if (!(srcRms > 1e-9) || !(irRms > 1e-9)) return 1;
  return Math.max(0.02, Math.min(1000, PREVIEW_TARGET_RMS / (srcRms * irRms)));
}
function clampComp(comp) {
  if (!(comp > 0) || !isFinite(comp)) return 1;
  return Math.max(0.02, Math.min(1000, comp));
}
async function measureCompGain(srcBuffer, irBuffer) {
  if (!srcBuffer || !irBuffer) return 1;
  const key = compBufferKey(srcBuffer) + ':' + compBufferKey(irBuffer);
  if (compCache.has(key)) return compCache.get(key);
  const Offline = window.OfflineAudioContext || window.webkitOfflineAudioContext;
  if (!Offline) {
    const comp = fallbackCompGain(bufferRms(srcBuffer), bufferRms(irBuffer));
    compCache.set(key, comp);
    return comp;
  }
  try {
    const rate = 48000;
    const length = Math.max(1, Math.floor(rate * 1.5));
    const offline = new Offline(1, length, rate);
    const conv = offline.createConvolver();
    conv.normalize = false;
    conv.buffer = irBuffer;
    const src = offline.createBufferSource();
    src.buffer = srcBuffer;
    src.loop = true;
    src.connect(conv);
    conv.connect(offline.destination);
    src.start(0);
    const rendered = await offline.startRendering();
    const measured = bufferRms(rendered);
    if (!(measured > 1e-9)) {
      compCache.set(key, 1);
      return 1;
    }
    const comp = clampComp(PREVIEW_TARGET_RMS / measured);
    compCache.set(key, comp);
    return comp;
  } catch (e) {
    const comp = fallbackCompGain(bufferRms(srcBuffer), bufferRms(irBuffer));
    compCache.set(key, comp);
    return comp;
  }
}
function setConvComp(chain, comp) {
  const a = state.audio;
  chain.comp = comp;
  if (!a.ctx) return;
  const t = a.ctx.currentTime;
  const g = chain.gain.gain;
  g.cancelScheduledValues(t);
  g.setValueAtTime(g.value, t);
  g.linearRampToValueAtTime(comp, t + 0.03);
}
async function refreshCompGain() {
  const a = state.audio;
  if (!a.convChain || !a.convChain.buffer) return;
  const chain = a.convChain;
  const token = ++a.compToken;
  const src = currentSourceBuffer();
  if (!src) {
    if (a.sourceType !== 'live') return;
    const irRms = bufferRms(chain.buffer);
    const comp = fallbackCompGain(0.1, irRms);
    if (token === a.compToken && a.convChain === chain) setConvComp(chain, comp);
    return;
  }
  const comp = await measureCompGain(src, chain.buffer);
  if (token !== a.compToken || a.convChain !== chain) return;
  setConvComp(chain, comp);
}
function makeBiquad(b0, b1, b2, a0, a1, a2) {
  return { b0: b0 / a0, b1: b1 / a0, b2: b2 / a0, a1: a1 / a0, a2: a2 / a0, z1: 0, z2: 0 };
}
function lowpassCoeffs(f0, q, rate) {
  const w0 = 2 * Math.PI * f0 / rate;
  const cosw = Math.cos(w0), sinw = Math.sin(w0);
  const alpha = sinw / (2 * q);
  return makeBiquad((1 - cosw) / 2, 1 - cosw, (1 - cosw) / 2, 1 + alpha, -2 * cosw, 1 - alpha);
}
function highShelfCoeffs(f0, q, gainDB, rate) {
  const w0 = 2 * Math.PI * f0 / rate;
  const cosw = Math.cos(w0), sinw = Math.sin(w0);
  const A = Math.pow(10, gainDB / 40);
  const alpha = sinw / (2 * q);
  const sqA = Math.sqrt(A);
  const b0 = A * ((A + 1) + (A - 1) * cosw + 2 * sqA * alpha);
  const b1 = -2 * A * ((A - 1) + (A + 1) * cosw);
  const b2 = A * ((A + 1) + (A - 1) * cosw - 2 * sqA * alpha);
  const a0 = (A + 1) - (A - 1) * cosw + 2 * sqA * alpha;
  const a1 = 2 * ((A - 1) - (A + 1) * cosw);
  const a2 = (A + 1) - (A - 1) * cosw - 2 * sqA * alpha;
  return makeBiquad(b0, b1, b2, a0, a1, a2);
}
function processBiquad(input, f) {
  const out = new Float32Array(input.length);
  let z1 = 0, z2 = 0;
  for (let i = 0; i < input.length; i++) {
    const x = input[i];
    const y = f.b0 * x + z1;
    z1 = f.b1 * x - f.a1 * y + z2;
    z2 = f.b2 * x - f.a2 * y;
    out[i] = y;
  }
  return out;
}
function mulberry32(seed) {
  let t = seed >>> 0;
  return function () {
    t += 0x6D2B79F5;
    let r = Math.imul(t ^ (t >>> 15), 1 | t);
    r ^= r + Math.imul(r ^ (r >>> 7), 61 | r);
    return ((r ^ (r >>> 14)) >>> 0) / 4294967296;
  };
}
function applyMicProcessing(buffer, params) {
  const pos = params && typeof params.micPosition === 'number' && params.micPosition > 0 ? Math.min(1, params.micPosition) : 0;
  const dist = params && typeof params.micDistance === 'number' && params.micDistance > 0 ? Math.min(1, params.micDistance) : 0;
  if (!(pos > 0) && !(dist > 0)) return buffer;
  const rate = buffer.sampleRate;
  const channels = buffer.numberOfChannels;
  const mainLen = buffer.length;
  const maxLen = 32768;
  let tailLen = 0;
  if (dist > 0) {
    tailLen = Math.round((20 + 60 * dist) / 1000 * rate);
    if (tailLen < 1) tailLen = 1;
    const maxAdd = maxLen - mainLen;
    if (maxAdd <= 0) tailLen = 0;
    else if (tailLen > maxAdd) tailLen = maxAdd;
  }
  const outLen = mainLen + tailLen;
  const ctx = ensureAudio();
  const out = ctx.createBuffer(channels, outLen, rate);
  for (let ch = 0; ch < channels; ch++) {
    let data = buffer.getChannelData(ch);
    if (pos > 0) {
      const lp = lowpassCoeffs(9000 - 6500 * pos, 0.7071067811865476, rate);
      const hs = highShelfCoeffs(6000, 0.7, -3.0 * pos, rate);
      data = processBiquad(processBiquad(data, lp), hs);
    }
    const dest = out.getChannelData(ch);
    dest.set(data.subarray(0, Math.min(mainLen, data.length)));
    if (tailLen > 0) {
      let mainPeak = 0;
      for (let i = 0; i < mainLen; i++) { const a = Math.abs(data[i]); if (a > mainPeak) mainPeak = a; }
      if (mainPeak > 0) {
        const rng = mulberry32(1337 + ch);
        const noise = new Float32Array(tailLen);
        for (let i = 0; i < tailLen; i++) noise[i] = rng() * 2 - 1;
        const filtered = processBiquad(noise, lowpassCoeffs(3500 - 1500 * dist, 0.7071067811865476, rate));
        const denom = tailLen > 1 ? tailLen - 1 : 1;
        for (let i = 0; i < tailLen; i++) filtered[i] *= Math.exp(-6 * i / denom);
        let fadeLen = Math.round(0.005 * rate);
        if (fadeLen > Math.floor(tailLen / 4)) fadeLen = Math.floor(tailLen / 4);
        for (let i = 0; i < fadeLen; i++) {
          const idx = tailLen - fadeLen + i;
          const w = fadeLen > 1 ? 0.5 * (1 + Math.cos(Math.PI * i / (fadeLen - 1))) : 0;
          filtered[idx] *= w;
        }
        let tailPeak = 0;
        for (let i = 0; i < tailLen; i++) { const a = Math.abs(filtered[i]); if (a > tailPeak) tailPeak = a; }
        if (tailPeak > 0) {
          const relDB = -24 + 8 * dist;
          const scale = mainPeak * Math.pow(10, relDB / 20) / tailPeak;
          for (let i = 0; i < tailLen; i++) dest[mainLen + i] = filtered[i] * scale;
        }
      }
    }
  }
  return out;
}
function applyIRBuffer(buffer, immediate, micParams) {
  const a = state.audio;
  const ctx = ensureAudio();
  if (micParams) buffer = applyMicProcessing(buffer, micParams);
  const newConv = ctx.createConvolver();
  newConv.normalize = false;
  newConv.buffer = buffer;
  const newGain = ctx.createGain();
  const hasOld = !!a.convChain;
  const prevComp = hasOld ? a.convChain.comp : 1;
  const startComp = clampComp(prevComp);
  newGain.gain.value = (immediate || !hasOld) ? startComp : 0;
  a.inputGain.connect(newConv);
  newConv.connect(newGain);
  newGain.connect(a.masterGain);
  if (hasOld && !immediate) {
    const old = a.convChain;
    const t = ctx.currentTime;
    newGain.gain.cancelScheduledValues(t);
    newGain.gain.setValueAtTime(0, t);
    newGain.gain.linearRampToValueAtTime(startComp, t + 0.06);
    old.gain.gain.cancelScheduledValues(t);
    old.gain.gain.setValueAtTime(old.gain.gain.value, t);
    old.gain.gain.linearRampToValueAtTime(0, t + 0.06);
    setTimeout(() => {
      try { a.inputGain.disconnect(old.conv); } catch (e) {}
      try { old.conv.disconnect(); } catch (e) {}
      try { old.gain.disconnect(); } catch (e) {}
    }, 190);
  }
  a.convChain = { conv: newConv, gain: newGain, comp: startComp, buffer };
  refreshCompGain();
}
async function fetchLiveIR(immediate) {
  if (!state.project || !state.spectrum) throw new Error('no spectrum');
  const paramsSnapshot = JSON.stringify(getParams());
  const optsSnapshot = JSON.stringify(state.synthOpts);
  const token = ++state.audio.irToken;
  const resp = await api('/api/synth', {
    method: 'POST', headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ project: state.project, params: JSON.parse(paramsSnapshot), live: true, lengthMs: state.synthOpts.lengthMs, fadeMs: state.synthOpts.fadeMs })
  });
  if (token !== state.audio.irToken) return resp;
  const buffer = await loadBufferFromURL(resp.url);
  if (token !== state.audio.irToken) return resp;
  renderBandTable(resp);
  applyIRBuffer(buffer, !!immediate, resp.micApplied ? null : JSON.parse(paramsSnapshot));
  state.lastWaveBuffer = buffer;
  drawWaveform(buffer);
  const sameParams = JSON.stringify(getParams()) === paramsSnapshot && JSON.stringify(state.synthOpts) === optsSnapshot;
  if (sameParams) state.audio.irDirty = false;
  return resp;
}
function scheduleLiveIR() {
  if (!previewActive()) return;
  clearTimeout(state.audio.liveTimer);
  state.audio.liveTimer = setTimeout(async () => {
    if (!previewActive()) return;
    try {
      setPreview('re-synthesizing IR + crossfading...');
      await fetchLiveIR(false);
      setPreview(previewActive() ? 'IR hot-swapped' : 'preview idle');
    } catch (e) { setPreview('live IR error: ' + e.message); toast('live IR: ' + e.message, true); }
  }, 240);
}
async function ensureCurrentIR() {
  if (state.audio.irDirty || !state.audio.convChain) {
    setPreview('synthesizing IR...');
    await fetchLiveIR(!state.audio.convChain);
  }
}
function syncRiffToneOptions() {
  const el = $('riffTone');
  if (!el) return;
  const cur = el.value;
  el.innerHTML = '';
  RIFF_TONES.forEach((t) => {
    const o = document.createElement('option');
    o.value = t;
    o.textContent = RIFF_TONE_LABELS[t] || t;
    el.appendChild(o);
  });
  el.value = RIFF_TONES.includes(cur) ? cur : RIFF_TONES[RIFF_TONES.length - 1];
}
function currentRiffTone() {
  const el = $('riffTone');
  const v = el && el.value;
  return RIFF_TONES.includes(v) ? v : RIFF_TONES[RIFF_TONES.length - 1];
}
async function loadDemoBuffer(forceRegen) {
  const tone = currentRiffTone();
  const info = await api('/api/demo-riff', { method: forceRegen ? 'POST' : 'GET' });
  const url = (info.urls && info.urls[tone]) || `/api/audio/demo-${tone}.wav${forceRegen ? '?t=' + Date.now() : ''}`;
  const buf = await loadBufferFromURL(url);
  state.audio.demoBuffer = buf;
  await refreshCompGain();
  $('demoInfo').textContent = `${Number(info.duration || buf.duration || 0).toFixed(2)}s · recorded guitar riff · clean / overdrive / distortion · loop`;
  return buf;
}
async function regenerateRiff() {
  try {
    const wasPlaying = state.audio.riffPlaying;
    if (wasPlaying) stopRiff();
    await loadDemoBuffer(true);
    toast('Demo riff regenerated (clean / overdrive / dist)');
    if (wasPlaying) await startRiff();
  } catch (e) { toast('regenerate riff: ' + e.message, true); }
}
async function onRiffToneChange() {
  const wasPlaying = state.audio.riffPlaying;
  if (wasPlaying) stopRiff();
  try {
    await loadDemoBuffer(false);
    if (wasPlaying) await startRiff();
  } catch (e) { toast('riff tone: ' + e.message, true); }
}
async function uploadCustomFile(file) {
  if (!file) return;
  $('customInfo').textContent = 'Decoding ' + file.name + ' with ffmpeg...';
  try {
    const fd = new FormData();
    fd.append('file', file, file.name);
    const resp = await api('/api/demo-file', { method: 'POST', body: fd });
    state.audio.customBuffer = await loadBufferFromURL(resp.url);
    refreshCompGain();
    $('customInfo').textContent = `${resp.name} · ${Number(resp.duration || 0).toFixed(2)}s · 48 kHz mono · loop`;
    $('previewSource').value = 'custom';
    onSourceChange();
    toast('Custom preview loaded: ' + resp.name);
  } catch (e) { $('customInfo').textContent = 'Custom file failed: ' + e.message; toast('custom file: ' + e.message, true); }
}
function updateRiffButton() {
  const btn = $('riffPlayBtn');
  const t = $('previewSource').value;
  if (state.audio.riffPlaying) btn.textContent = '■ Stop';
  else btn.textContent = t === 'custom' ? '▶ Play custom file' : '▶ Play demo riff';
  btn.disabled = t === 'live';
}
function updatePreviewBlocks() {
  const t = $('previewSource').value;
  $('demoControls').classList.toggle('hidden', t !== 'demo');
  $('demoWarning').classList.toggle('hidden', t !== 'demo');
  $('customControls').classList.toggle('hidden', t !== 'custom');
  $('liveControls').classList.toggle('hidden', t !== 'live');
  updateRiffButton();
  updateInputLabel();
}
async function startRiff() {
  const t = state.audio.sourceType;
  if (t === 'live') { toast('use Enable live monitor for live input', true); return; }
  const token = ++state.audio.playToken;
  const cancelled = () => token !== state.audio.playToken || state.audio.sourceType !== t;
  try {
    const ctx = await resumeAudio();
    if (cancelled()) return;
    await ensureCurrentIR();
    if (cancelled()) return;
    let buffer = null;
    if (t === 'demo') {
      buffer = state.audio.demoBuffer || await loadDemoBuffer(false);
      if (cancelled()) return;
    } else {
      buffer = state.audio.customBuffer;
      if (!buffer) { toast('choose a custom audio file first', true); return; }
    }
    if (cancelled()) return;
    if (state.audio.riffSource) {
      try { state.audio.riffSource.stop(); } catch (e) {}
      try { state.audio.riffSource.disconnect(); } catch (e) {}
      state.audio.riffSource = null;
    }
    const src = ctx.createBufferSource();
    src.buffer = buffer;
    src.loop = true;
    src.connect(state.audio.inputGain);
    if (cancelled()) { try { src.disconnect(); } catch (e) {} return; }
    src.start();
    state.audio.riffSource = src;
    state.audio.riffPlaying = true;
    updateRiffButton();
    updateInputLabel();
    setPreview(t === 'demo' ? 'playing demo riff → convolver → output' : 'playing custom file → convolver → output');
  } catch (e) { setPreview('play error: ' + e.message); toast('play: ' + e.message, true); }
}
function stopRiff() {
  state.audio.playToken++;
  if (state.audio.riffSource) {
    try { state.audio.riffSource.stop(); } catch (e) {}
    try { state.audio.riffSource.disconnect(); } catch (e) {}
    state.audio.riffSource = null;
  }
  state.audio.riffPlaying = false;
  updateRiffButton();
  updateInputLabel();
  if (!state.audio.monitorOn) {
    setPreview('preview idle');
    drawInputSpectrumIdle();
  }
}
async function toggleRiffPlay() {
  if (state.audio.riffPlaying) stopRiff(); else await startRiff();
}
function onSourceChange() {
  const val = $('previewSource').value;
  state.audio.playToken++;
  if (state.audio.riffPlaying) stopRiff();
  if (state.audio.monitorOn && val !== 'live') disableMonitor();
  state.audio.sourceType = val;
  updatePreviewBlocks();
  refreshCompGain();
  if (val === 'demo' && !state.audio.demoBuffer) {
    loadDemoBuffer(false).catch((e) => { $('demoInfo').textContent = 'demo load error: ' + e.message; });
  }
}
async function enableMonitor() {
  if ($('previewSource').value !== 'live') {
    $('previewSource').value = 'live';
    onSourceChange();
  }
  state.audio.sourceType = 'live';
  try {
    const ctx = await resumeAudio();
    setPreview('requesting microphone...');
    const stream = await navigator.mediaDevices.getUserMedia({
      audio: { echoCancellation: false, noiseSuppression: false, autoGainControl: false, channelCount: 1 }
    });
    state.audio.liveStream = stream;
    await ensureCurrentIR();
    const src = ctx.createMediaStreamSource(stream);
    src.connect(state.audio.inputGain);
    state.audio.liveNode = src;
    state.audio.monitorOn = true;
    $('monitorEnable').disabled = true;
    $('monitorDisable').disabled = false;
    $('monitorState').textContent = 'Live input ON — you are hearing yourself through the IR';
    updateInputLabel();
    updateLatencyInfo();
    setPreview('live input → convolver → output');
    await enumerateOutputs();
  } catch (e) {
    toast('microphone/monitor: ' + e.message, true);
    disableMonitor();
  }
}
function disableMonitor() {
  if (state.audio.liveNode) {
    try { state.audio.liveNode.disconnect(); } catch (e) {}
    state.audio.liveNode = null;
  }
  if (state.audio.liveStream) {
    try { state.audio.liveStream.getTracks().forEach((t) => t.stop()); } catch (e) {}
    state.audio.liveStream = null;
  }
  state.audio.monitorOn = false;
  $('monitorEnable').disabled = false;
  $('monitorDisable').disabled = true;
  $('monitorState').textContent = 'Live input off — enable it to hear your guitar';
  updateInputLabel();
  updateLatencyInfo();
  if (!state.audio.riffPlaying) {
    setPreview('preview idle');
    drawInputSpectrumIdle();
  }
}
async function enumerateOutputs() {
  if (!navigator.mediaDevices || !navigator.mediaDevices.enumerateDevices) return;
  try {
    const devices = await navigator.mediaDevices.enumerateDevices();
    const sel = $('outputDevice');
    const prev = state.audio.deviceId || sel.value;
    sel.innerHTML = '<option value="">default output</option>';
    devices.filter((d) => d.kind === 'audiooutput').forEach((d, i) => {
      const o = document.createElement('option');
      o.value = d.deviceId;
      o.textContent = d.label || `output ${i + 1}`;
      sel.appendChild(o);
    });
    if (Array.from(sel.options).some((o) => o.value === prev)) sel.value = prev;
  } catch (e) {}
}
async function applyOutputDevice() {
  const id = $('outputDevice').value;
  state.audio.deviceId = id;
  if (!state.audio.ctx) return;
  if (typeof state.audio.ctx.setSinkId === 'function') {
    try {
      await state.audio.ctx.setSinkId(id || '');
      const label = $('outputDevice').selectedOptions[0] ? $('outputDevice').selectedOptions[0].textContent : 'default';
      setPreview('output device: ' + label);
    } catch (e) { toast('output device: ' + e.message, true); }
  } else {
    toast('output device selection is not supported by this browser', true);
  }
}
function updateInputLabel() {
  const a = state.audio;
  let text = 'input spectrum · monitor off';
  if (a.monitorOn) text = 'live input spectrum';
  else if (a.riffPlaying) text = a.sourceType === 'custom' ? 'input spectrum · custom file' : 'input spectrum · demo riff';
  $('inputSpectrumLabel').textContent = text;
}
function drawInputSpectrumIdle() {
  const { ctx, w, h } = fitCanvas($('inputSpectrumCanvas'));
  ctx.strokeStyle = 'rgba(139,155,176,0.18)';
  ctx.beginPath(); ctx.moveTo(0, h - 1); ctx.lineTo(w, h - 1); ctx.stroke();
  ctx.fillStyle = '#63748c'; ctx.font = '12px Inter, sans-serif'; ctx.textAlign = 'center'; ctx.textBaseline = 'middle';
  ctx.fillText('monitor off · enable live monitor or play the demo riff', w / 2, h / 2);
}
function drawInputSpectrum() {
  const a = state.audio;
  if (!a.analyser || !a.inputData) { drawInputSpectrumIdle(); return; }
  const { ctx, w, h } = fitCanvas($('inputSpectrumCanvas'));
  a.analyser.getByteFrequencyData(a.inputData);
  const bins = a.inputData.length;
  const nyquist = (a.ctx ? a.ctx.sampleRate : 48000) / 2;
  const bars = Math.min(120, Math.max(48, Math.floor(w / 8)));
  const bw = w / bars;
  for (let i = 0; i < bars; i++) {
    const f0 = 20 * Math.pow(1000, i / bars);
    const f1 = 20 * Math.pow(1000, (i + 1) / bars);
    const b0 = Math.max(0, Math.floor(f0 / nyquist * bins));
    const b1 = Math.min(bins - 1, Math.max(b0, Math.floor(f1 / nyquist * bins)));
    let v = 0;
    for (let b = b0; b <= b1; b++) if (a.inputData[b] > v) v = a.inputData[b];
    const bh = (v / 255) * (h - 8);
    const grad = ctx.createLinearGradient(0, h, 0, h - bh);
    grad.addColorStop(0, 'rgba(20,184,166,0.55)');
    grad.addColorStop(1, '#5eead4');
    ctx.fillStyle = grad;
    ctx.fillRect(i * bw + 1, h - bh, Math.max(1, bw - 2), bh);
  }
  ctx.strokeStyle = 'rgba(139,155,176,0.2)';
  ctx.beginPath(); ctx.moveTo(0, h - 1); ctx.lineTo(w, h - 1); ctx.stroke();
}
function audioLoop() {
  if (previewActive()) drawInputSpectrum();
  requestAnimationFrame(audioLoop);
}
function attachDrop(zone, input, handler) {
  zone.addEventListener('click', (e) => {
    if (e.target === input) return;
    input.click();
  });
  zone.addEventListener('keydown', (e) => {
    if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); input.click(); }
  });
  input.addEventListener('change', () => {
    if (input.files && input.files[0]) handler(input.files[0]);
    input.value = '';
  });
  ['dragenter', 'dragover'].forEach((ev) => zone.addEventListener(ev, (e) => {
    e.preventDefault(); e.stopPropagation(); zone.classList.add('drag');
  }));
  ['dragleave', 'drop'].forEach((ev) => zone.addEventListener(ev, (e) => {
    e.preventDefault(); e.stopPropagation(); zone.classList.remove('drag');
  }));
  zone.addEventListener('drop', (e) => {
    const file = e.dataTransfer && e.dataTransfer.files && e.dataTransfer.files[0];
    if (file) handler(file);
  });
}
function bindEvents() {
  $('analyzeBtn').addEventListener('click', analyzeSong);
  $('filePath').addEventListener('keydown', (e) => { if (e.key === 'Enter') analyzeSong(); });
  attachDrop($('dropZone'), $('fileInput'), handleUploadFile);
  $('loadPresetBtn').addEventListener('click', loadSelectedPreset);
  $('savePresetBtn').addEventListener('click', savePreset);
  $('synthBtn').addEventListener('click', doSynthesize);
  $('compareBtn').addEventListener('click', doCompare);
  $('previewSource').addEventListener('change', onSourceChange);
  $('riffPlayBtn').addEventListener('click', toggleRiffPlay);
  $('riffRegenBtn').addEventListener('click', regenerateRiff);
  $('riffTone').addEventListener('change', onRiffToneChange);
  attachDrop($('customDrop'), $('customFileInput'), uploadCustomFile);
  $('monitorEnable').addEventListener('click', enableMonitor);
  $('monitorDisable').addEventListener('click', disableMonitor);
  $('refreshOutputs').addEventListener('click', enumerateOutputs);
  $('outputDevice').addEventListener('change', applyOutputDevice);
  $('masterVolume').addEventListener('input', () => {
    if (state.audio.masterGain) state.audio.masterGain.gain.value = Number($('masterVolume').value);
  });
  window.addEventListener('resize', () => {
    drawSpectrum();
    drawCompare();
    if (state.lastWaveBuffer) drawWaveform(state.lastWaveBuffer);
    if (!previewActive()) drawInputSpectrumIdle();
  });
  document.addEventListener('keydown', (e) => {
    if (e.key === 'Escape' && state.audio.monitorOn) disableMonitor();
  });
}
function init() {
  const uv = $('uiVersion');
  if (uv) uv.textContent = 'ui ' + UI_VERSION;
  syncRiffToneOptions();
  buildControls();
  renderPresets();
  bindEvents();
  updatePreviewBlocks();
  loadState();
  enumerateOutputs();
  drawSpectrum();
  drawInputSpectrumIdle();
  requestAnimationFrame(audioLoop);
}
init();
