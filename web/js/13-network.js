/**
 * 网络配置
 * 端口、HTTPS、CORS、网关与中继配置。
 * 说明：源文件按功能域拆分，构建脚本按文件名顺序合并为 app.js；
 * 模块之间通过同一全局作用域协作，不改变原有页面加载方式。
 */
/* ============ 网络配置 ============ */
PAGE_RENDER.network = function (sec) {
  sec.innerHTML =
    '<div class="page-head"><div><h1>' + renderIcon('network') + '网络配置</h1>' +
    '<p>调整 Web 服务监听端口、跨域白名单与设备网关；配合路由器端口映射即可安全外网访问。</p></div>' +
    '<div class="head-actions"><button class="btn btn-primary" data-net-save>' + renderIcon('check') + '应用配置</button></div></div>' +
    '<div class="grid-2">' +
      '<div class="card"><div class="card-head"><h3>' + renderIcon('server') + '服务监听</h3></div><div class="card-body" style="display:flex;flex-direction:column;gap:12px">' +
        '<div class="grid-2" style="gap:10px"><div class="field"><label>HTTP 端口</label><input class="input mono" id="netPort" value="8088"></div>' +
        '<div class="field"><label>对外访问地址</label><input class="input mono" id="netDomain" value=""></div></div>' +
        '<div class="srow"><span>启用 HTTPS（证书在配置文件 tls_cert / tls_key 指定）</span><button class="switch" role="switch" aria-checked="false" id="netHttps" aria-label="HTTPS"></button></div>' +
        '<div class="field"><label>允许跨域来源（CORS）</label><textarea class="input mono" id="netCors" rows="3" style="resize:vertical" placeholder="每行一个来源"></textarea><span class="hint">每行一个来源；留空表示仅允许同源访问。</span></div>' +
      '</div></div>' +
      '<div class="card"><div class="card-head"><h3>' + renderIcon('wifi') + '设备网段与网关</h3></div><div class="card-body" style="display:flex;flex-direction:column;gap:12px">' +
        '<div class="field"><label>摄像机网关</label><input class="input mono" id="netGw" value=""></div>' +
        '<div class="srow"><span>当前监听地址</span><b class="mono tiny" id="netListen">' + escapeHtml(location.host) + '</b></div>' +
        '<div class="srow"><span>同时刻最大拉流路数</span><b>' + CH.length + ' 路已接入</b></div>' +
        '<div class="note">' + renderIcon('shield') + '<span>外网访问建议：路由器只映射 443/8443，启用 Fail2ban 与登录锁定；切勿直接暴露 RTSP 554 端口。</span></div>' +
      '</div></div>' +
    '</div>' +
    '<div class="card" style="margin-top:14px"><div class="card-head"><h3>' + renderIcon('globe') + '端口映射与访问地址</h3></div>' +
      '<div class="tbl-wrap"><table class="tbl"><thead><tr><th>用途</th><th>内网地址</th><th>协议</th><th>建议</th></tr></thead><tbody>' +
      ['Web 控制台|' + location.origin + '|HTTP|仅映射此端口，建议前置 HTTPS',
       'RTSP 拉流|rtsp://' + location.hostname + ':8554/ch01|RTSP|禁止外网映射，仅内网播放',
       'API / WebSocket|ws://' + location.host + '/ws/alarms|WS|随主端口一并代理'].map(r => {
        const [a, b, d, e] = r.split('|');
        return '<tr><td><b>' + a + '</b></td><td class="num tiny">' + escapeHtml(b) + '</td><td><span class="chip mute">' + d + '</span></td><td class="tiny">' + e + '</td></tr>';
      }).join('') + '</tbody></table></div></div>';
  loadNet();
};
function loadNet() {
  return apiClient.get('/api/net').then(nc => {
    state.net = nc;
    const p = queryOne('#netPort'); if (p) p.value = nc.port || 8088;
    const dm = queryOne('#netDomain'); if (dm) dm.value = nc.domain || '';
    const gw = queryOne('#netGw'); if (gw) gw.value = nc.gateway || '';
    const cs = queryOne('#netCors'); if (cs) cs.value = (nc.cors || []).join('\n');
    const hs = queryOne('#netHttps'); if (hs) hs.setAttribute('aria-checked', nc.https ? 'true' : 'false');
  }).catch(err => { if (state.page === 'network') handleAPIError(err); });
}
document.addEventListener('click', e => {
  const hs = e.target.closest('#netHttps');
  if (hs) { hs.setAttribute('aria-checked', hs.getAttribute('aria-checked') === 'true' ? 'false' : 'true'); return; }
  if (e.target.closest('[data-net-save]')) {
    const port = Number(queryOne('#netPort').value);
    if (!(port >= 1 && port <= 65535)) { showToast('端口范围 1–65535', 'err'); return; }
    const cors = queryOne('#netCors').value.split('\n').map(s => s.trim()).filter(Boolean);
    apiClient.put('/api/net', {
      port: port, https: queryOne('#netHttps').getAttribute('aria-checked') === 'true',
      domain: queryOne('#netDomain').value.trim(), gateway: queryOne('#netGw').value.trim(), cors: cors
    }).then(r => {
      state.net = r.net;
      showToast('网络配置已保存' + (r.restart_required ? '，重启服务后生效' : ''));
    }).catch(apiFail);
  }
});
