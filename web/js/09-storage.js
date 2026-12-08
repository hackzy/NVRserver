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
