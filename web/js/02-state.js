/**
 * 全局状态
 * 保存当前页面、通道槽位、回放与预览的运行时状态。
 * 说明：源文件按功能域拆分，构建脚本按文件名顺序合并为 app.js；
 * 模块之间通过同一全局作用域协作，不改变原有页面加载方式。
 */
/* ============ 全局状态 ============ */
const state = {
  page: 'preview',
  mediaOK: null,
  layout: 4,
  stream: 'main',
  slots: [1, 2, 3, 4],
  selected: 1,
  pb: { ch: 1, date: formatDateOnly(Date.now() / 1000), t: 750, playing: false, speed: 1, quality: '540', filter: 'all', segs: [], loaded: false },
  exports: [],
  exportSeq: 2044,
  logsType: '全部',
  logsQuery: '',
  alarmAck: {},
  matrix: JSON.parse(JSON.stringify(ROLE_PERMS)),
  net: { port: 8088, https: false, origin: '', gateway: '', relay: '—' },
  sys: { autostart: true, ntp: 'ntp.aliyun.com', lastSync: '—' }
};
