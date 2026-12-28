/**
 * 录像回放
 * 时间轴、片段查找、连续播放、抓图与回放导出。
 * 说明：源文件按功能域拆分，构建脚本按文件名顺序合并为 app.js；
 * 模块之间通过同一全局作用域协作，不改变原有页面加载方式。
 */
/* ============ 录像回放 ============ */
const PB_RENDER = function (sec) {
  releasePBHLS();
  // 通道可能被删过（id 不连续），当前选中的通道不在列表里就落到第一路
  if (!chanById(state.pb.ch) && CH.length) state.pb.ch = CH[0].id;
  const curCh = chanById(state.pb.ch) || { h: 120, id: 0, name: '未分配通道' };
  const chs = CH.map(c => '<option value="' + c.id + '"' + (c.id === state.pb.ch ? ' selected' : '') + '>' + padNumber(c.id) + ' · ' + escapeHtml(c.name) + '</option>').join('');
  sec.innerHTML =
    '<div class="page-head"><div><h1>' + renderIcon('film') + '录像回放</h1>' +
    '<p>按通道与时间定位录像，时间轴自动标注连续录像与报警片段，支持 0.25×–16× 变速、单帧步进与片段筛选。</p></div>' +
    '<div class="head-actions">' +
      '<select class="select" style="width:auto" id="pbCh" aria-label="选择通道">' + chs + '</select>' +
      '<input class="input mono" type="date" id="pbDate" value="' + state.pb.date + '" style="width:auto" aria-label="选择日期">' +
    '</div></div>' +
    '<div class="pb-shell">' +
      '<div>' +
        '<div class="player"><div class="scene" style="--h:' + (curCh.h) + '"></div>' +
          '<video id="pbVideo" playsinline preload="metadata" style="display:none;position:absolute;inset:0;width:100%;height:100%;object-fit:contain;background:#000;z-index:1"></video>' +
          '<img id="pbStill" alt="单帧画面" style="display:none;position:absolute;inset:0;width:100%;height:100%;object-fit:contain;background:#000;z-index:2">' +
          '<div class="pb-osd"><div><div class="pb-clock" id="pbClock">12:30:00</div>' +
            '<div class="pb-sub"><span id="pbChName">CH01 大门口</span><span id="pbRange">录制片段 08:00–12:00</span></div></div>' +
            '<div class="pb-corner"><span class="chip warn" id="pbType">连续录像</span><span class="chip mute">1080P · 25fps</span></div>' +
          '</div></div>' +
        '<div class="pb-controls">' +
          '<button class="btn btn-sm" data-pb="prevseg" aria-label="上一段">' + renderIcon('skip-back') + '</button>' +
          '<button class="btn btn-sm btn-primary" data-pb="toggle" id="pbToggle" aria-label="播放/暂停">' + renderIcon('play') + '<span>播放</span></button>' +
          '<button class="btn btn-sm" data-pb="nextseg" aria-label="下一段">' + renderIcon('skip-forward') + '</button>' +
          '<button class="btn btn-sm" data-pb="stepback" title="后退一帧">' + renderIcon('chevron-left') + '1F</button>' +
          '<button class="btn btn-sm" data-pb="stepfwd" title="前进一帧">1F' + renderIcon('chevron-right') + '</button>' +
          '<div class="grow">' +
            '<span class="tiny muted mono" id="pbTime">12:30:00 / 全天</span>' +
            '<select class="select" id="pbQuality" style="width:112px" aria-label="回放画质">' +
              [['540', '流畅 540p'], ['720', '清晰 720p'], ['360', '省流 360p'], ['orig', '原画直连']].map(q => '<option value="' + q[0] + '"' + (q[0] === pbQuality() ? ' selected' : '') + '>' + q[1] + '</option>').join('') +
            '</select>' +
            '<select class="select" id="pbSpeed" style="width:92px" aria-label="播放倍速">' +
              [0.25, 0.5, 1, 2, 4, 8, 16].map(s => '<option value="' + s + '"' + (s === 1 ? ' selected' : '') + '>' + s + '×</option>').join('') +
            '</select>' +
            '<div class="pb-export">' +
              '<input type="time" step="1" class="input mono pb-time" id="pbExpFrom" aria-label="导出开始时间">' +
              '<span class="tiny muted">→</span>' +
              '<input type="time" step="1" class="input mono pb-time" id="pbExpTo" aria-label="导出结束时间">' +
              '<button class="btn btn-sm" data-pb="export" title="按原画质拼片下载">' + renderIcon('download') + '导出下载</button>' +
            '</div>' +
          '</div>' +
        '</div>' +
      '</div>' +
      '<div>' +
        '<div class="panel"><div class="panel-t">' + renderIcon('layers') + '片段筛选</div><div class="panel-b" style="display:flex;flex-direction:column;gap:8px">' +
          ['all|全部录像', 'cont|连续录像', 'motion|移动侦测', 'alarm|报警触发'].map(s => {
            const [v, l] = s.split('|');
            return '<button class="btn btn-sm' + (v === state.pb.filter ? ' btn-primary' : '') + '" data-pbfilter="' + v + '" style="justify-content:space-between">' + l +
              '<span class="chip ' + (v === state.pb.filter ? 'warn' : 'mute') + '" data-cnt="' + v + '">0</span></button>';
          }).join('') +
        '</div></div>' +
        '<div class="panel" style="margin-top:10px"><div class="panel-t">' + renderIcon('clock') + '当日录像统计</div>' +
          '<div class="panel-b" style="padding-top:6px">' +
            '<div class="srow"><span>录像时长</span><b id="pbTotal">—</b></div>' +
            '<div class="srow"><span>片段数量</span><b id="pbSegs">—</b></div>' +
            '<div class="srow"><span>事件片段</span><b id="pbEvents">—</b></div>' +
            '<div class="srow"><span>事件报警</span><b id="pbAlarms">—</b></div>' +
            '<div class="srow"><span>预计占用</span><b id="pbSize">—</b></div>' +
    '<div class="srow"><span>存储位置</span><b class="tiny">' + escapeHtml(state.stCache && state.stCache.roots && state.stCache.roots.length ? (state.stCache.roots.length + ' 块 · ' + (state.stCache.roots[0].path.split(/[\\/]/).filter(Boolean).pop() || state.stCache.roots[0].path)) : '—') + '</b></div>' +
          '</div></div>' +
      '</div>' +
    '</div>' +
    '<div class="tl">' +
      '<div class="tl-legend">' +
        '<span><i style="background:#2B3E5E"></i>连续录像</span>' +
        '<span><i style="background:#3E82F0"></i>移动侦测</span>' +
        '<span><i style="background:#FF6B70"></i>报警触发</span>' +
        '<span class="muted tiny" style="margin-left:auto">点击或拖动时间轴定位 · 支持鼠标滚轮微调</span>' +
      '</div>' +
      '<div class="tl-ruler" id="tlRuler"></div>' +
      '<div class="tl-rows" id="tlRows"></div>' +
      '<div class="tl-playhead" id="tlHead" style="--p:.52"><i></i><span class="tl-now" id="tlNow">12:30</span></div>' +
    '</div>' +
    '<div class="card" style="margin-top:14px"><div class="card-head"><h3>' + renderIcon('clock') + '录像计划与事件联动</h3>' +
      '<div class="right"><span class="chip mute" id="planHint">—</span>' +
      '<button class="btn btn-sm" data-evsync>' + renderIcon('refresh-cw') + '刷新事件状态</button></div></div>' +
      '<div class="tbl-wrap"><table class="tbl"><thead><tr>' +
        '<th>通道</th><th>录像模式</th><th>计划时段</th><th>事件报警</th><th>事件后录像</th><th></th>' +
      '</tr></thead><tbody id="planBody"></tbody></table></div>' +
      '<div class="card-body" id="evStatusBox" style="padding-top:0"></div>' +
    '</div>';
  renderRuler();
  renderTimeline();
  bindPb();
  renderPlan();
  loadEventStatus();
  pbLoadSegments();
  /* 回放页开着就定时静默刷新：新报警、新分片、事件订阅状态都会自己更新 */
  if (pbPollTimer) { clearInterval(pbPollTimer); pbPollTimer = null; }
  pbPollTimer = setInterval(() => { if (state.page === 'playback') pbSyncSegments(); }, 15000);
  if (pbStatTimer) { clearInterval(pbStatTimer); pbStatTimer = null; }
  pbStatTimer = setInterval(() => { if (state.page === 'playback') loadEventStatus(); }, 15000);
};

function renderRuler() {
  const r = queryOne('#tlRuler');
  let h = '';
  for (let i = 0; i <= 24; i += 1) {
    if (i % 2 !== 0) continue;
    h += '<span style="left:' + (i / 24 * 100) + '%">' + padNumber(i) + ':00</span>';
  }
  r.innerHTML = h;
}
function pbSegs() {
  if (state.pb.loaded) {
    const cont = [], events = [];
    state.pb.segs.forEach(s => {
      const item = { s: s.start / 60, e: s.end / 60, type: s.type === 'cont' ? 'cont' : (s.type === 'alarm' ? 'alarm' : 'motion'), seg: s };
      if (s.type === 'cont') cont.push(item); else events.push(item);
    });
    return { cont, events };
  }
  return buildSegments(state.pb.ch, state.pb.date);
}

function pbVideo() { return queryOne('#pbVideo'); }
/* iOS 走 HLS：WebKit 对无 Content-Length 的 fragmented MP4 很容易直接报错，
   HLS 是系统播放器原生支持的格式。 */
function isIOS() {
  return /iPad|iPhone|iPod/.test(navigator.userAgent) ||
    (navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1);
}
let pbHLSId = null;
function releasePBHLS() {
  const id = pbHLSId;
  pbHLSId = null;
  if (!id) return;
  fetch('/api/playback/hls/' + encodeURIComponent(id), { method: 'DELETE', credentials: 'same-origin' }).catch(() => {});
}
function pbHLSStart(seg, offset) {
  releasePBHLS();
  return apiClient.post('/api/playback/hls', { path: seg.path, q: pbQuality(), t: offset }).then(r => {
    if (!r || !r.url) throw new Error('服务端未返回回放地址');
    pbHLSId = r.id;
    return r.url;
  });
}
function pbPlay(v) {
  if (!v) return;
  const p = v.play();
  if (p && p.catch) p.catch(() => showToast('浏览器阻止了自动播放，请再点一次播放', 'warn'));
}
function pbSegmentAt(sec) {
  const hits = state.pb.segs.filter(s => s.path && s.start <= sec && sec < s.end);
  return hits.find(s => s.type !== 'cont') || hits[0] || null;
}
function pbMediaSegs() { return (state.pb.segs || []).filter(s => s.path); }
/* 播放头真实时刻：代理流的时间戳从 0 开始，必须加上服务端 -ss 的片段内偏移；
   直连原画则 currentTime 本身就是片段内时间。 */
/**
 * 把时间轴上的相对秒数换算成当天的绝对秒数，供片段查找和接续播放使用。
 */
function pbAbsSec() {
  const v = pbVideo();
  if (!v || !v.dataset.seg) return state.pb.t * 60;
  const base = Number(String(v.dataset.seg).split('@')[0]) || 0;
  const off = (v.dataset.mode === 'proxy' || v.dataset.mode === 'hls') ? (Number(v.dataset.offset) || 0) : 0;
  return base + off + (Number(v.currentTime) || 0);
}
/* 一段播完后找“接续”的下一段：跳过没有视频文件的报警点；
   重叠片段按播放头结束时刻切入，避免把已看过的几秒再放一遍。 */
/**
 * 找到当前片段结束后应接续播放的下一段；没有则返回 null。
 */
function pbNextSeg(seg) {
  if (!seg) return null;
  const media = pbMediaSegs().filter(s => s.start > seg.start + 0.5);
  const byStart = (a, b) => a.start - b.start;
  if (seg.type === 'cont') {
    const next = media.filter(s => s.type === 'cont' && s.start <= seg.end + 1.5).sort(byStart)[0];
    if (next) return { seg: next, off: Math.max(0, seg.end - next.start) };
    const later = media.filter(s => s.type === 'cont').sort(byStart)[0];
    return later ? { seg: later, off: 0 } : null;
  }
  // 事件片段结束：优先接上覆盖该时刻的连续录像，否则接之后最近的一段
  const at = (state.pb.segs || [])
    .filter(s => s.path && s.start <= seg.end + 0.5 && seg.end + 0.5 < s.end)
    .sort((a, b) => (b.type === 'cont' ? 1 : 0) - (a.type === 'cont' ? 1 : 0) || a.start - b.start)[0];
  if (at) return { seg: at, off: Math.max(0, seg.end - at.start) };
  const after = media.sort(byStart)[0];
  return after ? { seg: after, off: 0 } : null;
}
/* 回放画质：默认走服务端转码的低码率 H.264 代理。
   摄像头录的是 H.265，绝大多数浏览器没有硬解会直接黑屏，代理顺带把 2.3K 降到 540p。 */
function pbQuality() { return state.pb.quality || '540'; }
function pbIsProxy() { return pbQuality() !== 'orig'; }
const PB_Q_LABELS = { '540': '流畅 540p', '720': '清晰 720p', '360': '省流 360p', orig: '原画直连' };
let HAS_HEVC = null;
function hevcOK() {
  if (HAS_HEVC === null) {
    try { HAS_HEVC = !!document.createElement('video').canPlayType('video/mp4; codecs="hvc1.1.6.L150.B0"'); }
    catch (e) { HAS_HEVC = false; }
  }
  return HAS_HEVC;
}
function secToHms(sec) {
  sec = Math.max(0, Math.round(sec));
  return padNumber(Math.floor(sec / 3600)) + ':' + padNumber(Math.floor(sec / 60) % 60) + ':' + padNumber(sec % 60);
}
function hmsToSec(s) {
  const p = String(s || '').split(':').map(Number);
  if (p.length < 2 || p.some(isNaN)) return -1;
  return (p[0] || 0) * 3600 + (p[1] || 0) * 60 + (p[2] || 0);
}
// 默认把当前这一段填入起止时间；用户改过就不覆盖
function pbFillExportRange(force) {
  const f = queryOne('#pbExpFrom'), t = queryOne('#pbExpTo');
  if (!f || !t) return;
  if (!force && (f.value || t.value)) return;
  const segs = state.pb.segs || [];
  if (!segs.length) return;
  const seg = pbSegmentAt(Math.round(state.pb.t * 60)) || segs[0];
  f.value = secToHms(seg.start);
  t.value = secToHms(seg.end);
}
// 选好起止时间直接打包下载：服务端用原始录像 -c copy，画质不降
function pbExport(btn) {
  stopPb();
  const fv = queryOne('#pbExpFrom'), tv = queryOne('#pbExpTo');
  const from = hmsToSec(fv ? fv.value : '');
  const to = hmsToSec(tv ? tv.value : '');
  if (from < 0 || to < 0) { showToast('请填写开始与结束时间（时:分:秒）', 'err'); return; }
  if (to <= from) { showToast('结束时间必须晚于开始时间', 'err'); return; }
  const ch = state.pb.ch, date = state.pb.date;
  const name = 'CH' + padNumber(ch) + '_' + date.replace(/-/g, '') + '_' + secToHms(from).replace(/:/g, '') + '-' + secToHms(to).replace(/:/g, '') + '.mp4';
  const old = btn.innerHTML;
  btn.disabled = true;
  btn.innerHTML = renderIcon('download') + '打包中…';
  showToast('正在打包 ' + secToHms(from) + '–' + secToHms(to) + '（原画质），完成后自动下载', 'ok');
  fetch('/api/playback/export?ch=' + ch + '&date=' + encodeURIComponent(date) + '&from=' + from + '&to=' + to, { credentials: 'same-origin' })
    .then(r => {
      if (!r.ok) {
        return r.json().catch(() => null).then(j => {
          const e = j && j.error;
          throw new Error((e && (e.message || e)) || ('导出失败 HTTP ' + r.status));
        });
      }
      return r.blob();
    })
    .then(blob => {
      const a = document.createElement('a');
      a.href = URL.createObjectURL(blob);
      a.download = name;
      document.body.appendChild(a);
      a.click();
      a.remove();
      setTimeout(() => URL.revokeObjectURL(a.href), 15000);
      showToast('已下载 ' + name + '（' + formatGigabytes(blob.size / 1073741824) + '）', 'ok');
    })
    .catch(err => showToast(err && err.message ? err.message : '导出失败，请稍后重试', 'err'))
    .then(() => { btn.disabled = false; btn.innerHTML = old; });
}
function pbLoadSegments() {
  const ch = state.pb.ch, date = state.pb.date;
  const v = pbVideo();
  if (v) { v.pause(); v.removeAttribute('src'); v.style.display = 'none'; v.dataset.seg = ''; v.load(); }
  releasePBHLS();
  state.pb.loaded = false;
  return apiClient.get('/api/playback/segments?ch=' + ch + '&date=' + encodeURIComponent(date))
    .then(r => {
      state.pb.segs = (r.segments || []).slice().sort((a, b) => a.start - b.start);
      state.pb.loaded = true;
      const media = pbMediaSegs();
      if (media.length) {
        const first = media[0];
        if (!pbSegmentAt(state.pb.t * 60)) state.pb.t = first.start / 60;
      }
      pbFillExportRange();
      if (state.pb.ch === ch && state.pb.date === date) { renderTimeline(); updatePlayhead(); }
    })
    .catch(err => { state.pb.segs = []; state.pb.loaded = true; handleAPIError(err); renderTimeline(); })
    .then(() => {
      if (!pbMediaSegs().length) showToast('该通道在 ' + date + ' 没有录像文件', 'warn');
    });
}
/* 静默同步：服务端落了新报警或新分片就重画时间轴，但不打断正在播放的视频 */
function pbSyncSegments() {
  if (state.page !== 'playback') return Promise.resolve();
  const ch = state.pb.ch, date = state.pb.date;
  return apiClient.get('/api/playback/segments?ch=' + ch + '&date=' + encodeURIComponent(date))
    .then(r => {
      if (state.page !== 'playback' || state.pb.ch !== ch || state.pb.date !== date) return;
      const next = (r.segments || []).slice().sort((a, b) => a.start - b.start);
      const sig = arr => arr.map(s => [s.start, s.end, s.type, s.path || s.id || ''].join(':')).join('|');
      if (sig(next) === sig(state.pb.segs || [])) return;
      state.pb.segs = next;
      state.pb.loaded = true;
      if (state.pb.playing && !pbSegmentAt(Math.round(state.pb.t * 60))) stopPb();
      renderTimeline();
      pbFillExportRange();
    })
    .catch(() => {});
}
/**
 * 跳转到时间轴指定位置；跨片段时先切换视频源，再恢复播放。
 */
function pbSeek(tMin, play, force) {
  state.pb.t = Math.max(0, Math.min(1440, tMin));
  updatePlayhead();
  const sec = Math.round(state.pb.t * 60);
  const seg = pbSegmentAt(sec);
  const v = pbVideo();
  const still = queryOne('#pbStill');
  if (!seg) {
    releasePBHLS();
    if (v) { v.pause(); v.style.display = 'none'; v.dataset.seg = ''; }
    if (still) still.style.display = 'none';
    if (play) showToast('该时刻没有录像文件', 'warn');
    return false;
  }
  if (still) still.style.display = 'none';
  const offset = Math.max(0, sec - seg.start);
  const proxy = pbIsProxy();
  const q = pbQuality();
  const useHLS = proxy && isIOS();
  /* 代理/HLS 模式下“起点”由服务端 -ss 决定，浏览器不需要再 seek；
     key 里带偏移，拖动即换请求。 */
  const key = String(seg.start) + (proxy ? '@' + offset.toFixed(1) : '@orig');
  if (!proxy) releasePBHLS();
  if (v) {
    v.style.display = 'block';
    v.playbackRate = state.pb.speed;
    if (force || v.dataset.seg !== key) {
      v.dataset.seg = key;
      v.dataset.mode = proxy ? (useHLS ? 'hls' : 'proxy') : 'direct';
      v.dataset.offset = String(offset);
      v.pause();
      v.removeAttribute('src');
      v.load();
      if (useHLS) {
        const requestKey = key;
        pbHLSStart(seg, offset).then(url => {
          // 异步准备期间用户可能又拖动了时间轴，只接受仍然匹配的旧请求。
          if (!v || v.dataset.seg !== requestKey) return;
          v.src = url;
          v.load();
          if (play) pbPlay(v);
        }).catch(err => {
          if (!v || v.dataset.seg !== requestKey) return;
          v.dataset.mode = 'proxy';
          v.src = '/api/playback/stream?path=' + encodeURIComponent(seg.path) + '&q=' + q + '&t=' + offset.toFixed(1);
          v.load();
          showToast('手机端 HLS 准备失败，已回退普通转码：' + (err && err.message ? err.message : err), 'warn');
          if (play) pbPlay(v);
        });
      } else {
        v.src = proxy
          ? '/api/playback/stream?path=' + encodeURIComponent(seg.path) + '&q=' + q + '&t=' + offset.toFixed(1)
          : '/api/playback/stream?path=' + encodeURIComponent(seg.path) + '&q=orig';
        v.load();
        if (play) pbPlay(v);
      }
    } else if (!proxy && Math.abs(v.currentTime - offset) > 1.2) {
      v.currentTime = offset;
    }
    if (!play) v.pause();
  }
  return true;
}
/* 单帧步进：直接向服务端抽一张该时刻的画面，比重新起一路转码快得多 */
function pbStillAt(stepSec) {
  state.pb.t = Math.max(0, Math.min(1440, state.pb.t + (stepSec || 0) / 60));
  updatePlayhead();
  const sec = state.pb.t * 60;
  const seg = pbSegmentAt(Math.round(sec));
  const v = pbVideo();
  const img = queryOne('#pbStill');
  if (!seg) { showToast('该时刻没有录像文件', 'warn'); return; }
  if (v) { v.pause(); }
  const off = Math.max(0, sec - seg.start);
  apiClient.post('/api/playback/snapshot', { ch: state.pb.ch, path: seg.path, off: off, still: true })
    .then(r => {
      if (!img) return;
      img.src = r.url + '?t=' + Date.now();
      img.style.display = 'block';
      if (v) v.style.display = 'none';
    })
    .catch(apiFail);
}
function renderTimeline() {
  const { cont, events } = pbSegs();
  const f = state.pb.filter;
  const showCont = f === 'all' || f === 'cont';
  const showEv = f === 'all' || f === 'motion' || f === 'alarm';
  const contHTML = cont.filter(() => true).map(s => {
    const left = s.s / 1440 * 100, w = (s.e - s.s) / 1440 * 100;
    return '<button class="tseg tseg-cont" style="left:' + left + '%;width:' + w + '%" data-seek="' + s.s + '" aria-label="连续录像 ' + minToStr(s.s) + '"></button>';
  }).join('');
  const evHTML = events.filter(e => f === 'all' || e.type === f).map(s => {
    const left = s.s / 1440 * 100;
    /* 报警只是时间点，屏幕上给个最小可见宽度；移动侦测片段也给最小宽度 */
    const w = Math.max((s.e - s.s) / 1440 * 100, s.type === 'alarm' ? 0.55 : 0.45);
    const isWarn = s.seg && s.seg.level === 'warning';
    const label = s.type === 'alarm' ? ((isWarn ? '警告 ' : '报警 ') + minToStr(s.s) + (s.seg && s.seg.alarm_type ? ' ' + s.seg.alarm_type : '')) : ('移动侦测 ' + minToStr(s.s));
    return '<button class="tseg tseg-' + s.type + '" style="left:' + left + '%;width:' + w + '%" data-seek="' + s.s + '" title="' + escapeHtml(label) + '" aria-label="' + escapeHtml(label) + '"></button>';
  }).join('');
  const rule = (chanById(state.pb.ch) || {}).rule || {};
  const evEmpty = evHTML ? '' : '<span class="tl-empty" style="inset:2px;font-size:10px">' +
    (rule.events ? '当天暂无事件报警' : '该通道未开启事件订阅（录像计划里打开「事件报警」）') + '</span>';
  queryOne('#tlRows').innerHTML =
    '<div class="tl-row" data-lane="0"><span class="tl-row-label">连续</span>' + (showCont ? contHTML : '<span class="tl-empty" style="inset:2px;font-size:10px">已隐藏</span>') + '</div>' +
    '<div class="tl-row" data-lane="1"><span class="tl-row-label">事件</span>' + (showEv ? (evHTML || evEmpty) : '<span class="tl-empty" style="inset:2px;font-size:10px">已隐藏</span>') + '</div>';

  const total = cont.reduce((a, s) => a + (s.e - s.s), 0);
  const hh = Math.floor(total / 60), mm = Math.round(total % 60);
  queryOne('#pbTotal').textContent = hh + ' 小时 ' + mm + ' 分';
  queryOne('#pbSegs').textContent = cont.length + ' 段';
  queryOne('#pbEvents').textContent = events.filter(e => e.seg && e.seg.path).length + ' 段';
  const pbAl = queryOne('#pbAlarms');
  if (pbAl) pbAl.textContent = events.filter(e => e.seg && !e.seg.path).length + ' 条';
  queryOne('#pbSize').textContent = state.pb.loaded
    ? formatGigabytes(state.pb.segs.reduce((a, s) => a + (s.size || 0), 0) / 1073741824)
    : (total * 0.0185).toFixed(1) + ' GB';
  const cnt = { all: cont.length + events.length, cont: cont.length, motion: events.filter(e => e.type === 'motion').length, alarm: events.filter(e => e.type === 'alarm').length };
  Object.keys(cnt).forEach(k => { const el = queryOne('[data-cnt="' + k + '"]'); if (el) el.textContent = cnt[k]; });
  updatePlayhead();
}
const minToStr = m => padNumber(Math.floor(m / 60)) + ':' + padNumber(Math.floor(m % 60));
function pbClockStr() {
  const totalSec = Math.round(state.pb.t * 60);
  return padNumber(Math.floor(totalSec / 3600)) + ':' + padNumber(Math.floor(totalSec / 60) % 60) + ':' + padNumber(totalSec % 60);
}
function updatePlayhead() {
  const pct = state.pb.t / 1440;
  const head = queryOne('#tlHead');
  if (head) head.style.setProperty('--p', String(pct));
  const now = queryOne('#tlNow');
  if (now) now.textContent = minToStr(state.pb.t);
  const clock = queryOne('#pbClock');
  if (clock) clock.textContent = pbClockStr();
  const pt = queryOne('#pbTime');
  if (pt) pt.textContent = pbClockStr() + ' / 全天';
  const range = queryOne('#pbRange');
  if (range) {
    const { cont } = pbSegs();
    const hit = cont.find(s => state.pb.t >= s.s && state.pb.t <= s.e);
    range.textContent = hit ? '片段 ' + minToStr(hit.s) + '–' + minToStr(hit.e) : '该时刻无录像';
  }
  const chName = queryOne('#pbChName');
  if (chName) { const c = chanById(state.pb.ch) || { id: 0, name: '未分配通道' }; chName.textContent = 'CH' + padNumber(c.id) + ' ' + c.name; }
  const type = queryOne('#pbType');
  if (type) {
    const { events } = pbSegs();
    const ev = events.find(e => state.pb.t >= e.s && state.pb.t <= e.e);
    type.textContent = ev ? (ev.type === 'alarm' ? '报警触发录像' : '移动侦测录像') : '连续录像';
    type.className = 'chip ' + (ev ? (ev.type === 'alarm' ? 'bad' : 'warn') : 'mute');
  }
  const scene = queryOne('.player .scene');
  if (scene) scene.style.setProperty('--h', (chanById(state.pb.ch) || { h: 120 }).h);
}
let pbTimer = null;
let pbPollTimer = null;
let pbStatTimer = null;
function bindPb() {
  queryOne('#pbCh').addEventListener('change', e => {
    state.pb.ch = Number(e.target.value);
    state.pb.t = 0;
    pbLoadSegments();
  });
  queryOne('#pbDate').addEventListener('change', e => {
    state.pb.date = e.target.value || formatDateOnly(Date.now() / 1000);
    stopPb();
    pbLoadSegments();
    showToast('已切换日期 ' + state.pb.date);
  });
  queryOne('#pbSpeed').addEventListener('change', e => {
    state.pb.speed = Number(e.target.value);
    const v = pbVideo();
    if (v) v.playbackRate = state.pb.speed;
    showToast('播放倍速 ' + state.pb.speed + '×');
  });
  const qsel = queryOne('#pbQuality');
  if (qsel) qsel.addEventListener('change', e => {
    state.pb.quality = e.target.value;
    if (state.pb.quality === 'orig' && !hevcOK()) {
      showToast('本机浏览器没有 H.265 硬解，原画会黑屏；看录像请用 540p，导出不受影响', 'warn');
    } else {
      showToast('回放画质：' + (PB_Q_LABELS[state.pb.quality] || state.pb.quality));
    }
    pbSeek(state.pb.t, state.pb.playing, true);
  });
  document.addEventListener('click', e => {
    // 页面每次渲染都会重新注册监听，去重防止一次点击被处理两次
    if (e.__pbHandled) return;
    e.__pbHandled = true;
    // 时间轴上的录像块不再单独处理 click：定位统一交给 #tlRows 的指针事件，
    // 否则点击录像块会先按坐标定位、又被 click 拉回片段开头。
    const f = e.target.closest('[data-pbfilter]');
    if (f) {
      state.pb.filter = f.dataset.pbfilter;
      queryAll('[data-pbfilter]').forEach(b => {
        const on = b.dataset.pbfilter === state.pb.filter;
        b.classList.toggle('btn-primary', on);
        const c = b.querySelector('[data-cnt]');
        if (c) c.classList.toggle('warn', on);
        if (c) c.classList.toggle('mute', !on);
      });
      renderTimeline();
      return;
    }
    const btn = e.target.closest('[data-pb]');
    if (!btn) return;
    const a = btn.dataset.pb;
    if (a === 'toggle') {
      if (state.pb.playing) { stopPb(); return; }
      // 播放头停在空档（移动侦测模式无事件时段）：自动跳到之后最近一段录像再播
      const sec = Math.round(state.pb.t * 60);
      if (!pbSegmentAt(sec)) {
        const media = pbMediaSegs();
        const next = media.find(s => s.start > sec) || media[media.length - 1];
        if (next) { state.pb.t = Math.min(1440, next.start / 60 + 0.01); updatePlayhead(); }
      }
      pbSetPlaying(true);
      if (!pbSeek(state.pb.t, true)) pbSetPlaying(false);
    }
    if (a === 'stepfwd') { stopPb(); pbStillAt(1 / 13); return; }
    if (a === 'stepback') { stopPb(); pbStillAt(-1 / 13); return; }
    if (a === 'prevseg' || a === 'nextseg') {
      const dir = a === 'nextseg' ? 1 : -1;
      const sec = state.pb.t * 60;
      let target = null;
      if (dir > 0) target = pbMediaSegs().find(s => s.start > sec + 0.5);
      else { const arr = pbMediaSegs().filter(s => s.end < sec - 0.5); target = arr[arr.length - 1]; }
      if (target) { stopPb(); pbSeek((dir > 0 ? target.start + 0.1 : target.end - 0.1) / 60, false); }
      else showToast('已是当日' + (dir > 0 ? '最后' : '第一') + '段录像', 'warn');
    }
    if (a === 'export') { pbExport(btn); return; }
  });
  /* 真实视频事件 */
  const v = pbVideo();
  if (v) {
    v.addEventListener('loadedmetadata', () => {
      // 只有"原画直连"才需要浏览器自己跳进度；代理流的起点已经由服务端 -ss 决定
      if (v.dataset.mode === 'direct') {
        const off = Number(v.dataset.offset || 0);
        if (off > 0 && off < v.duration) v.currentTime = off;
      }
      if (state.pb.playing) { const p = v.play(); if (p && p.catch) p.catch(() => { }); }
    });
    v.addEventListener('timeupdate', () => {
      if (!v.dataset.seg) return;
      const base = Number(String(v.dataset.seg).split('@')[0]) || 0;
      const seg = (state.pb.segs || []).find(s => s.path && s.start === base);
      if (!seg) return;
      state.pb.t = Math.min(1440, pbAbsSec() / 60);
      updatePlayhead();
    });
    v.addEventListener('ended', () => {
      state.pb.t = Math.min(1440, pbAbsSec() / 60);
      const base = Number(String(v.dataset.seg || '').split('@')[0]) || 0;
      const seg = (state.pb.segs || []).find(s => s.path && s.start === base) || pbSegmentAt(Math.round(state.pb.t * 60));
      const next = state.pb.playing ? pbNextSeg(seg) : null;
      if (next) pbSeek((next.seg.start + next.off) / 60, true, true);
      else stopPb();
    });
    v.addEventListener('error', () => showToast('该片段无法播放（文件可能已被清理，或本机无对应编码硬解）', 'err'));
  }
  /* 时间轴点击 / 拖动定位：松手后从该时刻直接起播（与录像机操作一致） */
  const rows = queryOne('#tlRows');
  // 拖动过程只移动播放头，松手才发起一次回放请求：避免拖一下刷出十几个转码进程
  const seekPreview = e => {
    const box = rows.getBoundingClientRect();
    const ratio = Math.min(1, Math.max(0, (e.clientX - box.left) / box.width));
    state.pb.t = ratio * 1440;
    updatePlayhead();
  };
  let dragging = false;
  let downX = 0;
  let downBar = null; // 按下时命中的片段条（连续/移动侦测/报警），松手且未拖动时对齐到它
  rows.addEventListener('pointerdown', e => {
    if (e.button !== undefined && e.button !== 0) return;
    dragging = true;
    downX = e.clientX;
    downBar = e.target.closest('.tseg[data-seek]');
    try { rows.setPointerCapture(e.pointerId); } catch (err) { }
    stopPb();
    // 按下事件条时先把播放头吸到条目起点；按下空白处仍按像素定位
    if (downBar) { state.pb.t = Math.min(1440, Number(downBar.dataset.seek) || 0); updatePlayhead(); }
    else seekPreview(e);
  });
  rows.addEventListener('pointermove', e => {
    if (!dragging) return;
    // 按住片段条轻微抖动不算拖动；真正拖出 4px 后才改按像素连续定位
    if (downBar && Math.abs(e.clientX - downX) < 4) return;
    downBar = null;
    seekPreview(e);
  });
  rows.addEventListener('pointerup', e => {
    if (!dragging) return;
    dragging = false;
    try { rows.releasePointerCapture(e.pointerId); } catch (err) { }
    const box = rows.getBoundingClientRect();
    if (downBar) {
      /* 事件片段只有几十秒，条形为了看清有最小宽度，按像素换算的时间大多会落到片段之外
         （提示“该时刻没有录像文件”）。点在片段条上时对齐到该条目自身的时间。 */
      const seek = Number(downBar.dataset.seek) || 0;
      const raw = Math.min(1, Math.max(0, (e.clientX - box.left) / box.width)) * 1440;
      const seg = (state.pb.segs || []).find(s => s.path && Math.abs(s.start / 60 - seek) < 1e-4);
      // 连续录像条较长，落点确实有录像时按精确位置播；事件条吸附到片段起点（+0.01 分钟避免取整落到片段前）
      state.pb.t = (seg && raw >= seg.start / 60 && raw < seg.end / 60) ? raw : Math.min(1440, seek + 0.01);
      downBar = null;
    } else {
      const ratio = Math.min(1, Math.max(0, (e.clientX - box.left) / box.width));
      state.pb.t = ratio * 1440;
    }
    updatePlayhead();
    pbSetPlaying(true);
    if (!pbSeek(state.pb.t, true)) pbSetPlaying(false);
  });
  rows.addEventListener('pointercancel', e => {
    dragging = false;
    try { rows.releasePointerCapture(e.pointerId); } catch (err) { }
  });
}
// 统一维护播放状态与按钮文案
function pbSetPlaying(on) {
  state.pb.playing = !!on;
  const b = queryOne('#pbToggle');
  if (b) b.innerHTML = state.pb.playing ? renderIcon('pause') + '<span>暂停</span>' : renderIcon('play') + '<span>播放</span>';
}
function stopPb() {
  releasePBHLS();
  if (pbTimer) { clearInterval(pbTimer); pbTimer = null; }
  const v = pbVideo();
  if (v) v.pause();
  pbSetPlaying(false);
}
PAGE_RENDER.playback = PB_RENDER;
