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
