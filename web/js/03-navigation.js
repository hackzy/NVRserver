/**
 * 页面导航
 * 左侧导航切换与顶部标题、面包屑同步。
 * 说明：源文件按功能域拆分，构建脚本按文件名顺序合并为 app.js；
 * 模块之间通过同一全局作用域协作，不改变原有页面加载方式。
 */
/* ============ 页面导航 ============ */
const PAGE_RENDER = {};
function go(page) {
  const prev = state.page;
  if (prev === 'preview' && page !== 'preview') {
    closeAllWhep(true);
    setStreamNote('预览已暂停');
  }
  state.page = page;
  queryAll('.nav').forEach(b => b.classList.toggle('active', b.dataset.page === page));
  queryAll('.page').forEach(p => p.classList.toggle('active', p.id === 'pg-' + page));
  const sec = queryOne('#pg-' + page);
  if (sec && PAGE_RENDER[page] && !sec.dataset.ready) {
    PAGE_RENDER[page](sec);
    sec.dataset.ready = '1';
  }
  queryOne('.main').scrollTop = 0;
  if (page === 'preview' && prev !== 'preview') attachVisibleStreams();
}
document.addEventListener('click', e => {
  const nav = e.target.closest('.nav');
  if (nav) go(nav.dataset.page);
});
