/* NVR 控制台示例数据 —— 全部为演示用模拟数据，接入真实后端后由接口返回 */
const CH = [
  { id: 1,  name: '大门口',     brand: '海康威视', model: 'DS-2CD3T47EWD', ip: '192.168.1.64', proto: 'ONVIF', res: '2688×1520', fps: 25, kbps: 4096, status: 'rec',   ptz: true,  audio: true,  h: 198 },
  { id: 2,  name: '停车场入口', brand: '大华',     model: 'IPC-HFW3441T', ip: '192.168.1.65', proto: 'RTSP',  res: '2560×1440', fps: 25, kbps: 3072, status: 'online', ptz: true,  audio: false, h: 214 },
  { id: 3,  name: '一号仓库',   brand: '宇视',     model: 'IPC2124SR3',   ip: '192.168.1.72', proto: 'ONVIF', res: '1920×1080', fps: 25, kbps: 2048, status: 'rec',   ptz: false, audio: true,  h: 168 },
  { id: 4,  name: '收银区',     brand: 'TP-LINK',  model: 'TL-IPC544',    ip: '192.168.1.83', proto: 'ONVIF', res: '1920×1080', fps: 20, kbps: 1536, status: 'online', ptz: false, audio: true,  h: 24 },
  { id: 5,  name: '后门通道',   brand: '海康威视', model: 'DS-2CD1023',   ip: '192.168.1.66', proto: 'RTSP',  res: '1920×1080', fps: 0,  kbps: 0,    status: 'offline', ptz: false, audio: false, h: 210 },
  { id: 6,  name: '二楼走廊',   brand: '大华',     model: 'IPC-HDW2431',  ip: '192.168.1.67', proto: 'ONVIF', res: '2560×1440', fps: 25, kbps: 2560, status: 'online', ptz: false, audio: false, h: 186 },
  { id: 7,  name: '装卸区',     brand: '宇视',     model: 'IPC2324S',     ip: '192.168.1.73', proto: 'RTSP',  res: '1920×1080', fps: 25, kbps: 2048, status: 'rec',   ptz: true,  audio: true,  h: 142 },
  { id: 8,  name: '前台',       brand: '海康威视', model: 'DS-2CD2T27',   ip: '192.168.1.68', proto: 'ONVIF', res: '1920×1080', fps: 25, kbps: 1792, status: 'online', ptz: false, audio: true,  h: 262 }
];

const DISCOVERED = [
  { ip: '192.168.1.91', brand: '海康威视', model: 'DS-2CD2347G2', proto: 'ONVIF', mac: '44:19:b6:2a:7c:0e' },
  { ip: '192.168.1.94', brand: '大华',     model: 'IPC-HFW2439M', proto: 'ONVIF', mac: '3c:ef:8c:19:5b:a2' },
  { ip: '192.168.1.97', brand: 'TP-LINK',  model: 'TL-IPC633',    proto: 'RTSP',  mac: '9c:a2:f4:88:1d:63' }
];

const DISKS = [
  { vol: '/volume1/nvr_rec',     name: '存储池 1 · 主录像', total: 12.0, used: 8.92, kind: 'NAS 磁盘卷', role: '主录',   health: '正常', smart: 'PASSED' },
  { vol: '/volume2/nvr_rec_2',   name: '存储池 2 · 轮巡',   total: 8.0,  used: 2.34, kind: 'NAS 磁盘卷', role: '轮巡',   health: '正常', smart: 'PASSED' },
  { vol: '/volume1/share/export', name: '共享文件夹 · 导出', total: 4.0,  used: 3.61, kind: '共享文件夹', role: '导出区', health: '空间告警', smart: 'PASSED' }
];

const LOGS = [
  { t: '14:22:07', type: '报警',   ch: '收银区',     msg: '移动侦测触发，录像片段已写入 /volume1/nvr_rec/2026-12-07/CH04', user: 'system', lvl: 'warn' },
  { t: '14:19:51', type: '导出',   ch: '大门口',     msg: '导出任务 EX-2041 完成，MP4 2.4 GB → /volume1/share/export', user: 'admin', lvl: 'ok' },
  { t: '13:58:12', type: '设备',   ch: '后门通道',   msg: '通道离线，RTSP 连接超时（重试 3/∞），已进入自动重连队列', user: 'system', lvl: 'bad' },
  { t: '13:40:00', type: '录像',   ch: '全部通道',   msg: '定时录像计划生效：08:00–20:00 主码流连续录制', user: 'system', lvl: 'ok' },
  { t: '12:31:44', type: '登录',   ch: '—',          msg: '用户 viewer01 通过 192.168.1.23 登录成功', user: 'viewer01', lvl: 'ok' },
  { t: '11:05:19', type: '设备',   ch: '一号仓库',   msg: '设备重连成功，码流恢复至 2048 kbps', user: 'system', lvl: 'ok' },
  { t: '10:47:02', type: '配置',   ch: '—',          msg: '管理员修改存储策略：磁盘占用 90% 触发自动覆盖', user: 'admin', lvl: 'ok' },
  { t: '09:12:36', type: '报警',   ch: '装卸区',     msg: '越界侦测报警，快照已存入 /volume1/nvr_snap', user: 'system', lvl: 'warn' },
  { t: '08:00:00', type: '录像',   ch: '全部通道',   msg: '服务重启后录像任务自动恢复，7 路并发拉流正常', user: 'system', lvl: 'ok' },
  { t: '07:33:58', type: '登录',   ch: '—',          msg: '登录失败：账号 operator 密码错误（连续 2 次）', user: 'operator', lvl: 'bad' }
];

const USERS = [
  { name: 'admin',    role: '管理员',     last: '14:22 至今在线', ip: '192.168.1.10',  active: true },
  { name: 'viewer01', role: '普通查看员', last: '12:31',          ip: '192.168.1.23',  active: true },
  { name: 'guard_a',  role: '普通查看员', last: '昨日 22:14',     ip: '192.168.1.31',  active: false },
  { name: 'operator', role: '普通查看员', last: '07:33 登录失败',  ip: '192.168.1.44',  active: false }
];

const PERM_MODULES = ['实时预览', '录像回放', '录像导出', '设备配置', '存储策略', '用户管理', '系统设置'];
const ROLE_PERMS = {
  '管理员':    [1, 1, 1, 1, 1, 1, 1],
  '普通查看员': [1, 1, 0, 0, 0, 0, 0],
  '值班保安':  [1, 1, 1, 0, 0, 0, 0]
};

const ALARMS = [
  { id: 'AL-3071', type: '移动侦测', ch: '收银区',   time: '今天 14:22:07', conf: 92, ack: false, h: 24 },
  { id: 'AL-3070', type: '越界侦测', ch: '装卸区',   time: '今天 09:12:36', conf: 88, ack: false, h: 142 },
  { id: 'AL-3069', type: '移动侦测', ch: '大门口',   time: '今天 08:04:52', conf: 76, ack: true,  h: 198 },
  { id: 'AL-3068', type: '视频遮挡', ch: '后门通道', time: '昨天 23:41:10', conf: 95, ack: true,  h: 210 },
  { id: 'AL-3067', type: '移动侦测', ch: '停车场入口', time: '昨天 21:18:45', conf: 81, ack: true, h: 214 },
  { id: 'AL-3066', type: '硬盘告警', ch: '存储池',   time: '昨天 18:02:33', conf: 0,  ack: true,  h: 205 }
];

/* 录像片段：按通道 + 日期确定性生成，保证每次打开界面一致 */
function seeded(n) {
  let s = n >>> 0;
  return function () {
    s = (s + 0x6D2B79F5) >>> 0;
    let t = s;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}
function buildSegments(chId, dateStr) {
  if (chId === 5) return { cont: [], events: [] };
  let seed = chId * 7919;
  for (let i = 0; i < dateStr.length; i++) seed = seed * 31 + dateStr.charCodeAt(i);
  const rnd = seeded(seed);
  const cont = [], events = [];
  /* 连续录像：整日分段，模拟偶发断点 */
  let cursor = 0;
  while (cursor < 1440) {
    const len = 90 + Math.floor(rnd() * 300);
    const end = Math.min(1440, cursor + len);
    if (cursor > 0 && rnd() > 0.72) {
      cursor = end + 4 + Math.floor(rnd() * 10);
      continue;
    }
    cont.push({ s: cursor, e: end, type: 'cont' });
    cursor = end + (rnd() > 0.55 ? 1 + Math.floor(rnd() * 6) : 0);
  }
  /* 事件录像：移动侦测 / 报警 */
  const count = 6 + Math.floor(rnd() * 9);
  for (let i = 0; i < count; i++) {
    const s = Math.floor(rnd() * 1420);
    const alarm = rnd() > 0.78;
    events.push({ s, e: s + 1 + Math.floor(rnd() * 5), type: alarm ? 'alarm' : 'motion' });
  }
  events.sort((a, b) => a.s - b.s);
  return { cont, events };
}
