/**
 * 用户权限
 * 用户、角色与模块权限配置。
 * 说明：源文件按功能域拆分，构建脚本按文件名顺序合并为 app.js；
 * 模块之间通过同一全局作用域协作，不改变原有页面加载方式。
 */
/* ============ 用户权限 ============ */
PAGE_RENDER.users = function (sec) {
  sec.innerHTML =
    '<div class="page-head"><div><h1>' + renderIcon('users') + '用户与权限</h1>' +
    '<p>多账号 + 角色授权：管理员可配置全部功能，普通查看员默认仅可预览与回放，可按模块精细开关。</p></div>' +
    '<div class="head-actions"><button class="btn btn-primary" data-useradd>' + renderIcon('plus') + '新建账号</button></div></div>' +
    '<div class="split"><div>' +
      '<div class="card"><div class="card-head"><h3>' + renderIcon('users') + '账号列表</h3><div class="right"><span class="chip mute" id="userCount">—</span></div></div>' +
        '<div class="tbl-wrap"><table class="tbl"><thead><tr><th>账号</th><th>角色</th><th>最近活动</th><th>来源 IP</th><th>状态</th><th></th></tr></thead><tbody id="userBody"><tr><td colspan="6"><div class="empty">加载中…</div></td></tr></tbody></table></div></div>' +
      '<div class="card" style="margin-top:12px"><div class="card-head"><h3>' + renderIcon('shield') + '角色权限矩阵</h3>' +
        '<div class="right tiny muted">点击单元格切换授权，立即写入后端</div></div><div class="tbl-wrap"><table class="tbl matrix"><thead id="matrixHead"></thead><tbody id="matrixBody"></tbody></table></div></div>' +
    '</div>' +
    '<div class="card"><div class="card-head"><h3>' + renderIcon('lock') + '安全策略</h3></div><div class="card-body" style="display:flex;flex-direction:column;gap:10px">' +
      '<div class="srow"><span>登录失败 5 次锁定</span><b>已启用（后端 auth.max_fail）</b></div>' +
      '<div class="srow"><span>密码存储</span><b>bcrypt 哈希</b></div>' +
      '<div class="srow"><span>会话有效期</span><b>12 小时</b></div>' +
      '<div class="srow"><span>登录尝试限流</span><b>每 IP 12 次 / 分钟</b></div>' +
      '<button class="btn" data-chpwd>' + renderIcon('lock') + '修改我的密码</button>' +
      '<div class="note">' + renderIcon('shield') + '<span>账号数据存于 NAS 本地 SQLite，密码使用 bcrypt 加盐哈希，不向外网回传任何凭据。</span></div>' +
    '</div></div></div>';
  loadUsers();
};
function loadUsers() {
  return Promise.all([apiClient.get('/api/users/'), apiClient.get('/api/roles/')]).then(([users, roles]) => {
    USERS.length = 0;
    (users || []).forEach(u => USERS.push({
      name: u.name, role: u.role, active: u.active,
      last: u.last_login ? formatShortTimestamp(u.last_login) : '—', ip: u.last_ip || '—'
    }));
    state.roleList = (roles.roles || []).map(r => r.name);
    const map = {};
    (roles.roles || []).forEach(r => { map[r.name] = r.perms || []; });
    Object.keys(ROLE_PERMS).forEach(k => delete ROLE_PERMS[k]);
    Object.keys(map).forEach(k => { ROLE_PERMS[k] = map[k]; });
    state.matrix = JSON.parse(JSON.stringify(map));
    if (state.page === 'users') { renderUsersTable(); renderMatrix(); }
  }).catch(err => { if (state.page === 'users') handleAPIError(err); });
}
function renderUsersTable() {
  const body = queryOne('#userBody');
  if (!body) return;
  body.innerHTML = USERS.map(u => '<tr><td><b>' + escapeHtml(u.name) + '</b></td>' +
    '<td><span class="chip ' + (u.role === '管理员' ? 'warn' : 'mute') + '">' + escapeHtml(u.role) + '</span></td>' +
    '<td class="tiny">' + escapeHtml(u.last) + '</td><td class="num tiny">' + escapeHtml(u.ip) + '</td>' +
    '<td><span class="chip ' + (u.active ? 'ok' : 'mute') + '">' + (u.active ? '启用' : '停用') + '</span></td>' +
    '<td><div class="acts">' +
      '<button class="btn btn-sm" data-userreset="' + escapeHtml(u.name) + '">重置密码</button>' +
      (u.name === 'admin' ? '' : '<button class="btn btn-sm btn-ghost" data-usertoggle="' + escapeHtml(u.name) + '" data-active="' + (u.active ? '1' : '0') + '">' + (u.active ? '停用' : '启用') + '</button>' +
        '<button class="btn btn-sm btn-ghost" data-userdel="' + escapeHtml(u.name) + '">' + renderIcon('x') + '</button>') +
    '</div></td></tr>').join('');
  const c = queryOne('#userCount');
  if (c) c.textContent = USERS.length + ' 个账号';
}
function renderMatrix() {
  const head = queryOne('#matrixHead'), body = queryOne('#matrixBody');
  if (!head || !body) return;
  const roles = state.roleList || Object.keys(ROLE_PERMS);
  head.innerHTML = '<tr><th>功能模块</th>' + roles.map(r => '<th>' + escapeHtml(r) + '</th>').join('') + '</tr>';
  body.innerHTML = PERM_MODULES.map((m, mi) => '<tr><td>' + m + '</td>' + roles.map(r =>
    '<td><button class="perm ' + ((state.matrix[r] || [])[mi] ? 'on' : '') + '" data-role="' + escapeHtml(r) + '" data-mi="' + mi + '" aria-label="' + escapeHtml(r) + ' ' + m + '">' + renderIcon('check') + '</button></td>').join('') + '</tr>').join('');
}
document.addEventListener('click', e => {
  const p = e.target.closest('.perm');
  if (p) {
    const r = p.dataset.role, mi = Number(p.dataset.mi);
    if (r === '管理员') { showToast('管理员权限为内置全权限，不可修改', 'warn'); return; }
    const perms = (state.matrix[r] || []).slice();
    while (perms.length < PERM_MODULES.length) perms.push(0);
    perms[mi] = perms[mi] ? 0 : 1;
    p.disabled = true;
    apiClient.put('/api/roles/' + encodeURIComponent(r), { perms: perms.map(Number) }).then(role => {
      state.matrix[r] = role.perms || perms;
      Object.assign(ROLE_PERMS, { [r]: state.matrix[r] });
      p.classList.toggle('on', !!state.matrix[r][mi]);
      showToast('已更新「' + r + '」的「' + PERM_MODULES[mi] + '」权限');
    }).catch(apiFail).then(() => { p.disabled = false; });
    return;
  }
  const rs = e.target.closest('[data-userreset]');
  if (rs) {
    const name = rs.dataset.userreset;
    modal('重置密码 · ' + escapeHtml(name),
      '<div class="field"><label>新密码（至少 8 位，需包含字母与数字）</label><input class="input mono" id="newPwd" type="text" value=""></div>' +
      '<div class="note">' + renderIcon('shield') + '<span>保存后该账号的旧密码立即失效，已有会话仍然有效直到过期。</span></div>',
      '<button class="btn btn-ghost" data-close>取消</button><button class="btn btn-primary" data-close id="pwdGo">保存</button>');
    queryOne('#pwdGo').addEventListener('click', () => {
      const v = queryOne('#newPwd').value;
      if (v.length < 8) { showToast('密码至少 8 位', 'err'); return; }
      apiClient.put('/api/users/' + encodeURIComponent(name), { password: v }).then(() => { showToast('密码已重置'); loadUsers(); }).catch(apiFail);
    });
    return;
  }
  const tg = e.target.closest('[data-usertoggle]');
  if (tg) {
    const name = tg.dataset.usertoggle, active = tg.dataset.active === '1';
    apiClient.put('/api/users/' + encodeURIComponent(name), { active: !active }).then(() => { showToast('账号 ' + name + (active ? ' 已停用' : ' 已启用')); loadUsers(); }).catch(apiFail);
    return;
  }
  const del = e.target.closest('[data-userdel]');
  if (del) {
    const name = del.dataset.userdel;
    if (!confirm('确定删除账号 ' + name + '？')) return;
    apiClient.del('/api/users/' + encodeURIComponent(name)).then(() => { showToast('账号已删除'); loadUsers(); }).catch(apiFail);
    return;
  }
  if (e.target.closest('[data-useradd]')) {
    const roleOpts = (state.roleList || Object.keys(ROLE_PERMS)).map(r => '<option>' + escapeHtml(r) + '</option>').join('');
    modal('新建账号',
      '<div style="display:flex;flex-direction:column;gap:12px">' +
      '<div class="field"><label>账号名</label><input class="input" id="uName" value=""></div>' +
      '<div class="field"><label>初始密码（至少 8 位）</label><input class="input mono" id="uPwd" value=""></div>' +
      '<div class="field"><label>角色</label><select class="select" id="uRole">' + roleOpts + '</select></div></div>',
      '<button class="btn btn-ghost" data-close>取消</button><button class="btn btn-primary" data-close id="uGo">创建</button>');
    queryOne('#uGo').addEventListener('click', () => {
      const name = queryOne('#uName').value.trim(), pwd = queryOne('#uPwd').value;
      if (!name) { showToast('请填写账号名', 'err'); return; }
      if (pwd.length < 8) { showToast('密码至少 8 位', 'err'); return; }
      apiClient.post('/api/users/', { name: name, password: pwd, role: queryOne('#uRole').value, active: true })
        .then(() => { showToast('账号已创建'); loadUsers(); }).catch(apiFail);
    });
    return;
  }
  if (e.target.closest('[data-chpwd]')) {
    modal('修改我的密码',
      '<div style="display:flex;flex-direction:column;gap:10px">' +
      '<div class="field"><label>当前密码</label><input class="input mono" id="cpOld" type="password"></div>' +
      '<div class="field"><label>新密码</label><input class="input mono" id="cpNew" type="password"></div></div>',
      '<button class="btn btn-ghost" data-close>取消</button><button class="btn btn-primary" data-close id="cpGo">确认修改</button>');
    queryOne('#cpGo').addEventListener('click', () => {
      apiClient.post('/api/auth/password', { old: queryOne('#cpOld').value, new: queryOne('#cpNew').value })
        .then(() => showToast('密码已修改')).catch(apiFail);
    });
  }
});
