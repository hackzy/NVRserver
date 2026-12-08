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
