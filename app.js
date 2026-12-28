/**
 * 基础工具
 * 选择器、图标、时间与容量格式化、Toast、弹窗等无业务依赖的工具函数。
 * 说明：源文件按功能域拆分，构建脚本按文件名顺序合并为 app.js；
 * 模块之间通过同一全局作用域协作，不改变原有页面加载方式。
 */
/* ============ 基础工具 ============ */
const queryOne = (selector, root = document) => root.querySelector(selector);
const queryAll = (selector, root = document) => Array.from(root.querySelectorAll(selector));
const padNumber = n => String(n).padStart(2, '0');
const renderIcon = (n, cls = '') => '<svg class="ic ' + cls + '" aria-hidden="true"><use href="#i-' + n + '"></use></svg>';
const escapeHtml = s => String(s).replace(/[&<>"]/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[c]));

/**
 * 接口客户端
 * 统一封装 fetch、JSON 解析、错误处理与登录失效跳转。
 * 说明：源文件按功能域拆分，构建脚本按文件名顺序合并为 app.js；
 * 模块之间通过同一全局作用域协作，不改变原有页面加载方式。
 */
/* ============ 后端接口层 ============ */
const apiClient = {
  async request(method, path, body) {
    const opt = { method, credentials: 'include', headers: { 'Accept': 'application/json' } };
    if (body !== undefined) { opt.headers['Content-Type'] = 'application/json'; opt.body = JSON.stringify(body); }
    let res;
    try { res = await fetch(path, opt); } catch (err) { throw new Error('无法连接服务：' + err.message); }
    const text = await res.text();
    let data = null;
    if (text) { try { data = JSON.parse(text); } catch (e) { data = { raw: text }; } }
    if (!res.ok) {
      const msg = (data && (data.error || data.message)) || ('HTTP ' + res.status);
      const err = new Error(typeof msg === 'string' ? msg : 'HTTP ' + res.status);
      err.status = res.status;
      throw err;
    }
    return data;
  },
  get(p) { return apiClient.request('GET', p); },
  post(p, b) { return apiClient.request('POST', p, b === undefined ? {} : b); },
  put(p, b) { return apiClient.request('PUT', p, b); },
  del(p) { return apiClient.request('DELETE', p); }
};
function handleAPIError(err) {
  if (err && err.status === 401) { showToast('登录已过期，请重新登录', 'err'); setTimeout(() => { location.href = '/'; }, 1200); return; }
  showToast('操作失败：' + ((err && err.message) || err), 'err');
}
const formatGigabytes = g => {
  const n = Number(g) || 0;
  return n >= 1024 ? (n / 1024).toFixed(1) + ' TB' : n.toFixed(n >= 100 ? 0 : 2) + ' GB';
};
const formatShortTimestamp = ts => {
  if (!ts) return '—';
  const d = new Date(ts * 1000);
  return padNumber(d.getMonth() + 1) + '-' + padNumber(d.getDate()) + ' ' + padNumber(d.getHours()) + ':' + padNumber(d.getMinutes());
};
const formatFullTimestamp = ts => {
  if (!ts) return '—';
  const d = new Date(ts * 1000);
  return padNumber(d.getMonth() + 1) + '-' + padNumber(d.getDate()) + ' ' + padNumber(d.getHours()) + ':' + padNumber(d.getMinutes()) + ':' + padNumber(d.getSeconds());
};
const formatDateTimeLocal = ts => {
  const d = new Date(ts * 1000);
  return d.getFullYear() + '-' + padNumber(d.getMonth() + 1) + '-' + padNumber(d.getDate()) + 'T' + padNumber(d.getHours()) + ':' + padNumber(d.getMinutes());
};
const formatDateOnly = ts => { const d = new Date(ts * 1000); return d.getFullYear() + '-' + padNumber(d.getMonth() + 1) + '-' + padNumber(d.getDate()); };

function showToast(msg, kind = 'ok') {
  const box = queryOne('#toasts');
  const map = { ok: 'check', err: 'alert-triangle', warn: 'alert-triangle' };
  const el = document.createElement('div');
  el.className = 'toast ' + (kind === 'ok' ? '' : kind);
  el.innerHTML = renderIcon(map[kind] || 'check') + '<span>' + escapeHtml(msg) + '</span>';
  box.appendChild(el);
  setTimeout(() => { el.style.opacity = '0'; el.style.transform = 'translateY(6px)'; el.style.transition = '.2s'; }, 2600);
  setTimeout(() => el.remove(), 2900);
}
function modal(title, bodyHTML, footHTML, cls = '') {
  closeModal();
  const ov = document.createElement('div');
  ov.className = 'overlay';
  ov.id = 'modalOverlay';
  ov.innerHTML = '<div class="modal ' + cls + '" role="dialog" aria-modal="true">' +
    '<div class="modal-h"><b>' + title + '</b><button class="iconbtn" data-close aria-label="关闭">' + renderIcon('x') + '</button></div>' +
    '<div class="modal-b">' + bodyHTML + '</div>' +
    (footHTML ? '<div class="modal-f">' + footHTML + '</div>' : '') + '</div>';
  document.body.appendChild(ov);
  ov.addEventListener('click', e => { if (e.target === ov || e.target.closest('[data-close]')) closeModal(); });
  return ov;
}
function closeModal() { const o = queryOne('#modalOverlay'); if (o) o.remove(); }

/**
 * 全局状态
 * 保存当前页面、通道槽位、回放与预览的运行时状态。
 * 说明：源文件按功能域拆分，构建脚本按文件名顺序合并为 app.js；
 * 模块之间通过同一全局作用域协作，不改变原有页面加载方式。
 */
/* ============ 全局状态 ============ */
const state = {
  page: 'preview',
  mediaOK: null,
  layout: 4,
  stream: 'main',
  slots: [1, 2, 3, 4],
  selected: 1,
  pb: { ch: 1, date: formatDateOnly(Date.now() / 1000), t: 750, playing: false, speed: 1, quality: '540', filter: 'all', segs: [], loaded: false },
  exports: [],
  exportSeq: 2044,
  logsType: '全部',
  logsQuery: '',
  alarmAck: {},
  matrix: JSON.parse(JSON.stringify(ROLE_PERMS)),
  net: { port: 8088, https: false, origin: '', gateway: '', relay: '—' },
  sys: { autostart: true, ntp: 'ntp.aliyun.com', lastSync: '—' }
};

/**
 * 页面导航
 * 左侧导航切换与顶部标题、面包屑同步。
 * 说明：源文件按功能域拆分，构建脚本按文件名顺序合并为 app.js；
 * 模块之间通过同一全局作用域协作，不改变原有页面加载方式。
 */
/* ============ 页面导航 ============ */
const PAGE_RENDER = {};
function go(page) {
  const prev = state.page;
  if (prev === 'preview' && page !== 'preview') {
    closeAllWhep(true);
    setStreamNote('预览已暂停');
  }
  state.page = page;
  queryAll('.nav').forEach(b => b.classList.toggle('active', b.dataset.page === page));
  queryAll('.page').forEach(p => p.classList.toggle('active', p.id === 'pg-' + page));
  const sec = queryOne('#pg-' + page);
  if (sec && PAGE_RENDER[page] && !sec.dataset.ready) {
    PAGE_RENDER[page](sec);
    sec.dataset.ready = '1';
  }
  queryOne('.main').scrollTop = 0;
  if (page === 'preview' && prev !== 'preview') attachVisibleStreams();
}
document.addEventListener('click', e => {
  const nav = e.target.closest('.nav');
  if (nav) go(nav.dataset.page);
});

/**
 * 实时预览
 * 网格渲染、WHEP 建连、断线重连、看门狗与全屏预览。
 * 说明：源文件按功能域拆分，构建脚本按文件名顺序合并为 app.js；
 * 模块之间通过同一全局作用域协作，不改变原有页面加载方式。
 */
/* ============ 实时预览 ============ */
function chanById(id) { return CH.find(c => c.id === id); }

function tileHTML(chId, slot) {
  const ch = chanById(chId);
  if (!ch) {
    return '<div class="tile tile-empty" data-slot="' + slot + '" tabindex="0" role="button" aria-label="空通道，点击选择">' +
      renderIcon('plus') + '未分配通道</div>';
  }
  const off = ch.status === 'offline';
  const kbps = state.stream === 'main' ? ch.kbps : Math.round(ch.kbps * 0.3);
  return '<div class="tile' + (off ? ' offline' : '') + '" draggable="true" data-ch="' + ch.id + '" data-slot="' + slot + '" tabindex="0" aria-label="' + escapeHtml(ch.name) + ' 画面">' +
    '<div class="scene" style="--h:' + ch.h + '"></div>' +
    '<video class="tile-video" playsinline muted autoplay style="display:none;position:absolute;inset:0;width:100%;height:100%;object-fit:cover;z-index:1"></video>' +
    (off ? '' : '<div class="tile-state" style="display:flex"><i class="spin"></i><em>连接中…</em></div>') +
    '<div class="tile-osd">' +
      '<div class="osd-top"><div class="osd-name"><i class="dot ' + (off ? 'off' : (ch.status === 'rec' ? 'rec' : '')) + '"></i>' + escapeHtml(ch.name) + '</div>' +
        '<span class="osd-meta">' + (off ? 'NO SIGNAL' : ch.res) + '</span></div>' +
      '<div class="osd-bot"><span class="osd-time" data-clock="' + ch.id + '">' + (off ? '--:--:--' : '00:00:00') + '</span>' +
        '<span class="osd-badge">' + (off ? '<span>重连中</span>' : '<span>' + (state.stream === 'main' ? '主码流' : '子码流') + '</span><span>' + (kbps || '—') + 'k</span>') + '</span></div>' +
    '</div>' +
    (off ? '' : '<div class="tile-tools">' +
      '<button data-act="snap" title="截图" aria-label="截图">' + renderIcon('camera') + '</button>' +
      '<button data-act="full" title="全屏" aria-label="全屏">' + renderIcon('maximize') + '</button>' +
      '<button data-act="ptz" title="云台控制" aria-label="云台控制">' + renderIcon('move') + '</button></div>') +
    '</div>';
}
function renderGrid() {
  const g = queryOne('#gridView');
  if (!g) return;
  g.style.gridTemplateColumns = 'repeat(' + (state.layout === 1 ? 1 : state.layout === 4 ? 2 : state.layout === 9 ? 3 : 4) + ',minmax(0,1fr))';
  g.className = 'grid-view grid-' + state.layout;
  let html = '';
  for (let i = 0; i < state.layout; i++) html += tileHTML(state.slots[i], i);
  g.innerHTML = html;
  attachVisibleStreams();
}

/* WHEP（WebRTC）实时预览：从 MediaMTX 拉流
 *
 * 商用 NVR 的预览不是“建一次 PeerConnection 就完事”，而是持续守护：
 *  - 每路独立状态机，某一路断开只重连这一路，不影响整墙；
 *  - 连接失败/画面卡住自动指数退避重连；
 *  - 切页、最小化、关窗口时主动释放 WHEP 会话，避免流媒体端会话越堆越多；
 *  - 首屏最多同时启动 2 路，弱摄像头不会拖慢整墙。
 */
const whepConns = new Map();
let whepEpoch = 0;
let whepWatchTimer = null;

function setTileState(chId, text, kind) {
  const tile = queryAll('.tile[data-ch]').find(t => Number(t.dataset.ch) === Number(chId));
  if (!tile) return;
  const el = tile.querySelector('.tile-state');
  if (!el) return;
  el.dataset.kind = kind || 'loading';
  el.style.display = text ? 'flex' : 'none';
  const em = el.querySelector('em');
  if (em && text) em.textContent = text;
}

function setStreamNote(text) {
  const el = queryOne('#pvStreamState');
  if (el) el.textContent = text;
}

function updateStreamNote(extra) {
  const tiles = queryAll('.tile[data-ch]').filter(t => !t.classList.contains('offline'));
  const ok = Array.from(whepConns.values()).filter(e => e.connected).length;
  if (!tiles.length) { setStreamNote('没有在线通道'); return; }
  if (ok) setStreamNote(ok + '/' + tiles.length + ' 路实时画面（WebRTC 低延迟）' + (extra ? ' · ' + extra : ''));
  else setStreamNote('正在连接 ' + tiles.length + ' 路画面…' + (extra ? ' · ' + extra : ''));
}

function dropPC(e) {
  if (!e) return;
  if (e.pc) {
    e.pc.ontrack = null;
    e.pc.onconnectionstatechange = null;
    try { e.pc.close(); } catch (err) { }
    e.pc = null;
  }
  e.connected = false;
  if (e.video) {
    try { e.video.pause(); } catch (err) { }
    e.video.srcObject = null;
    e.video.style.display = 'none';
  }
}

function closeWhepSession(e) {
  if (!e || !e.loc) return;
  const loc = e.loc;
  e.loc = '';
  try {
    fetch('/api/preview/' + e.ch + '/whep?loc=' + encodeURIComponent(loc), {
      method: 'DELETE', credentials: 'include', keepalive: true
    }).catch(() => { });
  } catch (err) { }
}

/**
 * 彻底释放一路预览：关闭 PeerConnection、清理定时器和视频元素。
 */
function teardownWhep(e, notify) {
  if (!e) return;
  if (e.timer) { clearTimeout(e.timer); e.timer = null; }
  e.restarting = false;
  closeWhepSession(e);
  dropPC(e);
}

function closeAllWhep(notify) {
  whepEpoch++;
  whepConns.forEach(e => teardownWhep(e, notify));
  whepConns.clear();
}

function whepEntry(chId, video) {
  let e = whepConns.get(chId);
  if (e && e.video === video) return e;
  if (e) teardownWhep(e, true);
  e = {
    ch: Number(chId), video, pc: null, loc: '', timer: null,
    attempts: 0, restarting: false, connected: false,
    lastTime: 0, lastMove: Date.now(), fails: 0
  };
  whepConns.set(Number(chId), e);
  return e;
}

/**
 * 安排一次 WHEP 重连；soft 表示页面仍在前台，只做退避，不立刻拆流。
 */
function retryWhep(e, label, soft) {
  if (!e || e.restarting) return;
  e.restarting = true;
  e.connected = false;
  setTileState(e.ch, label || '重连中…', 'warn');
  dropPC(e);
  if (!soft) e.attempts = Math.min(e.attempts + 1, 6);
  const wait = soft ? 800 : Math.min(1000 * Math.pow(2, e.attempts), 15000);
  const jitter = soft ? 0 : Math.random() * 400;
  clearTimeout(e.timer);
  e.timer = setTimeout(() => {
    e.timer = null;
    e.restarting = false;
    if (!whepConns.has(e.ch) || whepConns.get(e.ch) !== e) return;
    if (state.page !== 'preview' || document.hidden) return;
    startWhepSafe(e);
  }, wait + jitter);
}

/**
 * 建立一路 WHEP 会话：生成 SDP、POST 到后端代理、挂载远端视频。
 * epoch 用于丢弃旧会话返回，避免切换通道后误挂新视频。
 */
async function startWhep(e, epoch) {
  if (!e || epoch !== whepEpoch) return false;
  if (state.page !== 'preview' || document.hidden) return false;
  const video = e.video;
  if (!video) return false;

  dropPC(e);
  setTileState(e.ch, e.attempts ? '重新连接中…' : '连接中…', 'loading');
  video.style.display = 'block';

  const pc = new RTCPeerConnection({ iceServers: [] });
  e.pc = pc;
  pc.addTransceiver('video', { direction: 'recvonly' });
  pc.addTransceiver('audio', { direction: 'recvonly' });
  // ontrack 必须在 setRemoteDescription 之前绑定：answer 一落地就可能立刻触发 ontrack。
  pc.ontrack = ev => {
    if (e.pc !== pc) return;
    video.srcObject = ev.streams[0] || new MediaStream([ev.track]);
    e.lastTime = 0;
    e.lastMove = Date.now();
    video.play().catch(() => { });
  };
  video.onplaying = () => {
    if (e.pc !== pc) return;
    e.connected = true;
    e.fails = 0;
    e.lastMove = Date.now();
    setTileState(e.ch, '', '');
    updateStreamNote();
  };
  pc.onconnectionstatechange = () => {
    if (e.pc !== pc) return;
    const st = pc.connectionState;
    if (st === 'connected') {
      e.connected = true;
      e.lastMove = Date.now();
      setTileState(e.ch, '', '');
      updateStreamNote();
    } else if (st === 'failed' || st === 'closed') {
      if (e.connected || st === 'failed') retryWhep(e, '连接已断开，重连中…');
    } else if (st === 'disconnected') {
      // disconnected 有时能自己恢复，给 2 秒观察期再动手。
      setTimeout(() => {
        if (e.pc === pc && pc.connectionState === 'disconnected') retryWhep(e, '网络抖动，重连中…');
      }, 2000);
    }
  };

  const offer = await pc.createOffer();
  await pc.setLocalDescription(offer);
  const res = await fetch('/api/preview/' + e.ch + '/whep', {
    method: 'POST', credentials: 'include',
    headers: { 'Content-Type': 'application/sdp' }, body: offer.sdp
  });
  if (res.status === 425) {
    const err = new Error('视频源正在启动');
    err.soft = true;
    throw err;
  }
  if (!res.ok) {
    let msg = 'HTTP ' + res.status;
    try { const j = await res.json(); if (j.error) msg = j.error.message || msg; } catch (err) { }
    throw new Error(msg);
  }
  e.loc = res.headers.get('X-Whep-Location') || '';
  const answer = await res.text();
  if (e.pc !== pc || epoch !== whepEpoch) return false;
  await pc.setRemoteDescription({ type: 'answer', sdp: answer });
  e.lastTime = 0;
  e.lastMove = Date.now();
  return true;
}

function startWhepSafe(e) {
  const epoch = whepEpoch;
  return startWhep(e, epoch).catch(err => {
    if (!whepConns.has(e.ch) || whepConns.get(e.ch) !== e) return;
    if (err && err.soft) {
      setTileState(e.ch, '视频源启动中…', 'warn');
      retryWhep(e, '视频源启动中…', true);
      return;
    }
    e.fails = (e.fails || 0) + 1;
    setTileState(e.ch, e.fails > 3 ? '画面不可用，后台重试中…' : '连接失败，重连中…', 'err');
    retryWhep(e, '', false);
  });
}

/**
 * 仅为当前可见的通道建立连接，隐藏页签不占用服务器转码和带宽。
 */
function attachVisibleStreams() {
  // 重新上墙：先释放旧会话，再按 2 路并发启动，避免同时拉起多个转码/取流。
  closeAllWhep(true);
  const tiles = queryAll('.tile[data-ch]').filter(t => !t.classList.contains('offline'));
  if (!tiles.length) { setStreamNote('没有在线通道'); return; }
  if (state.mediaOK !== true) {
    setStreamNote(tiles.length + ' 路通道在线 · ' + (state.mediaOK === null ? '正在检测流媒体服务…' : 'MediaMTX 未启动，预览为占位画面'));
    return;
  }
  const queue = [];
  tiles.forEach(tile => {
    const v = tile.querySelector('.tile-video');
    if (!v) return;
    const e = whepEntry(Number(tile.dataset.ch), v);
    e.attempts = 0; e.fails = 0;
    queue.push(e);
  });
  setStreamNote('正在连接 ' + queue.length + ' 路画面…');
  let running = 0;
  const pump = () => {
    while (running < 2 && queue.length) {
      const e = queue.shift();
      running++;
      startWhepSafe(e).finally(() => { running--; pump(); });
    }
  };
  pump();
}

/**
 * 周期性检查所有预览连接；卡住时按指数退避重建，页面不可见时暂停。
 */
function whepWatchdog() {
  if (state.page !== 'preview' || document.hidden) return;
  whepConns.forEach(e => {
    if (!e.pc || e.restarting) return;
    const pc = e.pc;
    if (pc.connectionState === 'failed' || pc.connectionState === 'closed') {
      retryWhep(e, '连接已断开，重连中…');
      return;
    }
    const v = e.video;
    if (!v || !v.srcObject) return;
    if (v.readyState >= 2 && !v.paused) {
      if (v.currentTime > e.lastTime + 0.03) {
        e.lastTime = v.currentTime;
        e.lastMove = Date.now();
      } else if (Date.now() - e.lastMove > 6000) {
        // 有连接但时间轴 6 秒没动：典型的转码进程被杀 / 源断流。
        e.lastMove = Date.now();
        retryWhep(e, '画面卡住，重连中…');
      }
    }
  });
}

function renderChanList() {
  const box = queryOne('#chanList');
  if (!box) return;
  box.innerHTML = CH.map(c =>
    '<div class="chan' + (c.id === state.selected ? ' on' : '') + '" data-ch="' + c.id + '">' +
      '<span class="chan-idx">' + padNumber(c.id) + '</span>' +
      '<div class="chan-txt"><b>' + escapeHtml(c.name) + '</b><span>' + c.ip + '</span></div>' +
      '<i class="dot ' + (c.status === 'offline' ? 'off' : (c.status === 'rec' ? 'rec' : '')) + '"></i>' +
    '</div>').join('');
  queryOne('#chanCount').textContent = CH.filter(c => c.status !== 'offline').length + '/' + CH.length;
  updateTopBars();
}

/* 顶部与侧边栏的通道数字一律来自真实通道表，不再写死 */
function updateTopBars() {
  const online = CH.filter(c => c.status !== 'offline').length;
  const off = CH.length - online;
  const nav = queryOne('#navPreview');
  if (nav) nav.textContent = CH.length;
  const on = queryOne('#hdrOnline');
  if (on) on.innerHTML = '<i class="dot"></i>' + online + ' 路在线';
  const warn = queryOne('#hdrWarn');
  if (warn) {
    if (off > 0) {
      const first = CH.find(c => c.status === 'offline');
      warn.style.display = '';
      warn.textContent = first ? (padNumber(first.id) + ' 通道离线重连中' + (off > 1 ? '（共 ' + off + ' 路）' : '')) : '';
    } else {
      warn.style.display = 'none';
    }
  }
}
function renderPtz() {
  const box = queryOne('#ptzPanel');
  if (!box) return;
  const ch = chanById(state.selected) || CH[0];
  box.innerHTML =
    '<div class="panel">' +
      '<div class="panel-t">' + renderIcon('move') + '<span>云台控制 · ' + escapeHtml(ch.name) + '</span>' +
        (ch.ptz ? '' : '<span class="chip mute" style="margin-left:auto">不支持 PTZ</span>') + '</div>' +
      '<div class="panel-b">' +
        '<div class="ptz"' + (ch.ptz ? '' : ' style="opacity:.35;pointer-events:none"') + '>' +
          ['ul|up-left', 'up|up', 'ur|up-right', 'lf|left', 'home|home', 'rt|right', 'dl|down-left', 'dn|down', 'dr|down-right']
            .map(s => { const [p, n] = s.split('|'); return '<button class="p-' + p + '" data-ptz="' + n + '" aria-label="云台 ' + n + '">' + renderIcon(p === 'home' ? 'crosshair' : 'arrow-' + n) + '</button>'; }).join('') +
        '</div>' +
        '<div class="presets">' +
          ['预置位1', '预置位2', '预置位3', '预置位4', '预置位5', '巡航'].map((p, i) =>
            '<button data-preset="' + p + '">' + p + '</button>').join('') +
        '</div>' +
        '<div style="margin-top:12px">' +
          '<div class="srow"><span>变焦</span><b data-zoom-val>1.0×</b></div>' +
          '<input class="range" type="range" min="10" max="300" value="100" data-zoom aria-label="变焦">' +
        '</div>' +
      '</div>' +
    '</div>' +
    '<div class="panel" style="margin-top:10px">' +
      '<div class="panel-t">' + renderIcon('volume-2') + '<span>音频与对讲</span></div>' +
      '<div class="panel-b" style="padding-top:4px">' +
        '<div class="srow"><span>监听音频</span><button class="switch" role="switch" aria-checked="false" data-toggle="listen" aria-label="监听音频"></button></div>' +
        '<div class="srow"><span>双向对讲</span><button class="switch" role="switch" aria-checked="false" data-toggle="talk" aria-label="双向对讲"></button></div>' +
        '<div class="srow"><span>移动侦测报警音</span><button class="switch" role="switch" aria-checked="true" data-toggle="alarmsound" aria-label="报警提示音"></button></div>' +
        '<div class="srow"><span>码流</span><b>' + (state.stream === 'main' ? '主码流 ' + (ch.kbps || '—') + ' kbps' : '子码流 ' + Math.round((ch.kbps || 0) * 0.3) + ' kbps') + '</b></div>' +
        '<div class="srow"><span>实时帧率</span><b>' + (ch.status === 'offline' ? '—' : ch.fps + ' fps') + '</b></div>' +
      '</div>' +
    '</div>';
}

/* 预览交互 */
document.addEventListener('click', e => {
  const t = e.target;

  if (t.closest('[data-layout]')) {
    state.layout = Number(t.closest('[data-layout]').dataset.layout);
    queryAll('[data-layout]').forEach(b => b.classList.toggle('on', b === t.closest('[data-layout]')));
    while (state.slots.length < state.layout) state.slots.push(0);
    for (let i = 0; i < state.layout; i++) {
      if (chanById(state.slots[i])) continue;
      const free = CH.find(c => !state.slots.includes(c.id));
      state.slots[i] = free ? free.id : 0;
    }
    renderGrid();
    return;
  }
  if (t.closest('[data-stream]')) {
    const btn = t.closest('[data-stream]');
    state.stream = btn.dataset.stream;
    queryAll('[data-stream]').forEach(b => b.classList.toggle('on', b === btn));
    renderGrid(); renderPtz();
    showToast(state.stream === 'main' ? '已切换为主码流' : '已切换为子码流（弱网自适应）');
    return;
  }
  const chan = t.closest('.chan');
  if (chan) {
    const chId = Number(chan.dataset.ch);
    const prevSelected = state.selected;
    state.selected = chId;
    if (state.slots.indexOf(chId) === -1) {
      const emptyIdx = state.slots.indexOf(0);
      if (emptyIdx > -1) state.slots[emptyIdx] = chId;
      else {
        const prevIdx = state.slots.indexOf(prevSelected);
        state.slots[prevIdx > -1 ? prevIdx : state.slots.length - 1] = chId;
      }
      renderGrid();
    }
    renderChanList(); renderPtz();
    return;
  }
  if (t.closest('[data-act-all-snap]')) {
    const ids = state.slots.filter(Boolean);
    if (!ids.length) { showToast('当前没有上墙通道', 'warn'); return; }
    showToast('正在对 ' + ids.length + ' 路通道抓图…');
    Promise.all(ids.map(id => apiClient.post('/api/devices/' + id + '/snapshot').catch(err => ({ err: err.message }))))
      .then(res => {
        const ok = res.filter(r => r && r.url);
        const bad = res.length - ok.length;
        showToast('截图完成 ' + ok.length + ' 路' + (bad ? '，失败 ' + bad + ' 路' : ''), bad ? 'warn' : 'ok');
      });
    return;
  }
  const tile = t.closest('.tile');
  if (tile) {
    if (tile.classList.contains('tile-empty')) {
      const first = CH.find(c => !state.slots.includes(c.id)) || CH[0];
      state.slots[Number(tile.dataset.slot)] = first.id;
      state.selected = first.id;
      renderGrid(); renderChanList(); renderPtz();
      return;
    }
    state.selected = Number(tile.dataset.ch);
    renderChanList(); renderPtz();
    const act = t.closest('[data-act]');
    if (act) {
      const a = act.dataset.act;
      if (a === 'snap') {
        const ch = chanById(state.selected);
        apiClient.post('/api/devices/' + ch.id + '/snapshot')
          .then(r => showToast('已截图 ' + ch.name + ' → ' + r.path))
          .catch(apiFail);
      }
      if (a === 'ptz') showToast('云台面板已锁定到 ' + chanById(state.selected).name, 'warn');
      if (a === 'full') openFull(state.selected);
    }
    return;
  }
  if (t.closest('[data-ptz]')) {
    const dir = t.closest('[data-ptz]').dataset.ptz;
    const names = { up: '上', down: '下', left: '左', right: '右', 'up-left': '左上', 'up-right': '右上', 'down-left': '左下', 'down-right': '右下', home: '归位' };
    showToast('云台「' + names[dir] + '」未下发：当前版本未接入 ONVIF PTZ 服务', 'warn');
    return;
  }
  if (t.closest('[data-preset]')) { showToast('预置位功能未接入 ONVIF PTZ 服务', 'warn'); return; }
  const sw = t.closest('[data-toggle]');
  if (sw) {
    sw.setAttribute('aria-checked', sw.getAttribute('aria-checked') === 'true' ? 'false' : 'true');
    const k = sw.dataset.toggle;
    const on = sw.getAttribute('aria-checked') === 'true';
    if (k === 'talk') showToast(on ? '对讲通道已打开（需摄像头支持 G.711）' : '对讲已关闭');
    else if (k === 'listen') showToast(on ? '正在监听现场音频' : '音频监听已静音');
    return;
  }
  if (t.closest('[data-zoom]')) {
    const v = Number(t.closest('[data-zoom]').value) / 100;
    const lbl = queryOne('[data-zoom-val]');
    if (lbl) lbl.textContent = v.toFixed(1) + '×';
  }
});

function openFull(chId) {
  const ch = chanById(chId);
  const src = queryAll('.tile[data-ch]').find(t => Number(t.dataset.ch) === Number(chId));
  const srcVideo = src ? src.querySelector('.tile-video') : null;
  const ov = document.createElement('div');
  ov.className = 'tile-full';
  ov.innerHTML = '<div class="grid-view grid-1" style="grid-template-columns:1fr">' + tileHTML(chId, 0) + '</div>' +
    '<button class="btn" style="position:absolute;left:16px;top:16px;z-index:5" data-close-full>' + renderIcon('x') + '退出全屏 · ' + escapeHtml(ch.name) + '</button>';
  let syncTimer = null;
  const close = () => {
    if (syncTimer) { clearInterval(syncTimer); syncTimer = null; }
    const v = ov.querySelector('.tile-video');
    if (v) { try { v.pause(); } catch (err) { } v.srcObject = null; }
    ov.remove();
    document.removeEventListener('keydown', onKey);
  };
  ov.addEventListener('click', e => { if (e.target.closest('[data-close-full]')) close(); });
  document.body.appendChild(ov);
  // 全屏复用同一路 MediaStream，不再新建 PeerConnection，避免多开一路解码/多占一份带宽。
  const fullVideo = ov.querySelector('.tile-video');
  const stateEl = ov.querySelector('.tile-state');
  if (srcVideo && srcVideo.srcObject && fullVideo) {
    fullVideo.srcObject = srcVideo.srcObject;
    fullVideo.style.display = 'block';
    if (stateEl) stateEl.style.display = 'none';
    fullVideo.play().catch(() => { });
  }
  // 原画面自动重连后会换一个新的 MediaStream，全屏要跟着换，不能停在旧流上。
  syncTimer = setInterval(() => {
    if (!ov.isConnected) { clearInterval(syncTimer); syncTimer = null; return; }
    if (srcVideo && srcVideo.srcObject && fullVideo && fullVideo.srcObject !== srcVideo.srcObject) {
      fullVideo.srcObject = srcVideo.srcObject;
      fullVideo.play().catch(() => { });
    }
  }, 1000);
  const onKey = e => { if (e.key === 'Escape') close(); };
  document.addEventListener('keydown', onKey);
}

/* 拖拽换位 */
function bindDrag() {
  const grid = queryOne('#gridView');
  let fromSlot = null;
  grid.addEventListener('dragstart', e => {
    const tile = e.target.closest('.tile');
    if (!tile) return;
    fromSlot = Number(tile.dataset.slot);
    tile.classList.add('dragging');
    e.dataTransfer.effectAllowed = 'move';
    try { e.dataTransfer.setData('text/plain', String(fromSlot)); } catch (err) { }
  });
  grid.addEventListener('dragend', e => {
    const tile = e.target.closest('.tile');
    if (tile) tile.classList.remove('dragging');
    queryAll('.tile.over', grid).forEach(t => t.classList.remove('over'));
  });
  grid.addEventListener('dragover', e => {
    const tile = e.target.closest('.tile');
    if (!tile) return;
    e.preventDefault();
    queryAll('.tile.over', grid).forEach(t => { if (t !== tile) t.classList.remove('over'); });
    tile.classList.add('over');
  });
  grid.addEventListener('drop', e => {
    const tile = e.target.closest('.tile');
    if (!tile) return;
    e.preventDefault();
    const toSlot = Number(tile.dataset.slot);
    if (fromSlot === null || fromSlot === toSlot) return;
    const a = state.slots[fromSlot], b = state.slots[toSlot];
    state.slots[fromSlot] = b; state.slots[toSlot] = a;
    fromSlot = null;
    renderGrid();
    showToast('画面位置已互换：' + (a ? chanById(a).name : '空') + ' ↔ ' + (b ? chanById(b).name : '空'));
  });
}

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

/**
 * 录像计划
 * 每路通道的录像模式、周计划与事件联动配置。
 * 说明：源文件按功能域拆分，构建脚本按文件名顺序合并为 app.js；
 * 模块之间通过同一全局作用域协作，不改变原有页面加载方式。
 */
/* ============ 录像计划与事件联动 ============ */
const PLAN_MODES = [
  ['off', '不录像'],
  ['cont', '全天连续'],
  ['schedule', '定时录像'],
  ['motion', '移动侦测'],
  ['alarm', '报警联动']
];
const WEEK_CN = ['日', '一', '二', '三', '四', '五', '六'];
const m2t = m => padNumber(Math.floor(m / 60)) + ':' + padNumber(m % 60);
const t2m = s => { const p = String(s || '').split(':'); return (Number(p[0]) || 0) * 60 + (Number(p[1]) || 0); };

function ruleRanges(r) {
  if (!r) return [{ days: [0, 1, 2, 3, 4, 5, 6], start: 480, end: 1200 }];
  if (Array.isArray(r.ranges) && r.ranges.length) return r.ranges;
  if (r.start_min === r.end_min) return [{ days: [0, 1, 2, 3, 4, 5, 6], start: 0, end: 1439 }];
  return [{ days: [0, 1, 2, 3, 4, 5, 6], start: r.start_min, end: r.end_min }];
}
function rangeText(ranges) {
  return ranges.map(rg => {
    const days = (rg.days || []).length === 7 ? '每天' : (rg.days || []).map(d => WEEK_CN[d]).join('');
    return days + ' ' + m2t(rg.start) + '–' + m2t(rg.end);
  }).join('；');
}
function modeChip(mode, enabled) {
  if (!enabled || mode === 'off') return '<span class="chip mute">不录像</span>';
  const map = { cont: ['ok', '全天连续'], schedule: ['warn', '定时录像'], motion: ['warn', '移动侦测'], alarm: ['bad', '报警联动'] };
  const [cls, txt] = map[mode] || ['mute', mode];
  return '<span class="chip ' + cls + '">' + txt + '</span>';
}

function renderPlan() {
  const body = queryOne('#planBody');
  if (!body) return;
  const hint = queryOne('#planHint');
  if (hint) hint.textContent = CH.length ? CH.length + ' 路通道' : '暂无通道';
  if (!CH.length) {
    body.innerHTML = '<tr><td colspan="6"><div class="empty">' + renderIcon('camera') + '请先在「设备管理」添加摄像头</div></td></tr>';
    return;
  }
  body.innerHTML = CH.map(c => {
    const r = c.rule || {};
    const ranges = ruleRanges(r);
    const ev = r.events === true;
    return '<tr>' +
      '<td><b>CH' + padNumber(c.id) + '</b> <span class="tiny muted">' + escapeHtml(c.name) + '</span></td>' +
      '<td>' + modeChip(r.mode, r.enabled !== false) + '</td>' +
      '<td class="tiny mono">' + escapeHtml(rangeText(ranges)) + '</td>' +
      '<td>' + (ev ? '<span class="chip ok">已订阅</span>' : '<span class="chip mute">未开启</span>') + '</td>' +
      '<td class="num tiny">' + (ev ? ((r.event_sec || 30) + ' 秒' + ((r.pre_sec || 0) > 0 ? ' (+' + r.pre_sec + ' 秒预录)' : '')) : '—') + '</td>' +
      '<td><div class="acts"><button class="btn btn-sm" data-planedit="' + c.id + '">' + renderIcon('sliders') + '编辑计划</button>' +
        '<button class="btn btn-sm btn-ghost" data-planevtest="' + c.id + '">测试事件</button></div></td></tr>';
  }).join('');
}

function loadEventStatus() {
  const box = queryOne('#evStatusBox');
  if (!box) return Promise.resolve();
  return Promise.all([
    apiClient.get('/api/events/status').catch(() => null),
    apiClient.get('/api/alarms/').catch(() => null)
  ]).then(([d, ar]) => {
    state.evStatus = d || {};
    const chs = (d && d.channels) || [];
    const map = {};
    chs.forEach(s => { map[s.ch] = s; });
    state.evMap = map;
    if (!box) return;
    let html = '';
    if (!d || !d.enabled) {
      html += '<div class="meta">事件中心未启用（媒体/录像服务关闭）。</div>';
    } else if (!chs.length) {
      html += '<div class="meta">还没有通道开启「事件报警」：在录像计划里打开后，服务会自动向摄像头建立 ONVIF 事件订阅（PullPoint），收到移动侦测就写报警并录一段事件录像。</div>';
    } else {
    const cls = { subscribed: 'ok', connecting: 'warn', unsupported: 'mute', error: 'bad', disabled: 'mute' };
    html += '<div class="meta" style="margin-bottom:8px">设备事件订阅：</div>' + chs.map(s =>
      '<div class="srow" style="align-items:flex-start"><span>CH' + padNumber(s.ch) + ' ' + escapeHtml(s.name) + '</span>' +
      '<span style="text-align:right;max-width:62%"><span class="chip ' + (cls[s.state] || 'mute') + '">' + escapeHtml(s.state) + '</span> ' +
      '<span class="tiny muted mono">' + escapeHtml(s.message || '') + '</span>' +
      (s.topics && s.topics.length ? '<div class="tiny muted mono" style="margin-top:4px">支持主题：' + escapeHtml(s.topics.slice(0, 6).join(' · ')) + '</div>' : '') +
      '</span></div>').join('');
    }
    /* 今日事件报警：新报警落库后 15 秒内出现，顺便给出最近一条的时间 */
    const list = ((ar && ar.alarms) || []).slice().sort((a, b) => a.ts - b.ts);
    const today = state.pb.date || formatDateOnly(Date.now() / 1000);
    const tds = list.filter(a => formatDateOnly(a.ts) === today);
    const hms = ts => { const q = new Date(ts * 1000); return padNumber(q.getHours()) + ':' + padNumber(q.getMinutes()) + ':' + padNumber(q.getSeconds()); };
    const last = tds[tds.length - 1];
    html += '<div class="meta" style="margin-top:10px;padding-top:8px;border-top:1px solid rgba(255,255,255,.06)">当日事件报警 <b>' + tds.length + '</b> 条' +
      (last ? '，最近 ' + hms(last.ts) + ' · ' + escapeHtml(String(last.type || '')) + ' · ' + escapeHtml(String(last.ch || '')) : '') +
      '<span class="tiny muted">（每 15 秒自动刷新）</span></div>';
    box.innerHTML = html;
  }).catch(() => null);
}

/* 编辑计划弹窗 */
function openPlanModal(chId) {
  const c = chanById(chId);
  if (!c) return;
  const r = c.rule || {};
  const draft = {
    mode: (!r.enabled || r.mode === 'off') ? 'off' : (r.mode || 'schedule'),
    ranges: ruleRanges(r).map(x => ({ days: (x.days || [0, 1, 2, 3, 4, 5, 6]).slice(), start: x.start, end: x.end })),
    events: r.events === true,
    event_sec: r.event_sec || 30,
    pre_sec: r.pre_sec === undefined || r.pre_sec === null ? 30 : Number(r.pre_sec) || 0
  };
  const modeOpts = PLAN_MODES.map(([v, l]) => '<option value="' + v + '"' + (v === draft.mode ? ' selected' : '') + '>' + l + '</option>').join('');
  const ov = modal('录像计划 · CH' + padNumber(c.id) + ' ' + escapeHtml(c.name),
    '<div style="display:flex;flex-direction:column;gap:12px">' +
      '<div class="field"><label>录像模式</label><select class="select" id="plMode">' + modeOpts + '</select>' +
        '<span class="hint">全天连续 = 7×24 一直录；定时录像 = 只在下面的时段内录；移动侦测 = 计划时段内只在收到移动侦测事件时录（事前预录 + 事后时长），没有事件不录；报警联动 = 全天布防，收到报警才录。</span></div>' +
      '<div id="plRangeWrap"></div>' +
      '<div style="display:flex;gap:8px;flex-wrap:wrap">' +
        '<button class="btn btn-sm" id="plAddRange">' + renderIcon('plus') + '添加时段</button>' +
        '<button class="btn btn-sm btn-ghost" id="plWeekday">工作日 08:00–20:00</button>' +
        '<button class="btn btn-sm btn-ghost" id="plAllDay">全周 00:00–24:00</button>' +
      '</div>' +
      '<div class="srow"><span>接收摄像头事件报警（ONVIF 订阅）</span><button class="switch" role="switch" aria-checked="' + (draft.events ? 'true' : 'false') + '" id="plEvents" aria-label="事件报警"></button></div>' +
      '<div style="display:flex;gap:10px;flex-wrap:wrap">' +
        '<div class="field" style="flex:1;min-width:160px"><label>事件后录像秒数（5–300）</label><input class="input mono" id="plEventSec" type="number" min="5" max="300" value="' + draft.event_sec + '"></div>' +
        '<div class="field" style="flex:1;min-width:160px"><label>事前预录秒数（0–30，0 关闭）</label><input class="input mono" id="plPreSec" type="number" min="0" max="30" value="' + draft.pre_sec + '"></div>' +
      '</div>' +
      '<div class="note">' + renderIcon('alert-triangle') + '<span>事件订阅需要摄像头支持 ONVIF Events 并把「移动侦测」打开；保存后服务会自动建立 PullPoint 订阅，收到侦测事件立刻写报警，并把「事前 N 秒（最多 30）+ 事后 M 秒」拼成一段事件片段（存到 CHxx_EV），点时间轴上的报警点就能直接看这段；移动侦测模式没事件时不产生连续录像，需要全天不断档请改用定时录像或全天连续。预录需要常驻一路轻量缓冲，设置越大占用的临时写盘越多。</span></div>' +
    '</div>',
    '<button class="btn btn-ghost" data-close>取消</button>' +
    '<button class="btn" id="plTest">测试事件</button>' +
    '<button class="btn btn-primary" id="plSave">保存并生效</button>');
  const renderRanges = () => {
    const wrap = ov.querySelector('#plRangeWrap');
    if (!wrap) return;
    wrap.innerHTML = '<label class="tiny muted" style="display:block;margin-bottom:6px">录像时段（周计划）</label>' +
      draft.ranges.map((rg, i) =>
        '<div class="card" style="padding:10px;margin-bottom:8px;border:1px solid var(--line)">' +
          '<div style="display:flex;gap:6px;flex-wrap:wrap;margin-bottom:8px">' +
            WEEK_CN.map((w, d) => '<button class="btn btn-sm' + ((rg.days || []).includes(d) ? ' btn-primary' : ' btn-ghost') + '" data-day="' + i + ':' + d + '">' + w + '</button>').join('') +
          '</div>' +
          '<div style="display:flex;gap:8px;align-items:center">' +
            '<input class="input mono" type="time" value="' + m2t(rg.start) + '" data-rt="' + i + '" style="width:120px">' +
            '<span class="tiny muted">至</span>' +
            '<input class="input mono" type="time" value="' + m2t(rg.end) + '" data-re="' + i + '" style="width:120px">' +
            '<button class="iconbtn" data-rdel="' + i + '" aria-label="删除时段">' + renderIcon('x') + '</button>' +
          '</div>' +
          '<div class="tiny muted" style="margin-top:6px">' + escapeHtml(rangeText([rg])) + '</div>' +
        '</div>').join('') || '<div class="meta">没有时段：定时/侦测模式下等于全天不生效，请添加。</div>';
  };
  renderRanges();

  ov.addEventListener('click', e => {
    const day = e.target.closest('[data-day]');
    if (day) {
      const [i, d] = day.dataset.day.split(':').map(Number);
      const rg = draft.ranges[i];
      const k = rg.days.indexOf(d);
      if (k >= 0) rg.days.splice(k, 1); else rg.days.push(d);
      renderRanges();
      return;
    }
    const del = e.target.closest('[data-rdel]');
    if (del) { draft.ranges.splice(Number(del.dataset.rdel), 1); renderRanges(); return; }
    if (e.target.closest('#plAddRange')) {
      draft.ranges.push({ days: [0, 1, 2, 3, 4, 5, 6], start: 480, end: 1200 });
      renderRanges();
      return;
    }
    if (e.target.closest('#plWeekday')) {
      draft.ranges = [{ days: [1, 2, 3, 4, 5], start: 480, end: 1200 }];
      renderRanges();
      return;
    }
    if (e.target.closest('#plAllDay')) {
      draft.ranges = [{ days: [0, 1, 2, 3, 4, 5, 6], start: 0, end: 1439 }];
      renderRanges();
      return;
    }
    const sw = e.target.closest('#plEvents');
    if (sw) sw.setAttribute('aria-checked', sw.getAttribute('aria-checked') === 'true' ? 'false' : 'true');
    if (e.target.closest('#plTest')) {
      apiClient.post('/api/events/' + chId + '/test').then(res => {
        showToast(res.in_plan ? '测试事件已触发：已写报警并开始事件录像' : '测试事件已触发，但当前不在计划时段内，只写报警不录像', res.in_plan ? 'ok' : 'warn');
        loadEventStatus();
      }).catch(apiFail);
      return;
    }
    if (e.target.closest('#plSave')) {
      draft.mode = ov.querySelector('#plMode').value;
      draft.events = ov.querySelector('#plEvents').getAttribute('aria-checked') === 'true';
      draft.event_sec = Number(ov.querySelector('#plEventSec').value) || 30;
      const preInp = ov.querySelector('#plPreSec');
      draft.pre_sec = preInp ? Math.max(0, Math.min(30, Number(preInp.value) || 0)) : 0;
      ov.querySelectorAll('[data-rt]').forEach(inp => { draft.ranges[Number(inp.dataset.rt)].start = t2m(inp.value); });
      ov.querySelectorAll('[data-re]').forEach(inp => { draft.ranges[Number(inp.dataset.re)].end = t2m(inp.value); });
      if (draft.mode !== 'off' && draft.mode !== 'cont' && !draft.ranges.length) { showToast('定时/侦测模式至少要有一个时段', 'err'); return; }
      const body = {
        mode: draft.mode, ranges: draft.ranges, events: draft.events && draft.mode !== 'off',
        event_sec: draft.event_sec, pre_sec: draft.pre_sec, post_sec: 10, stream: 'main',
        enabled: draft.mode !== 'off', start_min: 0, end_min: 1439
      };
      apiClient.put('/api/record/rules/' + chId, body).then(() => {
        closeModal();
        showToast('CH' + padNumber(chId) + ' 录像计划已保存并生效');
        loadDevices().then(() => { if (state.page === 'playback') { renderPlan(); loadEventStatus(); } });
      }).catch(apiFail);
    }
  });
}

document.addEventListener('click', e => {
  const edit = e.target.closest('[data-planedit]');
  if (edit) { openPlanModal(Number(edit.dataset.planedit)); return; }
  if (e.target.closest('[data-evsync]')) { loadEventStatus().then(() => showToast('已刷新事件订阅状态')); return; }
  const t = e.target.closest('[data-planevtest]');
  if (t) {
    apiClient.post('/api/events/' + t.dataset.planevtest + '/test').then(res => {
      showToast(res.in_plan ? '测试事件已触发：已写报警并开始事件录像' : '测试事件已触发，但当前不在计划时段内，只写报警不录像', res.in_plan ? 'ok' : 'warn');
      loadEventStatus();
    }).catch(apiFail);
  }
});

/**
 * 录像导出
 * 导出任务创建、进度刷新与下载。
 * 说明：源文件按功能域拆分，构建脚本按文件名顺序合并为 app.js；
 * 模块之间通过同一全局作用域协作，不改变原有页面加载方式。
 */
/* ============ 录像导出 ============ */
PAGE_RENDER.export = function (sec) {
  sec.innerHTML =
    '<div class="page-head"><div><h1>' + renderIcon('download') + '录像导出</h1>' +
    '<p>后台在 NAS 上按任务打包转码为 MP4，任务队列实时回显进度，完成后可直接在浏览器下载或从共享文件夹取回。</p></div>' +
    '<div class="head-actions"><button class="btn" data-exdir id="exDirBtn">' + renderIcon('folder') + '导出目录</button>' +
    '<button class="btn btn-primary" data-exnew>' + renderIcon('plus') + '新建导出任务</button></div></div>' +
    '<div class="split"><div>' +
      '<div class="card"><div class="card-head"><h3>' + renderIcon('list') + '导出任务队列</h3>' +
        '<div class="right"><span class="chip mute" id="exCount">3 个任务</span></div></div>' +
        '<div class="tbl-wrap"><table class="tbl"><thead><tr>' +
          '<th>任务</th><th>通道</th><th>时间范围</th><th>格式</th><th>体积</th><th style="width:150px">进度</th><th>状态</th><th></th>' +
        '</tr></thead><tbody id="exBody"></tbody></table></div>' +
      '</div>' +
      '<div class="note" style="margin-top:12px">' + renderIcon('server') +
        '<span>转码由 NAS 侧 ffmpeg 以 <b>copy 优先、必要时转码</b> 方式执行，单任务并发 1 路以控制 CPU 占用；导出文件与配套截图写入目标共享文件夹，不占用录像主目录配额。</span></div>' +
    '</div>' +
    '<div class="card"><div class="card-head"><h3>' + renderIcon('sliders') + '导出默认设置</h3></div><div class="card-body" style="display:flex;flex-direction:column;gap:12px">' +
      '<div class="field"><label>转码容器</label><select class="select"><option>MP4 (H.264 + AAC)</option><option>MP4 (H.265 原码)</option><option>MKV (无损封装)</option></select></div>' +
      '<div class="field"><label>输出目录</label><input class="input mono" value="/volume1/share/export" readonly></div>' +
      '<div class="srow"><span>同步导出截图</span><button class="switch" role="switch" aria-checked="true" data-toggle="snapx" aria-label="同步导出截图"></button></div>' +
      '<div class="srow"><span>导出后保留原录像</span><button class="switch" role="switch" aria-checked="true" data-toggle="keep" aria-label="保留原录像"></button></div>' +
      '<div class="srow"><span>下载带宽限制</span><b>不限速</b></div>' +
    '</div></div></div>';
  renderExports();
  loadExports();
  queryOne('#exBody').addEventListener('click', e => {
    const b = e.target.closest('[data-ex]');
    if (!b) return;
    const id = b.dataset.ex, act = b.dataset.act;
    if (act === 'dl') { window.open('/api/exports/' + encodeURIComponent(id) + '/download', '_blank'); return; }
    if (act === 'del') {
      if (!confirm('确定删除导出任务 ' + id + '？' + '已生成的文件会一并删除。')) return;
      apiClient.del('/api/exports/' + encodeURIComponent(id)).then(() => { showToast('任务 ' + id + ' 已删除'); loadExports(); }).catch(apiFail);
    }
    if (act === 'retry') {
      const t = state.exports.find(x => x.id === id);
      if (!t) return;
      apiClient.post('/api/exports/', { ch: t.chId, start_ts: t.startTs, end_ts: t.endTs, fmt: t.fmtRaw, snap: t.snap })
        .then(() => { showToast('任务已重新提交'); loadExports(); }).catch(apiFail);
    }
  });
};
function loadExports() {
  return apiClient.get('/api/exports/').then(list => {
    state.exports = (list || []).map(x => {
      const t = x.task || {};
      return {
        id: t.id, chId: t.ch, ch: t.ch_name || ('CH' + padNumber(t.ch)), range: x.range_text,
        fmt: (t.fmt || 'mp4').toLowerCase() === 'mp4' ? 'MP4 (H.264)' : String(t.fmt).toUpperCase(),
        fmtRaw: t.fmt || 'mp4', size: x.size_text || '—', status: t.status === 'failed' ? 'fail' : t.status,
        progress: t.progress || 0, path: t.path, snap: !!t.snap, err: t.err,
        startTs: t.start_ts, endTs: t.end_ts, snapshot: x.snapshot
      };
    });
    if (state.page === 'export') renderExports();
  }).catch(err => { if (state.page === 'export') handleAPIError(err); });
}
function renderExports() {
  const body = queryOne('#exBody');
  if (!body) return;
  const map = { done: ['ok', '已完成'], running: ['warn', '转码中'], queue: ['mute', '排队中'], fail: ['bad', '失败'] };
  body.innerHTML = state.exports.map(t => {
    const [cls, label] = map[t.status] || ['mute', '未知'];
    let act = '';
    if (t.status === 'done') act = '<button class="btn btn-sm" data-ex="' + t.id + '" data-act="dl">' + renderIcon('download') + '下载</button><button class="btn btn-sm btn-ghost" data-ex="' + t.id + '" data-act="del" aria-label="删除">' + renderIcon('x') + '</button>';
    if (t.status === 'running') act = '<button class="btn btn-sm btn-ghost" data-ex="' + t.id + '" data-act="del">取消</button>';
    if (t.status === 'queue') act = '<button class="btn btn-sm btn-ghost" data-ex="' + t.id + '" data-act="del">取消</button>';
    if (t.status === 'fail') act = '<button class="btn btn-sm" data-ex="' + t.id + '" data-act="retry">重试</button><button class="btn btn-sm btn-ghost" data-ex="' + t.id + '" data-act="del">' + renderIcon('x') + '</button>';
    return '<tr><td class="num"><b>' + t.id + '</b></td><td>' + escapeHtml(t.ch) + '</td><td class="num tiny">' + escapeHtml(t.range) + '</td>' +
      '<td class="tiny">' + escapeHtml(t.fmt) + (t.snap ? ' <span class="chip mute">含截图</span>' : '') + '</td>' +
      '<td class="num">' + escapeHtml(t.size) + '</td>' +
      '<td><div class="prog' + (t.status === 'done' ? ' done' : '') + '"><i style="width:' + (t.progress || 0) + '%"></i></div>' +
        '<span class="tiny muted mono">' + (t.progress || 0) + '%' + (t.status === 'fail' && t.err ? ' · ' + escapeHtml(t.err) : '') + '</span></td>' +
      '<td><span class="chip ' + cls + '">' + label + '</span></td>' +
      '<td><div class="acts">' + act + '</div></td></tr>';
  }).join('') || '<tr><td colspan="8"><div class="empty">' + renderIcon('download') + '暂无导出任务</div></td></tr>';
  const c = queryOne('#exCount');
  if (c) c.textContent = state.exports.length + ' 个任务';
}
/* 新建导出任务 */
document.addEventListener('click', e => {
  if (!e.target.closest('[data-exnew]')) return;
  if (!CH.length) { showToast('请先添加设备通道', 'warn'); return; }
  const now = Math.floor(Date.now() / 1000);
  const chOpts = CH.map(c => '<option value="' + c.id + '">' + padNumber(c.id) + ' · ' + escapeHtml(c.name) + '</option>').join('');
  modal('新建导出任务',
    '<div style="display:flex;flex-direction:column;gap:12px">' +
      '<div class="field"><label>选择通道</label><select class="select" id="exCh">' + chOpts + '</select></div>' +
      '<div class="grid-2" style="gap:10px">' +
        '<div class="field"><label>开始时间</label><input class="input mono" type="datetime-local" id="exStart" value="' + formatDateTimeLocal(now - 3600) + '"></div>' +
        '<div class="field"><label>结束时间</label><input class="input mono" type="datetime-local" id="exEnd" value="' + formatDateTimeLocal(now) + '"></div>' +
      '</div>' +
      '<div class="field"><label>输出格式</label><select class="select" id="exFmt"><option value="mp4">MP4 (H.264 + AAC)</option><option value="mkv">MKV (无损封装)</option></select></div>' +
      '<div class="srow"><span>同步导出该时段截图（每 60 秒一张）</span><button class="switch" role="switch" aria-checked="true" id="exSnap" aria-label="同步导出截图"></button></div>' +
      '<div class="note">' + renderIcon('alert-triangle') + '<span>导出由 NAS 侧 ffmpeg 执行，需要系统已安装 ffmpeg；无 ffmpeg 时任务会直接失败并在进度列显示原因。</span></div>' +
    '</div>',
    '<button class="btn btn-ghost" data-close>取消</button><button class="btn btn-primary" data-close id="exSubmit">' + renderIcon('download') + '开始转码导出</button>');
  const snap = queryOne('#exSnap');
  if (snap) snap.addEventListener('click', () => snap.setAttribute('aria-checked', snap.getAttribute('aria-checked') === 'true' ? 'false' : 'true'));
  queryOne('#exSubmit').addEventListener('click', () => {
    const chId = Number(queryOne('#exCh').value);
    const s = queryOne('#exStart').value, en = queryOne('#exEnd').value;
    if (!s || !en) { showToast('请选择起止时间', 'warn'); return; }
    const startTs = Math.floor(new Date(s).getTime() / 1000);
    const endTs = Math.floor(new Date(en).getTime() / 1000);
    if (endTs <= startTs) { showToast('结束时间必须晚于开始时间', 'warn'); return; }
    apiClient.post('/api/exports/', {
      ch: chId, start_ts: startTs, end_ts: endTs,
      fmt: queryOne('#exFmt').value, snap: queryOne('#exSnap').getAttribute('aria-checked') === 'true'
    }).then(t => {
      showToast('任务 ' + t.id + ' 已提交，后台开始转码');
      loadExports();
    }).catch(apiFail);
  });
});
document.addEventListener('click', e => {
  if (e.target.closest('[data-exdir]')) showToast('当前导出目录：' + (state.exportDir || '由后端配置 storage.export_root 决定'));
});

/**
 * 设备管理
 * 通道列表、添加/编辑、ONVIF 发现与取流地址解析。
 * 说明：源文件按功能域拆分，构建脚本按文件名顺序合并为 app.js；
 * 模块之间通过同一全局作用域协作，不改变原有页面加载方式。
 */
/* ============ 设备管理 ============ */
function mapDev(x) {
  const d = x.device || {};
  const st = x.state || d.status || 'offline';
  let status = 'offline';
  if (st === 'rec') status = 'rec';
  else if (st === 'online' || d.status === 'online' || d.status === 'rec') status = 'online';
  return {
    id: d.id, name: d.name, brand: d.brand || '—', model: d.model || '', ip: d.ip, port: d.port,
    proto: d.proto, res: d.res || '—', fps: d.fps, kbps: d.kbps, status, ptz: !!d.ptz, audio: !!d.audio,
    enabled: d.enabled !== false, rtsp_url: d.rtsp_url, username: d.username,
    h: 100 + (d.id * 37) % 180, rule: x.rule || null
  };
}
function loadDevices() {
  return apiClient.get('/api/devices/').then(list => {
    CH.length = 0;
    (list || []).forEach(x => CH.push(mapDev(x)));
    state.slots = state.slots.map(id => (CH.some(c => c.id === id) ? id : 0));
    // 通道 id 不一定是 1..4（老通道删掉后新通道从更大 id 开始），
    // 所以空位要用现有通道补齐，否则预览会一片"未分配通道"。
    for (let i = 0; i < state.slots.length; i++) {
      if (chanById(state.slots[i])) continue;
      const free = CH.find(c => !state.slots.includes(c.id));
      state.slots[i] = free ? free.id : 0;
    }
    if (!chanById(state.selected) && CH.length) state.selected = CH[0].id;
    renderChanList();
    if (state.page === 'preview') { renderGrid(); renderPtz(); }
    if (state.page === 'devices') { renderDevices(); }
  });
}
PAGE_RENDER.devices = function (sec) {
  sec.innerHTML =
    '<div class="page-head"><div><h1>' + renderIcon('camera') + '设备管理</h1>' +
    '<p>ONVIF / RTSP 双协议接入海康、大华、宇视、TP-LINK 等主流 IPC，支持局域网一键搜索、批量添加与 RTSP 手填。</p></div>' +
    '<div class="head-actions"><button class="btn" data-devscan>' + renderIcon('wifi') + '局域网搜索</button>' +
    '<button class="btn" data-devbatch>' + renderIcon('layers') + '批量导入</button>' +
    '<button class="btn btn-primary" data-devmanual>' + renderIcon('plus') + '手动添加 RTSP</button></div></div>' +
    '<div id="devScanBox"></div>' +
    '<div class="grid-4" style="margin-bottom:12px">' +
      '<div class="card kpi"><span class="k-label">' + renderIcon('camera') + '接入通道</span><span class="k-val" id="kpiCh">' + CH.length + '<small>路</small></span><span class="k-sub">已绑定 ' + CH.length + ' 台 IPC</span></div>' +
      '<div class="card kpi"><span class="k-label">' + renderIcon('check') + '在线通道</span><span class="k-val" id="kpiOn">' + CH.filter(c => c.status !== 'offline').length + '<small>/ ' + CH.length + '</small></span><span class="k-sub">断线自动重连已开启</span></div>' +
      '<div class="card kpi"><span class="k-label">' + renderIcon('activity') + '总码率</span><span class="k-val">' + (CH.reduce((a, c) => a + (c.kbps || 0), 0) / 1000).toFixed(1) + '<small>Mbps</small></span><span class="k-sub">主码流合计</span></div>' +
      '<div class="card kpi"><span class="k-label">' + renderIcon('refresh-cw') + '协议分布</span><span class="k-val">' + CH.filter(c => c.proto === 'ONVIF').length + '<small>ONVIF</small> ' + CH.filter(c => c.proto !== 'ONVIF').length + '<small>RTSP</small></span><span class="k-sub">自动识别设备型号</span></div>' +
    '</div>' +
    '<div class="card"><div class="card-head"><h3>' + renderIcon('list') + '通道列表</h3>' +
      '<div class="right"><input class="input" placeholder="搜索名称 / IP" id="devSearch" style="width:180px" aria-label="搜索设备"></div></div>' +
      '<div class="tbl-wrap"><table class="tbl"><thead><tr>' +
        '<th>通道</th><th>名称</th><th>厂商 / 型号</th><th>IP 地址</th><th>协议</th><th>分辨率</th><th>码率</th><th>状态</th><th></th>' +
      '</tr></thead><tbody id="devBody"></tbody></table></div></div>';
  renderDevices();
  queryOne('#devSearch').addEventListener('input', e => renderDevices(e.target.value.trim()));
  loadDevices().catch(apiFail);
};
function renderDevices(q = '') {
  const body = queryOne('#devBody');
  if (!body) return;
  const rows = CH.filter(c => !q || c.name.includes(q) || c.ip.includes(q) || c.brand.includes(q));
  body.innerHTML = rows.map(c => {
    const off = c.status === 'offline';
    return '<tr><td class="num">CH' + padNumber(c.id) + '</td><td><b>' + escapeHtml(c.name) + '</b></td>' +
      '<td class="tiny">' + escapeHtml(c.brand) + ' <span class="muted">' + escapeHtml(c.model) + '</span></td>' +
      '<td class="num">' + escapeHtml(c.ip) + '</td><td><span class="chip mute">' + escapeHtml(c.proto) + '</span></td>' +
      '<td class="num tiny">' + escapeHtml(c.res) + '</td><td class="num tiny">' + (off ? '—' : (c.kbps || 0) + ' kbps') + '</td>' +
      '<td><span class="chip ' + (off ? 'bad' : (c.status === 'rec' ? 'warn' : 'ok')) + '">' + (off ? '离线' : (c.status === 'rec' ? '录像中' : '在线')) + '</span></td>' +
      '<td><div class="acts"><button class="btn btn-sm" data-devtest="' + c.id + '">测试</button><button class="btn btn-sm" data-devcfg="' + c.id + '">配置</button></div></td></tr>';
  }).join('') || '<tr><td colspan="9"><div class="empty">' + renderIcon('camera') + '还没有接入设备，点击右上角“手动添加 RTSP”开始</div></td></tr>';
  const kc = queryOne('#kpiCh'), ko = queryOne('#kpiOn');
  if (kc) kc.innerHTML = CH.length + '<small>路</small>';
  if (ko) ko.innerHTML = CH.filter(c => c.status !== 'offline').length + '<small>/ ' + CH.length + '</small>';
}
document.addEventListener('click', e => {
  const cfg = e.target.closest('[data-devcfg]');
  if (cfg) { openDevDrawer(Number(cfg.dataset.devcfg)); return; }
  const test = e.target.closest('[data-devtest]');
  if (test) {
    const id = Number(test.dataset.devtest);
    test.disabled = true;
    apiClient.post('/api/devices/' + id + '/test').then(r => {
      showToast(r.reachable ? 'TCP 连通 ' + r.addr : '不可达 ' + r.addr + '：' + (r.error || ''), r.reachable ? 'ok' : 'err');
    }).catch(apiFail).then(() => { test.disabled = false; });
    return;
  }
  if (e.target.closest('[data-devscan]')) { runScan(); return; }
  if (e.target.closest('[data-devbatch]')) {
    modal('批量导入局域网设备',
      '<div style="display:flex;flex-direction:column;gap:12px">' +
      '<div class="note">' + renderIcon('alert-triangle') + '<span>批量导入会先做一次 ONVIF WS-Discovery 扫描，再把发现的设备以 <b>admin / 123456</b> 凭据批量建档；密码默认 123456，导入后可在配置抽屉里逐台改。</span></div>' +
      '<div class="field"><label>导入后录像策略</label><select class="select" id="batchRule"><option value="schedule">定时 08:00–20:00</option><option value="schedule24">7×24 连续录像</option><option value="motion" selected>移动侦测录像（事件触发）</option><option value="alarm">仅报警触发</option></select></div>' +
      '<div class="note">' + renderIcon('wifi') + '<span>扫描使用 UDP 组播 239.255.255.250:3702，约 3 秒；跨网段设备不会被发现，请使用手动添加。</span></div></div>',
      '<button class="btn btn-ghost" data-close>取消</button><button class="btn btn-primary" data-close id="batchGo">开始扫描并导入</button>');
    queryOne('#batchGo').addEventListener('click', () => batchImport(queryOne('#batchRule').value));
    return;
  }
  if (e.target.closest('[data-devmanual]')) {
    modal('手动添加 RTSP 设备',
      '<div style="display:flex;flex-direction:column;gap:12px">' +
      '<div class="field"><label>通道名称</label><input class="input" id="ndName" value="新增通道"></div>' +
      '<div class="field"><label>设备 IP</label><input class="input mono" id="ndIP" value="192.168.1.108" placeholder="192.168.1.108"></div>' +
      '<div class="field"><label>RTSP 地址（可留空）</label><input class="input mono" id="ndURL" value="" placeholder="留空将自动向设备索取">' +
      '<span class="hint">留空时按 ONVIF GetStreamUri 自动获取；也可手填：海康 /Streaming/Channels/101 · 大华 /cam/realmonitor?channel=1&amp;subtype=0 · 宇视 /media/video1</span></div>' +
      '<div class="grid-2" style="gap:10px"><div class="field"><label>用户名</label><input class="input mono" id="ndUser" value="admin"></div>' +
      '<div class="field"><label>密码（默认 123456，可改）</label><input class="input mono" id="ndPass" type="text" value="123456"></div></div>' +
      '<div class="field"><label>录像策略</label><select class="select" id="ndRule"><option value="schedule24">7×24 连续录像</option><option value="schedule">定时 08:00–20:00</option><option value="motion" selected>移动侦测录像（事件触发）</option><option value="alarm">仅报警触发</option><option value="off">不录像，仅预览</option></select></div></div>',
      '<button class="btn btn-ghost" data-close>取消</button><button class="btn btn-primary" data-close id="manualGo">测试并添加</button>');
    queryOne('#manualGo').addEventListener('click', () => {
      const ip = queryOne('#ndIP').value.trim();
      const ruleKind = queryOne('#ndRule').value;
      const payload = {
        name: queryOne('#ndName').value.trim() || '新增通道', ip: ip, port: 554, proto: 'RTSP',
        rtsp_url: queryOne('#ndURL').value.trim(), username: queryOne('#ndUser').value.trim(), password: queryOne('#ndPass').value,
        res: '', fps: 0, kbps: 0, ptz: false, audio: false, enabled: true
      };
      if (!/^\d{1,3}(\.\d{1,3}){3}$/.test(ip)) { showToast('IP 地址格式不正确', 'err'); return; }
      if (!payload.rtsp_url) showToast('正在向设备索取取流地址，请稍候…');
      apiClient.post('/api/devices/', payload)
        .then(d => applyRule(d.id, ruleKind).then(() => d))
        .then(d => {
          showToast(d && d.rtsp_url ? '通道已添加，取流地址已自动获取' : '通道已添加（未获取到取流地址，请到配置里补）', d && d.rtsp_url ? 'ok' : 'warn');
          return loadDevices();
        })
        .catch(apiFail);
    });
    return;
  }
  const add = e.target.closest('[data-add-disc]');
  if (add) {
    const ip = add.dataset.addDisc, brand = add.dataset.brand || '', model = add.dataset.model || '';
    add.disabled = true;
    // 不猜路径：交给后端按 ONVIF GetStreamUri 向设备要真实取流地址，
    // 拿不到再退化为常见 RTSP 路径探测。
    apiClient.post('/api/devices/', {
      name: (brand + ' ' + model).trim() || ip, brand: brand, model: model, ip: ip, port: 554,
      proto: 'ONVIF', rtsp_url: '',
      username: 'admin', password: '123456', res: '', fps: 0, kbps: 0,
      ptz: true, audio: false, enabled: true
    }).then(d => {
      const u = d && d.rtsp_url;
      showToast(u ? '已添加 ' + ip + '，取流地址已自动获取' : '已添加 ' + ip + '，未能自动获取取流地址，请在「配置」里读取或手填', u ? 'ok' : 'warn');
      loadDevices();
    })
      .catch(apiFail).then(() => { add.disabled = false; });
    return;
  }
});
function applyRule(chId, kind) {
  if (!chId) return Promise.resolve();
  const allDay = [{ days: [0, 1, 2, 3, 4, 5, 6], start: 0, end: 1439 }];
  const daytime = [{ days: [0, 1, 2, 3, 4, 5, 6], start: 480, end: 1200 }];
  const map = {
    off: { mode: 'off', enabled: false, events: false, ranges: allDay },
    schedule24: { mode: 'cont', enabled: true, events: false, ranges: allDay },
    cont: { mode: 'cont', enabled: true, events: false, ranges: allDay },
    schedule: { mode: 'schedule', enabled: true, events: false, ranges: daytime },
    motion: { mode: 'motion', enabled: true, events: true, event_sec: 30, ranges: daytime },
    alarm: { mode: 'alarm', enabled: true, events: true, event_sec: 30, ranges: allDay }
  };
  const base = { pre_sec: 5, post_sec: 10, stream: 'main', start_min: 0, end_min: 1439, event_sec: 30 };
  return apiClient.put('/api/record/rules/' + chId, Object.assign(base, map[kind] || map.schedule));
}
function runScan() {
  const box = queryOne('#devScanBox');
  if (!box) return;
  box.innerHTML = '<div class="card" style="margin-bottom:12px"><div class="card-body">' +
    '<div class="scanning"><span class="spin"></span>正在通过 ONVIF WS-Discovery 广播探测局域网设备（约 4 秒）…</div></div></div>';
  apiClient.post('/api/devices/scan').then(r => {
    const found = r.found || [];
    const answered = r.answered || 0;
    const known = r.known || 0;
    const ifs = r.interfaces || [];
    const ifLine = ifs.length
      ? '<div class="meta" style="margin-top:8px">探测网卡：' + ifs.map(i =>
          escapeHtml(i.ip + ' ' + (i.name || '')) + (i.replies ? '（' + i.replies + ' 台应答）' : '（无应答）')).join('　·　') + '</div>'
      : '';
    let body;
    if (found.length) {
      body = '<div class="card-body"><div class="disco">' + found.map(d =>
        '<div class="disco-item"><i class="dot"></i><div><b>' + escapeHtml((d.brand || '') + ' ' + (d.model || '')) + '</b><div class="meta">' + escapeHtml(d.ip) + ' · ' + escapeHtml(d.xaddr || '') + '</div></div>' +
        '<button class="btn btn-sm btn-primary" data-add-disc="' + escapeHtml(d.ip) + '" data-brand="' + escapeHtml(d.brand || '') + '" data-model="' + escapeHtml(d.model || '') + '">' + renderIcon('plus') + '添加</button></div>').join('') +
      '</div>' + ifLine + '</div>';
    } else if (answered > 0) {
      body = '<div class="card-body"><div class="empty">' + renderIcon('wifi') + '局域网内应答的 ' + answered + ' 台 ONVIF 设备都已在通道列表中（' + known + ' 台），无需重复添加。' + ifLine + '</div></div>';
    } else {
      body = '<div class="card-body"><div class="empty">' + renderIcon('wifi') +
        '<div>没有收到任何 ONVIF 应答（已发出 ' + (r.probes || 0) + ' 个探测包）。</div>' +
        '<div class="meta" style="margin-top:8px;text-align:left">请依次排查：<br>1) 摄像机与运行本服务的机器是否在同一网段（跨网段组播到不了，请用手动添加）<br>2) 摄像机 Web 后台里 ONVIF / WS-Discovery 是否开启（海康需另建 ONVIF 用户）<br>3) 本机防火墙是否放行 UDP 3702 入站</div>' +
        ifLine + '</div></div>';
    }
    box.innerHTML = '<div class="card" style="margin-bottom:12px"><div class="card-head"><h3>' + renderIcon('wifi') +
      (found.length ? '发现 ' + found.length + ' 台未接入设备' : (answered ? '设备均已接入' : '未发现设备')) + '</h3>' +
      '<div class="right"><span class="chip ' + (found.length ? 'ok' : 'warn') + '">扫描完成</span><button class="iconbtn" data-devscan aria-label="重新扫描">' + renderIcon('refresh-cw') + '</button></div></div>' +
      body + '</div>';
    showToast(found.length ? '扫描完成：发现 ' + found.length + ' 台新设备' : (answered ? '扫描完成：' + answered + ' 台设备已在通道中' : '扫描完成：没有收到 ONVIF 应答'), found.length ? 'ok' : 'warn');
  }).catch(err => { box.innerHTML = ''; handleAPIError(err); });
}
function batchImport(kind) {
  showToast('正在扫描局域网设备…');
  apiClient.post('/api/devices/scan').then(r => {
    const found = r.found || [];
    if (!found.length) { showToast('没有发现可导入的设备', 'warn'); return; }
    let chain = Promise.resolve(), done = 0, failed = 0;
    found.forEach(f => {
      chain = chain.then(() => apiClient.post('/api/devices/', {
        name: ((f.brand || '') + ' ' + (f.model || '')).trim() || f.ip, brand: f.brand || '', model: f.model || '',
        ip: f.ip, port: 554, proto: 'ONVIF', username: 'admin', password: '', res: '1920×1080',
        fps: 25, kbps: 2048, ptz: true, audio: false, enabled: true
      }).then(d => applyRule(d.id, kind)).then(() => { done++; }).catch(() => { failed++; }));
    });
    chain.then(() => { showToast('批量导入完成：成功 ' + done + ' 台' + (failed ? '，失败 ' + failed + ' 台' : ''), failed ? 'warn' : 'ok'); loadDevices(); });
  }).catch(apiFail);
}
function openDevDrawer(id) {
  const c = chanById(id);
  if (!c) return;
  const rule = c.rule || {};
  const modeVal = !rule.enabled || rule.mode === 'off' ? 'off'
    : (rule.mode === 'cont' ? 'cont' : (rule.mode === 'schedule' ? 'schedule' : (rule.mode || 'schedule')));
  const d = document.createElement('div');
  d.className = 'drawer';
  d.innerHTML = '<div class="drawer-h">' + renderIcon('sliders') + '<b>通道配置 · CH' + padNumber(c.id) + ' ' + escapeHtml(c.name) + '</b>' +
    '<button class="iconbtn" style="margin-left:auto" data-dclose aria-label="关闭">' + renderIcon('x') + '</button></div>' +
    '<div class="drawer-b">' +
      '<div class="field"><label>通道名称</label><input class="input" id="dvName" value="' + escapeHtml(c.name) + '"></div>' +
      '<div class="grid-2" style="gap:10px">' +
        '<div class="field"><label>设备 IP</label><input class="input mono" id="dvIP" value="' + escapeHtml(c.ip) + '"></div>' +
        '<div class="field"><label>端口</label><input class="input mono" id="dvPort" value="' + (c.port || 554) + '"></div>' +
      '</div>' +
      '<div class="field"><label>RTSP 地址</label>' +
        '<div style="display:flex;gap:6px"><input class="input mono" id="dvURL" style="flex:1" value="' + escapeHtml(c.rtsp_url || '') + '">' +
        '<button class="btn btn-sm" data-dvfetch>' + renderIcon('refresh-cw') + '从设备读取</button></div>' +
        '<span class="hint">未知品牌不用猜路径：点“从设备读取”走 ONVIF GetStreamUri 自动获取</span></div>' +
      '<div class="grid-2" style="gap:10px">' +
        '<div class="field"><label>用户名</label><input class="input mono" id="dvUser" value="' + escapeHtml(c.username || '') + '"></div>' +
        '<div class="field"><label>密码（留空不修改）</label><input class="input mono" id="dvPass" type="password" value=""></div>' +
      '</div>' +
      '<div class="grid-2" style="gap:10px">' +
        '<div class="field"><label>分辨率（自动读取）</label><input class="input mono" id="dvRes" value="' + escapeHtml(c.res || '') + '"></div>' +
        '<div class="field"><label>帧率 / 码率</label><div style="display:flex;gap:6px"><input class="input mono" id="dvFPS" value="' + (c.fps || 25) + '"><input class="input mono" id="dvKbps" value="' + (c.kbps || 2048) + '"></div></div>' +
      '</div>' +
      '<div class="srow"><span>启用该通道</span><button class="switch" role="switch" aria-checked="' + (c.enabled ? 'true' : 'false') + '" id="dvEnabled" aria-label="启用通道"></button></div>' +
      '<div class="srow"><span>云台 PTZ</span><button class="switch" role="switch" aria-checked="' + (c.ptz ? 'true' : 'false') + '" id="dvPTZ" aria-label="PTZ"></button></div>' +
      '<div class="srow"><span>音频采集（G.711）</span><button class="switch" role="switch" aria-checked="' + (c.audio ? 'true' : 'false') + '" id="dvAudio" aria-label="音频采集"></button></div>' +
      '<div class="field"><label>录像策略</label><select class="select" id="dvRule">' +
        '<option value="cont"' + (modeVal === 'cont' ? ' selected' : '') + '>7×24 全天连续录像</option>' +
        '<option value="schedule"' + (modeVal === 'schedule' ? ' selected' : '') + '>定时录像（08:00–20:00）</option>' +
        '<option value="motion"' + (modeVal === 'motion' ? ' selected' : '') + '>移动侦测录像（事件触发）</option>' +
        '<option value="alarm"' + (modeVal === 'alarm' ? ' selected' : '') + '>报警联动录像（事件触发）</option>' +
        '<option value="off"' + (modeVal === 'off' ? ' selected' : '') + '>不录像，仅预览</option>' +
      '</select><span class="hint">更细的周计划（多时段、事件后录像时长）在「录像回放 → 录像计划」里编辑</span></div>' +
      '<div class="note warn">' + renderIcon('alert-triangle') + '<span>修改后会立即重建该通道的拉流与录像进程，约中断 3–5 秒。</span></div>' +
    '</div>' +
    '<div class="drawer-f"><button class="btn btn-danger btn-ghost" data-ddel>删除通道</button><button class="btn btn-ghost" data-dclose>取消</button><button class="btn btn-primary" data-dsave>保存并应用</button></div>';
  document.body.appendChild(d);
  d.addEventListener('click', e => {
    if (e.target.closest('[data-dclose]')) d.remove();
    const sw = e.target.closest('.switch');
    if (sw) sw.setAttribute('aria-checked', sw.getAttribute('aria-checked') === 'true' ? 'false' : 'true');
    const fetchBtn = e.target.closest('[data-dvfetch]');
    if (fetchBtn) {
      fetchBtn.disabled = true;
      const old = fetchBtn.innerHTML;
      fetchBtn.innerHTML = '<span class="spin"></span>读取中…';
      apiClient.post('/api/devices/' + id + '/onvif/resolve')
        .then(r => {
          if (r && r.success) {
            queryOne('#dvURL').value = r.uri || '';
            showToast('已获取取流地址' + (r.profile ? '（' + r.profile + '）' : '') + (r.note ? '：' + r.note : ''), 'ok');
          } else {
            showToast((r && r.error) || '设备未返回取流地址', 'err');
          }
        })
        .catch(apiFail)
        .then(() => { fetchBtn.disabled = false; fetchBtn.innerHTML = old; });
    }
    if (e.target.closest('[data-ddel]')) {
      if (!confirm('确定删除通道 CH' + padNumber(id) + ' ' + c.name + '？历史录像文件会保留。')) return;
      apiClient.del('/api/devices/' + id).then(() => { d.remove(); showToast('通道已删除'); loadDevices(); }).catch(apiFail);
    }
    if (e.target.closest('[data-dsave]')) {
      const payload = {
        name: queryOne('#dvName').value.trim(), ip: queryOne('#dvIP').value.trim(), port: Number(queryOne('#dvPort').value) || 554,
        proto: c.proto, rtsp_url: queryOne('#dvURL').value.trim(), username: queryOne('#dvUser').value.trim(),
        res: queryOne('#dvRes').value.trim(), fps: Number(queryOne('#dvFPS').value) || 0, kbps: Number(queryOne('#dvKbps').value) || 0,
        ptz: queryOne('#dvPTZ').getAttribute('aria-checked') === 'true',
        audio: queryOne('#dvAudio').getAttribute('aria-checked') === 'true',
        enabled: queryOne('#dvEnabled').getAttribute('aria-checked') === 'true'
      };
      const pwd = queryOne('#dvPass').value;
      if (pwd) payload.password = pwd;
      const ruleKind = queryOne('#dvRule').value;
      apiClient.put('/api/devices/' + id, payload)
        .then(() => applyRule(id, ruleKind))
        .then(() => { d.remove(); showToast('CH' + padNumber(id) + ' 配置已保存并生效'); loadDevices(); })
        .catch(apiFail);
    }
  });
}

/**
 * 存储管理
 * 录像目录、磁盘容量、覆盖策略与健康状态。
 * 说明：源文件按功能域拆分，构建脚本按文件名顺序合并为 app.js；
 * 模块之间通过同一全局作用域协作，不改变原有页面加载方式。
 */
/* ============ 存储管理 ============ */
PAGE_RENDER.storage = function (sec) {
  sec.innerHTML =
    '<div class="page-head"><div><h1>' + renderIcon('hard-drive') + '存储管理</h1>' +
    '<p>录像目录就是一块"硬盘"：可添加多个目录，开录前先看哪块盘装得下一整片，装不下的跳过；写满一块再切下一块，某块盘满了只删这块盘里最早的录像。</p></div>' +
    '<div class="head-actions"><button class="btn" data-diskcheck>' + renderIcon('refresh-cw') + '重新检测</button>' +
    '<button class="btn btn-primary" data-disk-save>' + renderIcon('check') + '保存策略</button></div></div>' +
    '<div id="storageWrap"><div class="card"><div class="card-body"><div class="empty">' + renderIcon('refresh-cw') + '正在读取存储状态…</div></div></div></div>';
  loadStorage();
};

function storageRoots() { return state.stRoots || []; }

function loadStorage() {
  const wrap = queryOne('#storageWrap');
  if (!wrap) return;
  return apiClient.get('/api/storage/').then(d => {
    state.stCache = d;
    const roots = d.roots || [];
    if (!state.stRoots || state.stRoots.length !== roots.length) state.stRoots = roots.map(r => r.path);
    else state.stRoots = state.stRoots.filter(p => roots.some(r => r.path === p) || state.stDirty);
    if (!state.stRoots.length) state.stRoots = roots.map(r => r.path);
    renderStorageBody();
  }).catch(apiFail);
}

function renderStorageBody() {
  const wrap = queryOne('#storageWrap');
  const d = state.stCache;
  if (!wrap || !d) return;
  const roots = d.roots || [];
  const policy = d.policy || {};
  const paths = storageRoots();
  const totalGB = roots.reduce((a, r) => a + (r.total_gb || 0), 0);
  const usedGB = roots.reduce((a, r) => a + (r.used_gb || 0), 0);
  const segs = roots.reduce((a, r) => a + (r.segments || 0), 0);
  const sizeBytes = roots.reduce((a, r) => a + (r.size || 0), 0);
  const kbps = CH.reduce((a, c) => a + (c.kbps || 0), 0) || 2048;
  const freeGB = Math.max(0, totalGB - usedGB);
  const days = kbps > 0 ? (freeGB * 1073741824 * 8) / (kbps * 1000 * 86400) : 0;

  const rows = paths.map((p, i) => {
    const r = roots.find(x => x.path === p);
    if (!r) {
      return '<div class="disk" style="border:1px dashed var(--line);border-radius:8px">' +
        '<div class="disk-top">' + renderIcon('hard-drive') + '<b>' + escapeHtml(p) + '</b>' +
        '<span class="chip warn">待保存</span>' +
        '<div style="margin-left:auto;display:flex;gap:4px">' +
        '<button class="iconbtn" data-rootup="' + i + '" aria-label="上移">↑</button>' +
        '<button class="iconbtn" data-rootdown="' + i + '" aria-label="下移">↓</button>' +
        '<button class="iconbtn" data-rootdel="' + i + '" aria-label="移除">' + renderIcon('x') + '</button></div></div>' +
        '<div class="mono tiny muted">保存后自动建目录并开始写入</div></div>';
    }
    const pct = r.percent || 0;
    const chip = !r.online ? '<span class="chip bad">不可访问</span>'
      : (r.writable ? '<span class="chip ok">可写</span>' : '<span class="chip warn">只读</span>');
    return '<div class="disk" style="border:1px solid var(--line);border-radius:8px">' +
      '<div class="disk-top">' + renderIcon('hard-drive') + '<b>目录 ' + (i + 1) + '</b>' +
      '<span class="chip mute">' + (r.segments || 0) + ' 段 · ' + formatGigabytes((r.size || 0) / 1073741824) + '</span>' + chip +
      '<div style="margin-left:auto;display:flex;gap:4px">' +
      '<button class="iconbtn" data-rootup="' + i + '" aria-label="上移">↑</button>' +
      '<button class="iconbtn" data-rootdown="' + i + '" aria-label="下移">↓</button>' +
      '<button class="iconbtn" data-rootdel="' + i + '" aria-label="移除">' + renderIcon('x') + '</button></div></div>' +
      '<div class="mono tiny muted">' + escapeHtml(r.path) + '</div>' +
      '<div class="disk-bar"><i style="width:' + pct + '%;background:' + (pct > 88 ? 'linear-gradient(90deg,#C13A3E,#FF5A5F)' : 'linear-gradient(90deg,#1D4ED8,#60A5FA)') + '"></i></div>' +
      '<div class="disk-legend"><span>' + (r.used_gb || 0).toFixed(1) + ' GB 已用</span><span>' + (r.free_gb || 0).toFixed(1) + ' GB 可用 / 共 ' + (r.total_gb || 0).toFixed(1) + ' GB</span></div>' +
      '</div>';
  }).join('');

  wrap.innerHTML =
    '<div class="grid-4" style="margin-bottom:14px">' +
      '<div class="card kpi"><span class="k-label">' + renderIcon('hard-drive') + '总容量</span><span class="k-val">' + (totalGB / 1024).toFixed(1) + '<small>TB</small></span><span class="k-sub">' + roots.length + ' 块录像目录</span></div>' +
      '<div class="card kpi"><span class="k-label">' + renderIcon('database') + '已用空间</span><span class="k-val">' + (usedGB / 1024).toFixed(2) + '<small>TB</small></span><span class="k-sub">占用 ' + (totalGB ? (usedGB / totalGB * 100).toFixed(0) : 0) + '%</span></div>' +
      '<div class="card kpi"><span class="k-label">' + renderIcon('clock') + '剩余可录</span><span class="k-val">' + days.toFixed(0) + '<small>天</small></span><span class="k-sub">按当前 ' + CH.length + ' 路 ' + kbps + 'kbps 估算</span></div>' +
      '<div class="card kpi"><span class="k-label">' + renderIcon('alert-triangle') + '覆盖阈值</span><span class="k-val">' + (policy.overwrite_percent || 90) + '<small>%</small></span><span class="k-sub">每块目录各自清理最旧</span></div>' +
    '</div>' +
    '<div class="split"><div class="card"><div class="card-head"><h3>' + renderIcon('hard-drive') + '录像目录（每块盘一个目录）</h3>' +
      '<div class="right"><span class="chip ok">已索引 ' + segs + ' 个分片</span></div></div>' +
      '<div class="card-body" style="display:flex;flex-direction:column;gap:12px">' +
      (rows || '<div class="empty">' + renderIcon('hard-drive') + '还没有配置录像目录</div>') +
      '<div style="display:flex;gap:8px;margin-top:4px"><input class="input mono" id="stNewRoot" placeholder="新增目录，如 D:\\nvrdata2 或 \\\\NAS\\录像" style="flex:1"><button class="btn" data-rootadd>' + renderIcon('plus') + '添加目录</button></div>' +
      '<div class="note">' + renderIcon('alert-triangle') + '<span>列表顺序 = 写入顺序：开录前先确认这块盘能整片录完，装不下的直接跳过用下一块；当前盘空间不足时不砍正在录的片子，等这一片写完、切下一片的那一刻才换盘，最多丢几秒。只剩几十兆才兜底停一下。移除目录只停止写入，不删已有录像。</span></div>' +
      '</div></div>' +
      '<div class="card"><div class="card-head"><h3>' + renderIcon('settings') + '录像策略</h3></div><div class="card-body" style="display:flex;flex-direction:column;gap:12px">' +
      '<div class="field"><label>录像保留天数（超过就删最早的）</label><input class="input mono" id="stKeep" type="number" min="1" value="' + (policy.keep_days || 30) + '"></div>' +
      '<div class="field"><label>覆盖阈值（单块目录占用达到该比例后删该盘最旧录像）</label><input class="input mono" id="stOverwrite" type="number" min="50" max="98" value="' + (policy.overwrite_percent || 90) + '"></div>' +
      '<div class="field"><label>切盘空间门槛（剩余低于该 GB 数就换下一块）</label><input class="input mono" id="stMinFree" type="number" min="0" max="200" value="' + (typeof policy.min_free_gb === 'number' ? policy.min_free_gb : 5) + '"></div>' +
      '<div class="field"><label>录像分片时长（分钟）</label><input class="input mono" id="stSeg" type="number" min="1" max="60" value="' + (policy.segment_minutes || 10) + '"></div>' +
      '<div class="srow"><span>目录满自动覆盖</span><button class="switch" role="switch" aria-checked="' + (policy.overwrite_enabled ? 'true' : 'false') + '" id="stOverSw" aria-label="目录满自动覆盖"></button></div>' +
      '<div class="note">' + renderIcon('info') + '<span>写入采用分段文件 + SQLite 索引，断电只损坏当前分片。清理只删除录像目录内符合命名规则的文件。</span></div>' +
      '</div></div></div>';

  const sw = queryOne('#stOverSw');
  if (sw) sw.addEventListener('click', () => sw.setAttribute('aria-checked', sw.getAttribute('aria-checked') === 'true' ? 'false' : 'true'));
}

document.addEventListener('click', e => {
  if (e.target.closest('[data-diskcheck]')) {
    apiClient.post('/api/storage/scan').then(() => { showToast('录像目录检测完成'); state.stDirty = false; loadStorage(); }).catch(apiFail);
  }
  if (e.target.closest('[data-disk-save]')) {
    const payload = {
      overwrite_percent: Number(queryOne('#stOverwrite').value),
      overwrite_enabled: queryOne('#stOverSw').getAttribute('aria-checked') === 'true',
      keep_days: Number(queryOne('#stKeep').value),
      min_free_gb: Number(queryOne('#stMinFree').value),
      segment_minutes: Number(queryOne('#stSeg').value),
      record_roots: storageRoots()
    };
    if (!(payload.overwrite_percent >= 50 && payload.overwrite_percent <= 98)) { showToast('覆盖阈值应在 50–98 之间', 'err'); return; }
    if (!(payload.keep_days >= 1)) { showToast('保留天数至少 1 天', 'err'); return; }
    if (!(payload.min_free_gb >= 0 && payload.min_free_gb <= 200)) { showToast('空间门槛应在 0–200 GB', 'err'); return; }
    if (!(payload.segment_minutes >= 1 && payload.segment_minutes <= 60)) { showToast('分片时长应在 1–60 分钟', 'err'); return; }
    if (!payload.record_roots.length) { showToast('至少保留一个录像目录', 'err'); return; }
    apiClient.put('/api/storage/policy', payload).then(() => {
      showToast('存储策略已保存并热生效');
      state.stDirty = false;
      state.stRoots = null;
      loadStorage();
    }).catch(apiFail);
  }
  const up = e.target.closest('[data-rootup]');
  if (up) {
    const i = Number(up.dataset.rootup);
    if (i > 0) {
      const arr = storageRoots().slice();
      arr.splice(i - 1, 0, arr.splice(i, 1)[0]);
      state.stRoots = arr; state.stDirty = true; renderStorageBody();
    }
    return;
  }
  const down = e.target.closest('[data-rootdown]');
  if (down) {
    const i = Number(down.dataset.rootdown), arr = storageRoots().slice();
    if (i < arr.length - 1) {
      arr.splice(i + 1, 0, arr.splice(i, 1)[0]);
      state.stRoots = arr; state.stDirty = true; renderStorageBody();
    }
    return;
  }
  const del = e.target.closest('[data-rootdel]');
  if (del) {
    const i = Number(del.dataset.rootdel);
    if (storageRoots().length <= 1) { showToast('至少保留一个录像目录', 'warn'); return; }
    if (!confirm('停止向该目录写入？已有录像文件不会删除。')) return;
    state.stRoots = storageRoots().filter((_, k) => k !== i);
    state.stDirty = true;
    renderStorageBody();
    showToast('已从列表移除，点"保存策略"生效', 'warn');
    return;
  }
  if (e.target.closest('[data-rootadd]')) {
    const inp = queryOne('#stNewRoot');
    const v = inp ? inp.value.trim() : '';
    if (!v) { showToast('请填写目录绝对路径', 'err'); return; }
    if (storageRoots().includes(v)) { showToast('该目录已在列表里', 'warn'); return; }
    state.stRoots = storageRoots().concat([v]);
    state.stDirty = true;
    renderStorageBody();
    showToast('已加入列表（排在第 ' + storageRoots().length + ' 块），保存后生效', 'ok');
  }
});

/**
 * 报警中心
 * 报警列表、确认、截图查看与筛选。
 * 说明：源文件按功能域拆分，构建脚本按文件名顺序合并为 app.js；
 * 模块之间通过同一全局作用域协作，不改变原有页面加载方式。
 */
/* ============ 报警中心 ============ */
function alarmTimeText(ts) {
  const d = new Date(ts * 1000);
  const now = new Date();
  const dayStr = x => x.getFullYear() + '-' + padNumber(x.getMonth() + 1) + '-' + padNumber(x.getDate());
  const y = new Date(now.getTime() - 86400000);
  const t = padNumber(d.getHours()) + ':' + padNumber(d.getMinutes()) + ':' + padNumber(d.getSeconds());
  if (dayStr(d) === dayStr(now)) return '今天 ' + t;
  if (dayStr(d) === dayStr(y)) return '昨天 ' + t;
  return padNumber(d.getMonth() + 1) + '-' + padNumber(d.getDate()) + ' ' + t;
}
function loadAlarms() {
  return apiClient.get('/api/alarms/').then(r => {
    ALARMS.length = 0;
    (r.alarms || []).forEach((a, i) => ALARMS.push({
      id: a.id, type: a.type, level: a.level || (/移动/.test(a.type || '') ? 'warning' : 'alarm'),
      ch: a.ch, ts: a.ts, time: alarmTimeText(a.ts),
      conf: a.conf, ack: a.ack, snapshot: a.snapshot, h: 100 + (i * 23) % 180
    }));
    const n = r.unacked || 0;
    ['#alarmCnt', '#alarmNavCnt'].forEach(sel => {
      const el = queryOne(sel);
      if (!el) return;
      el.textContent = n > 99 ? '99+' : String(n);
      el.style.display = n ? '' : 'none';
    });
    if (state.page === 'alarms') renderAlarms();
  }).catch(err => { if (state.page === 'alarms') handleAPIError(err); });
}
function renderAlarms() {
  const grid = queryOne('#alarmGrid');
  if (!grid) return;
  grid.innerHTML = ALARMS.map(a => {
    const ack = a.ack;
    const lvl = a.level === 'warning';
    return '<div class="alarm-card"><div class="alarm-shot">' +
      '<div class="scene" style="--h:' + a.h + '"></div>' +
      (a.snapshot ? '<img src="' + escapeHtml(a.snapshot) + '" alt="报警快照" style="width:100%;height:100%;object-fit:cover;position:relative;z-index:1" onerror="this.remove()">' : '') +
      '<span class="tp"><span class="chip ' + (ack ? 'mute' : (lvl ? 'warn' : 'bad')) + '">' + (ack ? '已确认' : '未处理') + '</span></span>' +
      '<span class="stamp">' + escapeHtml(a.id) + ' · ' + escapeHtml(a.time.replace('今天 ', '')) + '</span></div>' +
      '<div class="alarm-b"><b><span class="chip ' + (lvl ? 'warn' : 'bad') + '" style="margin-right:5px">' + (lvl ? '警告' : '报警') + '</span>' + escapeHtml(a.type) + ' · ' + escapeHtml(a.ch) + '</b>' +
        '<div class="meta"><span>' + escapeHtml(a.time) + '</span>' + (a.conf ? '<span>置信度 ' + a.conf + '%</span>' : '') + '</div>' +
        '<div style="display:flex;gap:6px;margin-top:2px">' +
          '<button class="btn btn-sm" data-alarm-ack="' + escapeHtml(a.id) + '"' + (ack ? ' disabled' : '') + '>' + renderIcon('check') + '确认</button>' +
          '<button class="btn btn-sm btn-ghost" data-alarm-shot="' + escapeHtml(a.id) + '">' + renderIcon('image') + '看快照</button>' +
        '</div></div></div>';
  }).join('') || '<div class="empty" style="grid-column:1/-1">' + renderIcon('bell') + '暂无报警记录</div>';
}
PAGE_RENDER.alarms = function (sec) {
  sec.innerHTML =
    '<div class="page-head"><div><h1>' + renderIcon('bell') + '报警中心</h1>' +
    '<p>移动侦测按<b>警告预警</b>展示，越界、遮挡、报警输入与硬盘异常按报警处理；报警快照保留 7 天后自动清理。</p></div>' +
    '<div class="head-actions"><button class="btn" data-alarm-demo>' + renderIcon('bell') + '模拟报警弹窗</button>' +
    '<button class="btn btn-primary" data-alarm-all>' + renderIcon('check') + '全部确认</button></div></div>' +
    '<div class="grid-3" id="alarmGrid"><div class="empty" style="grid-column:1/-1">正在加载…</div></div>';
  loadAlarms();
};
document.addEventListener('click', e => {
  const ack = e.target.closest('[data-alarm-ack]');
  if (ack) {
    apiClient.post('/api/alarms/' + encodeURIComponent(ack.dataset.alarmAck) + '/ack')
      .then(() => { showToast('报警 ' + ack.dataset.alarmAck + ' 已确认'); loadAlarms(); })
      .catch(apiFail);
    return;
  }
  if (e.target.closest('[data-alarm-all]')) {
    apiClient.post('/api/alarms/ack-all').then(r => { showToast('已确认 ' + (r.acked || 0) + ' 条报警'); loadAlarms(); }).catch(apiFail);
    return;
  }
  const shot = e.target.closest('[data-alarm-shot]');
  if (shot) {
    const a = ALARMS.find(x => x.id === shot.dataset.alarmShot);
    if (!a) return;
    modal('报警快照 · ' + escapeHtml(a.id),
      '<div style="aspect-ratio:16/9;border-radius:8px;overflow:hidden;position:relative;border:1px solid var(--line);background:#000">' +
        (a.snapshot ? '<img src="' + escapeHtml(a.snapshot) + '" alt="报警快照" style="width:100%;height:100%;object-fit:contain">' : '<div class="scene" style="--h:' + a.h + '"></div>') +
        '<div style="position:absolute;inset:0;z-index:2;padding:10px;background:linear-gradient(180deg,rgba(4,7,10,.5),transparent 40%,rgba(4,7,10,.7));display:flex;flex-direction:column;justify-content:space-between;pointer-events:none">' +
          '<div class="mono tiny" style="color:#E1EAF8">' + escapeHtml(a.ch) + ' · ' + escapeHtml(a.type) + '</div>' +
          '<div class="mono tiny" style="color:#E1EAF8">' + escapeHtml(a.time) + '</div></div></div>' +
      '<div class="srow" style="margin-top:10px"><span>快照</span><b class="tiny">' + (a.snapshot ? escapeHtml(a.snapshot) : '该报警未保存快照') + '</b></div>',
      '<button class="btn btn-ghost" data-close>关闭</button>' + (a.snapshot ? '<a class="btn btn-primary" href="' + escapeHtml(a.snapshot) + '" download>' + renderIcon('download') + '下载快照</a>' : ''));
    return;
  }
  if (e.target.closest('[data-alarm-demo]')) {
    modal('触发测试报警',
      '<div class="note warn" style="margin-bottom:12px">' + renderIcon('bell') + '<span>将调用 <b>POST /api/alarms</b> 写入一条报警并推送到所有在线客户端的 WebSocket，可用于验证报警弹窗链路。</span></div>' +
      '<div style="display:flex;flex-direction:column;gap:10px">' +
        '<div class="field"><label>报警类型</label><select class="select" id="alType"><option>移动侦测</option><option>越界侦测</option><option>视频遮挡</option><option>硬盘告警</option></select></div>' +
        '<div class="field"><label>通道</label><select class="select" id="alCh">' + (CH.map(c => '<option value="' + escapeHtml(('CH' + padNumber(c.id) + ' ' + c.name)) + '">CH' + padNumber(c.id) + ' ' + escapeHtml(c.name) + '</option>').join('') || '<option value="CH01">CH01</option>') + '</select></div>' +
      '</div>',
      '<button class="btn btn-ghost" data-close>取消</button><button class="btn btn-primary" data-close id="alGo">写入并推送</button>');
    queryOne('#alGo').addEventListener('click', () => {
      apiClient.post('/api/alarms/', { type: queryOne('#alType').value, ch: queryOne('#alCh').value, conf: 90, snapshot: '' })
        .then(a => { showToast('测试报警 ' + a.id + ' 已写入并推送'); loadAlarms(); })
        .catch(apiFail);
    });
  }
});

/**
 * 日志中心
 * 操作日志查询与分页。
 * 说明：源文件按功能域拆分，构建脚本按文件名顺序合并为 app.js；
 * 模块之间通过同一全局作用域协作，不改变原有页面加载方式。
 */
/* ============ 日志中心 ============ */
PAGE_RENDER.logs = function (sec) {
  sec.innerHTML =
    '<div class="page-head"><div><h1>' + renderIcon('list') + '日志中心</h1>' +
    '<p>设备上下线、录像启停、导出、登录与报警记录统一入库，最多保留 180 天，支持按类型与关键字检索。</p></div>' +
    '<div class="head-actions"><button class="btn" data-logexp>' + renderIcon('download') + '导出日志 CSV</button></div></div>' +
    '<div class="pill-tabs" id="logTabs">' + ['全部', '设备', '录像', '导出', '报警', '登录', '配置'].map(t =>
      '<button data-logtype="' + t + '" class="' + (state.logsType === t ? 'on' : '') + '">' + t + '</button>').join('') + '</div>' +
    '<div class="card"><div class="card-head"><h3>' + renderIcon('list') + '操作与事件记录</h3>' +
      '<div class="right"><input class="input" id="logSearch" placeholder="搜索通道 / 内容" value="' + escapeHtml(state.logsQuery) + '" style="width:200px" aria-label="搜索日志"></div></div>' +
      '<div class="tbl-wrap"><table class="tbl"><thead><tr><th style="width:80px">时间</th><th style="width:70px">类型</th><th style="width:100px">对象</th><th>内容</th><th style="width:90px">操作人</th></tr></thead><tbody id="logBody"></tbody></table></div>' +
      '<div class="card-body tiny muted" id="logFoot" style="border-top:1px solid var(--line-soft)"></div></div>';
  loadLogs();
  queryOne('#logTabs').addEventListener('click', e => {
    const b = e.target.closest('[data-logtype]');
    if (!b) return;
    state.logsType = b.dataset.logtype;
    queryAll('#logTabs button').forEach(x => x.classList.toggle('on', x === b));
    loadLogs();
  });
  let timer = null;
  queryOne('#logSearch').addEventListener('input', e => {
    state.logsQuery = e.target.value.trim();
    clearTimeout(timer);
    timer = setTimeout(loadLogs, 280);
  });
};
function loadLogs() {
  const body = queryOne('#logBody');
  if (!body) return;
  const q = [];
  if (state.logsType !== '全部') q.push('type=' + encodeURIComponent(state.logsType));
  if (state.logsQuery) q.push('q=' + encodeURIComponent(state.logsQuery));
  return apiClient.get('/api/logs/' + (q.length ? '?' + q.join('&') : '')).then(r => {
    LOGS.length = 0;
    (r.logs || []).forEach(l => {
      const d = new Date(l.ts * 1000);
      LOGS.push({ id: l.id, t: padNumber(d.getMonth() + 1) + '-' + padNumber(d.getDate()) + ' ' + padNumber(d.getHours()) + ':' + padNumber(d.getMinutes()) + ':' + padNumber(d.getSeconds()), type: l.type, ch: l.ch, msg: l.msg, user: l.user, lvl: l.lvl });
    });
    const cls = { warn: 'warn', bad: 'bad', ok: 'mute' };
    body.innerHTML = LOGS.map(l =>
      '<tr><td class="num tiny">' + escapeHtml(l.t) + '</td><td><span class="chip ' + (cls[l.lvl] || 'mute') + '">' + escapeHtml(l.type) + '</span></td>' +
      '<td class="tiny">' + escapeHtml(l.ch) + '</td><td class="tiny">' + escapeHtml(l.msg) + '</td><td class="num tiny">' + escapeHtml(l.user) + '</td></tr>').join('')
      || '<tr><td colspan="5"><div class="empty">' + renderIcon('search') + '当前筛选条件下没有日志</div></td></tr>';
    const foot = queryOne('#logFoot');
    if (foot) foot.textContent = '显示 ' + LOGS.length + ' 条' + (r.total ? ' / 命中 ' + r.total + ' 条' : '') + ' · 最多返回最近 500 条';
  }).catch(apiFail);
}
document.addEventListener('click', e => {
  if (!e.target.closest('[data-logexp]')) return;
  if (!LOGS.length) { showToast('当前没有可导出的日志', 'warn'); return; }
  const esc = v => '"' + String(v == null ? '' : v).replace(/"/g, '""') + '"';
  const csv = '\ufeff' + ['时间,类型,对象,内容,操作人'].concat(
    LOGS.map(l => [l.t, l.type, l.ch, l.msg, l.user].map(esc).join(','))).join('\r\n');
  const a = document.createElement('a');
  a.href = URL.createObjectURL(new Blob([csv], { type: 'text/csv;charset=utf-8' }));
  a.download = 'nvr-logs-' + formatDateOnly(Date.now() / 1000) + '.csv';
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 2000);
  showToast('已导出 ' + LOGS.length + ' 条日志');
});

/**
 * 用户权限
 * 用户、角色与模块权限配置。
 * 说明：源文件按功能域拆分，构建脚本按文件名顺序合并为 app.js；
 * 模块之间通过同一全局作用域协作，不改变原有页面加载方式。
 */
/* ============ 用户权限 ============ */
PAGE_RENDER.users = function (sec) {
  sec.innerHTML =
    '<div class="page-head"><div><h1>' + renderIcon('users') + '用户与权限</h1>' +
    '<p>多账号 + 角色授权：管理员可配置全部功能，普通查看员默认仅可预览与回放，可按模块精细开关。</p></div>' +
    '<div class="head-actions"><button class="btn btn-primary" data-useradd>' + renderIcon('plus') + '新建账号</button></div></div>' +
    '<div class="split"><div>' +
      '<div class="card"><div class="card-head"><h3>' + renderIcon('users') + '账号列表</h3><div class="right"><span class="chip mute" id="userCount">—</span></div></div>' +
        '<div class="tbl-wrap"><table class="tbl"><thead><tr><th>账号</th><th>角色</th><th>最近活动</th><th>来源 IP</th><th>状态</th><th></th></tr></thead><tbody id="userBody"><tr><td colspan="6"><div class="empty">加载中…</div></td></tr></tbody></table></div></div>' +
      '<div class="card" style="margin-top:12px"><div class="card-head"><h3>' + renderIcon('shield') + '角色权限矩阵</h3>' +
        '<div class="right tiny muted">点击单元格切换授权，立即写入后端</div></div><div class="tbl-wrap"><table class="tbl matrix"><thead id="matrixHead"></thead><tbody id="matrixBody"></tbody></table></div></div>' +
    '</div>' +
    '<div class="card"><div class="card-head"><h3>' + renderIcon('lock') + '安全策略</h3></div><div class="card-body" style="display:flex;flex-direction:column;gap:10px">' +
      '<div class="srow"><span>登录失败 5 次锁定</span><b>已启用（后端 auth.max_fail）</b></div>' +
      '<div class="srow"><span>密码存储</span><b>bcrypt 哈希</b></div>' +
      '<div class="srow"><span>会话有效期</span><b>12 小时</b></div>' +
      '<div class="srow"><span>登录尝试限流</span><b>每 IP 12 次 / 分钟</b></div>' +
      '<button class="btn" data-chpwd>' + renderIcon('lock') + '修改我的密码</button>' +
      '<div class="note">' + renderIcon('shield') + '<span>账号数据存于 NAS 本地 SQLite，密码使用 bcrypt 加盐哈希，不向外网回传任何凭据。</span></div>' +
    '</div></div></div>';
  loadUsers();
};
function loadUsers() {
  return Promise.all([apiClient.get('/api/users/'), apiClient.get('/api/roles/')]).then(([users, roles]) => {
    USERS.length = 0;
    (users || []).forEach(u => USERS.push({
      name: u.name, role: u.role, active: u.active,
      last: u.last_login ? formatShortTimestamp(u.last_login) : '—', ip: u.last_ip || '—'
    }));
    state.roleList = (roles.roles || []).map(r => r.name);
    const map = {};
    (roles.roles || []).forEach(r => { map[r.name] = r.perms || []; });
    Object.keys(ROLE_PERMS).forEach(k => delete ROLE_PERMS[k]);
    Object.keys(map).forEach(k => { ROLE_PERMS[k] = map[k]; });
    state.matrix = JSON.parse(JSON.stringify(map));
    if (state.page === 'users') { renderUsersTable(); renderMatrix(); }
  }).catch(err => { if (state.page === 'users') handleAPIError(err); });
}
function renderUsersTable() {
  const body = queryOne('#userBody');
  if (!body) return;
  body.innerHTML = USERS.map(u => '<tr><td><b>' + escapeHtml(u.name) + '</b></td>' +
    '<td><span class="chip ' + (u.role === '管理员' ? 'warn' : 'mute') + '">' + escapeHtml(u.role) + '</span></td>' +
    '<td class="tiny">' + escapeHtml(u.last) + '</td><td class="num tiny">' + escapeHtml(u.ip) + '</td>' +
    '<td><span class="chip ' + (u.active ? 'ok' : 'mute') + '">' + (u.active ? '启用' : '停用') + '</span></td>' +
    '<td><div class="acts">' +
      '<button class="btn btn-sm" data-userreset="' + escapeHtml(u.name) + '">重置密码</button>' +
      (u.name === 'admin' ? '' : '<button class="btn btn-sm btn-ghost" data-usertoggle="' + escapeHtml(u.name) + '" data-active="' + (u.active ? '1' : '0') + '">' + (u.active ? '停用' : '启用') + '</button>' +
        '<button class="btn btn-sm btn-ghost" data-userdel="' + escapeHtml(u.name) + '">' + renderIcon('x') + '</button>') +
    '</div></td></tr>').join('');
  const c = queryOne('#userCount');
  if (c) c.textContent = USERS.length + ' 个账号';
}
function renderMatrix() {
  const head = queryOne('#matrixHead'), body = queryOne('#matrixBody');
  if (!head || !body) return;
  const roles = state.roleList || Object.keys(ROLE_PERMS);
  head.innerHTML = '<tr><th>功能模块</th>' + roles.map(r => '<th>' + escapeHtml(r) + '</th>').join('') + '</tr>';
  body.innerHTML = PERM_MODULES.map((m, mi) => '<tr><td>' + m + '</td>' + roles.map(r =>
    '<td><button class="perm ' + ((state.matrix[r] || [])[mi] ? 'on' : '') + '" data-role="' + escapeHtml(r) + '" data-mi="' + mi + '" aria-label="' + escapeHtml(r) + ' ' + m + '">' + renderIcon('check') + '</button></td>').join('') + '</tr>').join('');
}
document.addEventListener('click', e => {
  const p = e.target.closest('.perm');
  if (p) {
    const r = p.dataset.role, mi = Number(p.dataset.mi);
    if (r === '管理员') { showToast('管理员权限为内置全权限，不可修改', 'warn'); return; }
    const perms = (state.matrix[r] || []).slice();
    while (perms.length < PERM_MODULES.length) perms.push(0);
    perms[mi] = perms[mi] ? 0 : 1;
    p.disabled = true;
    apiClient.put('/api/roles/' + encodeURIComponent(r), { perms: perms.map(Number) }).then(role => {
      state.matrix[r] = role.perms || perms;
      Object.assign(ROLE_PERMS, { [r]: state.matrix[r] });
      p.classList.toggle('on', !!state.matrix[r][mi]);
      showToast('已更新「' + r + '」的「' + PERM_MODULES[mi] + '」权限');
    }).catch(apiFail).then(() => { p.disabled = false; });
    return;
  }
  const rs = e.target.closest('[data-userreset]');
  if (rs) {
    const name = rs.dataset.userreset;
    modal('重置密码 · ' + escapeHtml(name),
      '<div class="field"><label>新密码（至少 8 位，需包含字母与数字）</label><input class="input mono" id="newPwd" type="text" value=""></div>' +
      '<div class="note">' + renderIcon('shield') + '<span>保存后该账号的旧密码立即失效，已有会话仍然有效直到过期。</span></div>',
      '<button class="btn btn-ghost" data-close>取消</button><button class="btn btn-primary" data-close id="pwdGo">保存</button>');
    queryOne('#pwdGo').addEventListener('click', () => {
      const v = queryOne('#newPwd').value;
      if (v.length < 8) { showToast('密码至少 8 位', 'err'); return; }
      apiClient.put('/api/users/' + encodeURIComponent(name), { password: v }).then(() => { showToast('密码已重置'); loadUsers(); }).catch(apiFail);
    });
    return;
  }
  const tg = e.target.closest('[data-usertoggle]');
  if (tg) {
    const name = tg.dataset.usertoggle, active = tg.dataset.active === '1';
    apiClient.put('/api/users/' + encodeURIComponent(name), { active: !active }).then(() => { showToast('账号 ' + name + (active ? ' 已停用' : ' 已启用')); loadUsers(); }).catch(apiFail);
    return;
  }
  const del = e.target.closest('[data-userdel]');
  if (del) {
    const name = del.dataset.userdel;
    if (!confirm('确定删除账号 ' + name + '？')) return;
    apiClient.del('/api/users/' + encodeURIComponent(name)).then(() => { showToast('账号已删除'); loadUsers(); }).catch(apiFail);
    return;
  }
  if (e.target.closest('[data-useradd]')) {
    const roleOpts = (state.roleList || Object.keys(ROLE_PERMS)).map(r => '<option>' + escapeHtml(r) + '</option>').join('');
    modal('新建账号',
      '<div style="display:flex;flex-direction:column;gap:12px">' +
      '<div class="field"><label>账号名</label><input class="input" id="uName" value=""></div>' +
      '<div class="field"><label>初始密码（至少 8 位）</label><input class="input mono" id="uPwd" value=""></div>' +
      '<div class="field"><label>角色</label><select class="select" id="uRole">' + roleOpts + '</select></div></div>',
      '<button class="btn btn-ghost" data-close>取消</button><button class="btn btn-primary" data-close id="uGo">创建</button>');
    queryOne('#uGo').addEventListener('click', () => {
      const name = queryOne('#uName').value.trim(), pwd = queryOne('#uPwd').value;
      if (!name) { showToast('请填写账号名', 'err'); return; }
      if (pwd.length < 8) { showToast('密码至少 8 位', 'err'); return; }
      apiClient.post('/api/users/', { name: name, password: pwd, role: queryOne('#uRole').value, active: true })
        .then(() => { showToast('账号已创建'); loadUsers(); }).catch(apiFail);
    });
    return;
  }
  if (e.target.closest('[data-chpwd]')) {
    modal('修改我的密码',
      '<div style="display:flex;flex-direction:column;gap:10px">' +
      '<div class="field"><label>当前密码</label><input class="input mono" id="cpOld" type="password"></div>' +
      '<div class="field"><label>新密码</label><input class="input mono" id="cpNew" type="password"></div></div>',
      '<button class="btn btn-ghost" data-close>取消</button><button class="btn btn-primary" data-close id="cpGo">确认修改</button>');
    queryOne('#cpGo').addEventListener('click', () => {
      apiClient.post('/api/auth/password', { old: queryOne('#cpOld').value, new: queryOne('#cpNew').value })
        .then(() => showToast('密码已修改')).catch(apiFail);
    });
  }
});

/**
 * 网络配置
 * 端口、HTTPS、CORS、网关与中继配置。
 * 说明：源文件按功能域拆分，构建脚本按文件名顺序合并为 app.js；
 * 模块之间通过同一全局作用域协作，不改变原有页面加载方式。
 */
/* ============ 网络配置 ============ */
PAGE_RENDER.network = function (sec) {
  sec.innerHTML =
    '<div class="page-head"><div><h1>' + renderIcon('network') + '网络配置</h1>' +
    '<p>调整 Web 服务监听端口、跨域白名单与设备网关；配合路由器端口映射即可安全外网访问。</p></div>' +
    '<div class="head-actions"><button class="btn btn-primary" data-net-save>' + renderIcon('check') + '应用配置</button></div></div>' +
    '<div class="grid-2">' +
      '<div class="card"><div class="card-head"><h3>' + renderIcon('server') + '服务监听</h3></div><div class="card-body" style="display:flex;flex-direction:column;gap:12px">' +
        '<div class="grid-2" style="gap:10px"><div class="field"><label>HTTP 端口</label><input class="input mono" id="netPort" value="8088"></div>' +
        '<div class="field"><label>对外访问地址</label><input class="input mono" id="netDomain" value=""></div></div>' +
        '<div class="srow"><span>启用 HTTPS（证书在配置文件 tls_cert / tls_key 指定）</span><button class="switch" role="switch" aria-checked="false" id="netHttps" aria-label="HTTPS"></button></div>' +
        '<div class="field"><label>允许跨域来源（CORS）</label><textarea class="input mono" id="netCors" rows="3" style="resize:vertical" placeholder="每行一个来源"></textarea><span class="hint">每行一个来源；留空表示仅允许同源访问。</span></div>' +
      '</div></div>' +
      '<div class="card"><div class="card-head"><h3>' + renderIcon('wifi') + '设备网段与网关</h3></div><div class="card-body" style="display:flex;flex-direction:column;gap:12px">' +
        '<div class="field"><label>摄像机网关</label><input class="input mono" id="netGw" value=""></div>' +
        '<div class="srow"><span>当前监听地址</span><b class="mono tiny" id="netListen">' + escapeHtml(location.host) + '</b></div>' +
        '<div class="srow"><span>同时刻最大拉流路数</span><b>' + CH.length + ' 路已接入</b></div>' +
        '<div class="note">' + renderIcon('shield') + '<span>外网访问建议：路由器只映射 443/8443，启用 Fail2ban 与登录锁定；切勿直接暴露 RTSP 554 端口。</span></div>' +
      '</div></div>' +
    '</div>' +
    '<div class="card" style="margin-top:14px"><div class="card-head"><h3>' + renderIcon('globe') + '端口映射与访问地址</h3></div>' +
      '<div class="tbl-wrap"><table class="tbl"><thead><tr><th>用途</th><th>内网地址</th><th>协议</th><th>建议</th></tr></thead><tbody>' +
      ['Web 控制台|' + location.origin + '|HTTP|仅映射此端口，建议前置 HTTPS',
       'RTSP 拉流|rtsp://' + location.hostname + ':8554/ch01|RTSP|禁止外网映射，仅内网播放',
       'API / WebSocket|ws://' + location.host + '/ws/alarms|WS|随主端口一并代理'].map(r => {
        const [a, b, d, e] = r.split('|');
        return '<tr><td><b>' + a + '</b></td><td class="num tiny">' + escapeHtml(b) + '</td><td><span class="chip mute">' + d + '</span></td><td class="tiny">' + e + '</td></tr>';
      }).join('') + '</tbody></table></div></div>';
  loadNet();
};
function loadNet() {
  return apiClient.get('/api/net').then(nc => {
    state.net = nc;
    const p = queryOne('#netPort'); if (p) p.value = nc.port || 8088;
    const dm = queryOne('#netDomain'); if (dm) dm.value = nc.domain || '';
    const gw = queryOne('#netGw'); if (gw) gw.value = nc.gateway || '';
    const cs = queryOne('#netCors'); if (cs) cs.value = (nc.cors || []).join('\n');
    const hs = queryOne('#netHttps'); if (hs) hs.setAttribute('aria-checked', nc.https ? 'true' : 'false');
  }).catch(err => { if (state.page === 'network') handleAPIError(err); });
}
document.addEventListener('click', e => {
  const hs = e.target.closest('#netHttps');
  if (hs) { hs.setAttribute('aria-checked', hs.getAttribute('aria-checked') === 'true' ? 'false' : 'true'); return; }
  if (e.target.closest('[data-net-save]')) {
    const port = Number(queryOne('#netPort').value);
    if (!(port >= 1 && port <= 65535)) { showToast('端口范围 1–65535', 'err'); return; }
    const cors = queryOne('#netCors').value.split('\n').map(s => s.trim()).filter(Boolean);
    apiClient.put('/api/net', {
      port: port, https: queryOne('#netHttps').getAttribute('aria-checked') === 'true',
      domain: queryOne('#netDomain').value.trim(), gateway: queryOne('#netGw').value.trim(), cors: cors
    }).then(r => {
      state.net = r.net;
      showToast('网络配置已保存' + (r.restart_required ? '，重启服务后生效' : ''));
    }).catch(apiFail);
  }
});

/**
 * 系统设置
 * 系统信息、校时、重启与维护操作。
 * 说明：源文件按功能域拆分，构建脚本按文件名顺序合并为 app.js；
 * 模块之间通过同一全局作用域协作，不改变原有页面加载方式。
 */
/* ============ 系统设置 ============ */
PAGE_RENDER.system = function (sec) {
  sec.innerHTML =
    '<div class="page-head"><div><h1>' + renderIcon('settings') + '系统设置</h1>' +
    '<p>服务进程、开机自启、时间同步与版本信息；所有变更通过 Web 下发，无需登录 SSH。</p></div>' +
    '<div class="head-actions"><button class="btn btn-danger" data-sys-restart>' + renderIcon('refresh-cw') + '重启服务</button></div></div>' +
    '<div class="grid-3" style="margin-bottom:14px">' +
      '<div class="card kpi"><span class="k-label">' + renderIcon('activity') + '服务状态</span><span class="k-val" id="sysStatus">—</span><span class="k-sub" id="sysUptime">—</span></div>' +
      '<div class="card kpi"><span class="k-label">' + renderIcon('cpu') + '内存占用</span><span class="k-val" id="sysMem">—</span><span class="k-sub" id="sysMemSub">—</span></div>' +
      '<div class="card kpi"><span class="k-label">' + renderIcon('server') + 'CPU 负载</span><span class="k-val" id="sysCPU">—</span><span class="k-sub" id="sysCPUSub">—</span></div>' +
    '</div>' +
    '<div class="grid-2">' +
      '<div class="card"><div class="card-head"><h3>' + renderIcon('power') + '服务与自启</h3></div><div class="card-body" style="display:flex;flex-direction:column;gap:10px">' +
        '<div class="srow"><span>NAS 开机自启</span><b id="sysAuto">—</b></div>' +
        '<div class="srow"><span>主进程</span><b id="sysHost">—</b></div>' +
        '<div class="srow"><span>Go 运行时</span><b id="sysGo">—</b></div>' +
        '<div class="srow"><span>协程数</span><b id="sysGor">—</b></div>' +
        '<div class="srow"><span>数据库体积</span><b id="sysDB">—</b></div>' +
        '<div class="srow"><span>当前版本</span><b id="sysVer">—</b></div>' +
      '</div></div>' +
      '<div class="card"><div class="card-head"><h3>' + renderIcon('clock') + '时间同步</h3></div><div class="card-body" style="display:flex;flex-direction:column;gap:10px">' +
        '<div class="field"><label>NTP 服务器</label><input class="input mono" id="sysNtp" value="ntp.aliyun.com"></div>' +
        '<div class="srow"><span>上次保存时间</span><b id="sysSync">—</b></div>' +
        '<div class="srow"><span>系统时间</span><b id="sysNow">—</b></div>' +
        '<button class="btn" data-ntp>' + renderIcon('refresh-cw') + '保存并同步</button>' +
        '<div class="note warn">' + renderIcon('clock') + '<span>录像时间戳取自 NAS 系统时钟，请确保 NTP 可用，否则回放时间轴会漂移。后端只保存 NTP 配置，实际校时由系统 ntpd/chronyd 完成。</span></div>' +
      '</div></div>' +
    '</div>' +
    '<div class="card" style="margin-top:14px"><div class="card-head"><h3>' + renderIcon('info') + '版本与组件</h3></div>' +
      '<div class="tbl-wrap"><table class="tbl"><thead><tr><th>组件</th><th>版本 / 状态</th><th>用途</th><th>状态</th></tr></thead><tbody id="sysComp"><tr><td colspan="4"><div class="empty">加载中…</div></td></tr></tbody></table></div></div>';
  loadSystem();
};
function loadSystem() {
  return Promise.all([
    apiClient.get('/api/sys/info'), apiClient.get('/api/health'), apiClient.get('/api/sys/settings'), apiClient.get('/api/storage/')
  ]).then(([si, h, st, storage]) => {
    state.sys = st || {};
    const up = h.uptime || 0, days = Math.floor(up / 86400), hours = Math.floor((up % 86400) / 3600);
    const setHTML = (id, v) => { const el = queryOne('#' + id); if (el) el.innerHTML = v; };
    setHTML('sysStatus', h.status === 'ok' ? '<span style="color:var(--ok)">运行中</span>' : '<span style="color:#1D4ED8">降级</span>');
    setHTML('sysUptime', '已连续运行 ' + (days ? days + ' 天 ' + hours + ' 小时' : hours + ' 小时'));
    setHTML('sysMem', (si.mem_used / 1073741824).toFixed(2) + '<small>GB / ' + (si.mem_total / 1073741824).toFixed(0) + ' GB</small>');
    setHTML('sysMemSub', '占用 ' + (si.mem_percent || 0).toFixed(1) + '%');
    setHTML('sysCPU', (si.cpu_percent || 0).toFixed(0) + '<small>%</small>');
    setHTML('sysCPUSub', (si.cpu_cores || 0) + ' 核 · ' + (h.components && h.components.recording || 0) + ' 路录像中');
    setHTML('sysAuto', st && st.autostart ? '已启用' : '未启用');
    setHTML('sysHost', escapeHtml(si.hostname || '—') + ' <span class="muted tiny">' + escapeHtml(si.platform || '') + '</span>');
    setHTML('sysGo', escapeHtml(si.go_version || '—'));
    setHTML('sysGor', (si.goroutines || 0) + ' 个');
    setHTML('sysDB', formatGigabytes((si.db_size || 0) / 1073741824));
    setHTML('sysVer', 'v' + escapeHtml(si.version || '—'));
    setHTML('sysSync', st && st.last_sync ? formatFullTimestamp(st.last_sync) : '—');
    setHTML('sysNow', new Date().toLocaleString('zh-CN'));
    const ntp = queryOne('#sysNtp'); if (ntp) ntp.value = (st && st.ntp) || 'ntp.aliyun.com';
    const c = h.components || {};
    const rows = [
      ['nvr-server', 'v' + (si.version || ''), 'Web 控制台 + REST/WebSocket 服务', true],
      ['SQLite', (storage.record_root ? (storage.record_root.segments || 0) + ' 个分片' : ''), '通道、任务、日志、录像索引', !!c.database],
      ['MediaMTX', 'webrtc 预览中继', '实时预览与 WHEP 转发', !!c.mediamtx],
      ['ffmpeg', '导出转码与截图抽帧', '导出任务与报警截图', !!c.ffmpeg]
    ];
    const body = queryOne('#sysComp');
    if (body) body.innerHTML = rows.map(r => '<tr><td><b>' + r[0] + '</b></td><td class="num tiny">' + escapeHtml(r[1]) + '</td><td class="tiny">' + r[2] + '</td>' +
      '<td><span class="chip ' + (r[3] ? 'ok' : 'bad') + '">' + (r[3] ? '正常' : '不可用') + '</span></td></tr>').join('');
  }).catch(err => { if (state.page === 'system') handleAPIError(err); });
}
document.addEventListener('click', e => {
  if (e.target.closest('[data-sys-restart]')) {
    modal('确认重启服务',
      '<div class="note warn">' + renderIcon('alert-triangle') + '<span>重启将中断所有预览与录像约 10 秒；进程退出后需要外部守护（systemd / 计划任务 / run.ps1）把它拉起来。</span></div>',
      '<button class="btn btn-ghost" data-close>取消</button><button class="btn btn-danger" data-close id="doRestart">立即重启</button>');
    queryOne('#doRestart').addEventListener('click', () => {
      apiClient.post('/api/sys/restart').then(() => {
        showToast('服务重启中，等待恢复…', 'warn');
        let tries = 0;
        const timer = setInterval(() => {
          tries++;
          fetch('/api/health', { cache: 'no-store' }).then(r => {
            if (r.ok) {
              clearInterval(timer);
              showToast('服务已恢复');
              loadSystem();
            }
          }).catch(() => { });
          if (tries > 30) clearInterval(timer);
        }, 1000);
      }).catch(apiFail);
    });
    return;
  }
  if (e.target.closest('[data-ntp]')) {
    const ntp = queryOne('#sysNtp').value.trim();
    apiClient.put('/api/sys/settings', { autostart: true, ntp: ntp, last_sync: 0 })
      .then(() => { showToast('NTP 配置已保存为 ' + ntp); loadSystem(); }).catch(apiFail);
  }
});

/**
 * 启动入口
 * 登录态检查、首屏渲染、事件绑定与全局定时器。
 * 说明：源文件按功能域拆分，构建脚本按文件名顺序合并为 app.js；
 * 模块之间通过同一全局作用域协作，不改变原有页面加载方式。
 */
/* ============ 启动 ============ */
function tickClock() {
  const d = new Date();
  const t = padNumber(d.getHours()) + ':' + padNumber(d.getMinutes()) + ':' + padNumber(d.getSeconds());
  const c = queryOne('#clockTime');
  if (c) c.textContent = t;
  const dd = queryOne('#clockDate');
  if (dd) dd.textContent = formatDateOnly(d.getTime() / 1000) + ' 周' + '日一二三四五六'[d.getDay()];
  queryAll('[data-clock]').forEach(el => { el.textContent = t; });
}
function connectWS() {
  if (connectWS.done) return;
  connectWS.done = true;
  const proto = location.protocol === 'https:' ? 'wss' : 'ws';
  const open = (topic, onMsg) => {
    let ws;
    const dial = () => {
      try { ws = new WebSocket(proto + '://' + location.host + '/ws/' + topic); }
      catch (e) { setTimeout(dial, 5000); return; }
      ws.onmessage = onMsg;
      ws.onclose = () => setTimeout(dial, 5000);
    };
    dial();
  };
  open('alarms', ev => {
    let m = null;
    try { m = JSON.parse(ev.data); } catch (e) { return; }
    if ((m.type === 'new' || m.type === 'event') && m.alarm) {
      const lvl = m.alarm.level || (/移动/.test(m.alarm.type || '') ? 'warning' : 'alarm');
      showToast((lvl === 'warning' ? '警告：' : '报警：') + (m.alarm.type || '移动侦测') + ' · ' + m.alarm.ch + (m.recording ? '（已开始事件录像）' : ''), 'warn');
      loadAlarms();
      if (state.page === 'playback') { loadEventStatus(); pbSyncSegments(); }
    }
    else if (m.type === 'ack' || m.type === 'ack_all') loadAlarms();
  });
  let pending = null;
  open('tasks', () => {
    clearTimeout(pending);
    pending = setTimeout(() => loadExports(), 400);
  });
}
function bindSession() {
  const u = queryOne('.user');
  if (!u) return;
  u.style.cursor = 'pointer';
  u.addEventListener('click', () => {
    modal('账号',
      '<div style="display:flex;flex-direction:column;gap:10px">' +
      '<div class="srow"><span>账号</span><b id="accName">—</b></div>' +
      '<div class="srow"><span>角色</span><b id="accRole">—</b></div>' +
      '<div class="srow"><span>会话</span><b>浏览器 Cookie · 12 小时</b></div></div>',
      '<button class="btn btn-ghost" data-close>关闭</button><button class="btn" id="accPwd">修改密码</button><button class="btn btn-danger" id="accLogout">退出登录</button>');
    apiClient.get('/api/auth/me').then(me => {
      queryOne('#accName').textContent = me.user ? me.user.name : '—';
      queryOne('#accRole').textContent = me.user ? me.user.role : '—';
    }).catch(() => { });
    queryOne('#accLogout').addEventListener('click', () => {
      apiClient.post('/api/auth/logout').then(() => { location.href = '/'; }).catch(() => { location.href = '/'; });
    });
    queryOne('#accPwd').addEventListener('click', () => {
      modal('修改密码',
        '<div style="display:flex;flex-direction:column;gap:10px">' +
        '<div class="field"><label>当前密码</label><input class="input mono" id="accOld" type="password"></div>' +
        '<div class="field"><label>新密码</label><input class="input mono" id="accNew" type="password"></div></div>',
        '<button class="btn btn-ghost" data-close>取消</button><button class="btn btn-primary" data-close id="accGo">确认修改</button>');
      queryOne('#accGo').addEventListener('click', () => {
        apiClient.post('/api/auth/password', { old: queryOne('#accOld').value, new: queryOne('#accNew').value })
          .then(() => showToast('密码已修改')).catch(apiFail);
      });
    });
  });
}
function applyPerms() {
  return apiClient.get('/api/auth/me').then(me => {
    const perms = (me.role && me.role.perms) || [];
    const need = { preview: 0, playback: 1, export: 2, devices: 3, storage: 4, users: 5, network: 6, system: 6 };
    queryAll('.nav').forEach(b => {
      const idx = need[b.dataset.page];
      if (idx !== undefined) b.style.display = perms[idx] ? '' : 'none';
    });
    if (me.user) {
      const n = queryOne('#userName'), r = queryOne('#userRole'), a = queryOne('#userAvatar');
      if (n) n.textContent = me.user.name;
      if (r) r.textContent = me.user.role;
      if (a) a.textContent = me.user.name.slice(0, 2).toUpperCase();
    }
  }).catch(() => { });
}
function init() {
  state.pb.date = state.pb.date || formatDateOnly(Date.now() / 1000);
  renderGrid();
  renderChanList();
  renderPtz();
  bindDrag();
  bindSession();
  tickClock();
  setInterval(tickClock, 1000);
  if (!whepWatchTimer) whepWatchTimer = setInterval(whepWatchdog, 2500);
  document.addEventListener('visibilitychange', () => {
    whepEpoch++;
    if (document.hidden) {
      closeAllWhep(true);
    } else if (state.page === 'preview') {
      attachVisibleStreams();
    }
  });
  window.addEventListener('pagehide', () => closeAllWhep(true));
  queryAll('.page').forEach(p => { if (p.id === 'pg-preview') p.dataset.ready = '1'; });
  go('preview');
  apiClient.get('/api/health').then(h => {
    state.mediaOK = !!(h.components && h.components.mediamtx);
    if (state.page === 'preview') attachVisibleStreams();
  }).catch(() => { state.mediaOK = false; setStreamNote('无法连接后端服务'); });
  // 启动时预取一次存储状态，回放页侧栏要显示录像目录
  apiClient.get('/api/storage/').then(d => { state.stCache = d; }).catch(() => {});
  loadDevices().catch(apiFail);
  loadExports();
  loadAlarms();
  loadUsers();
  applyPerms();
  connectWS();
}
document.addEventListener('DOMContentLoaded', init);
