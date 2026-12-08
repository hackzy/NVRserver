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
