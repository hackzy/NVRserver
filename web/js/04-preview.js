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
