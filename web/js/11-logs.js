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
