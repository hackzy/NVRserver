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
