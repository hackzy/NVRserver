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
