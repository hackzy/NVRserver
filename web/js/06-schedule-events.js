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
      draft.pre_sec = preInp ? Math.max(0, Math.min(15, Number(preInp.value) || 0)) : 0;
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
