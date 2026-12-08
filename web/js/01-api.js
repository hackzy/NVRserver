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
