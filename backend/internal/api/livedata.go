package api

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// liveDataJS 把 SQLite 里的真实数据渲染成控制台使用的 data.js 片段。
// 这样现有的单文件前端无需改动即可看到后端实时状态；
// 数据库为空时前端自动回落到内置演示生成器。
func (s *Server) liveDataJS() string {
	var b strings.Builder
	b.WriteString("/* 由 nvr-server 实时生成，请勿手工编辑 */\n")

	devs, _ := s.store.ListDevices()
	b.WriteString("const CH = [")
	for i, d := range devs {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `{id:%d,name:%s,brand:%s,model:%s,ip:%s,proto:%s,res:%s,fps:%d,kbps:%d,status:%s,ptz:%t,audio:%t,h:%d}`,
			d.ID, js(d.Name), js(d.Brand), js(d.Model), js(d.IP), js(d.Proto), js(d.Res),
			d.FPS, d.Kbps, js(d.Status), d.PTZ, d.Audio, 100+int(d.ID*37)%180)
	}
	b.WriteString("];\n")
	b.WriteString("const DISCOVERED = [];\n")

	disks, _ := s.store.ListDisks()
	b.WriteString("const DISKS = [")
	for i, d := range disks {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `{vol:%s,name:%s,total:%.1f,used:%.1f,kind:%s,role:%s,health:%s,smart:%s}`,
			js(d.Vol), js(d.Name), float64(d.Total)/(1<<30), float64(d.Used)/(1<<30),
			js(d.Kind), js(d.Role), js(d.Health), js(d.Smart))
	}
	b.WriteString("];\n")

	logs, _ := s.store.ListLogs("", "", 12)
	b.WriteString("const LOGS = [")
	for i, l := range logs {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `{t:%s,type:%s,ch:%s,msg:%s,user:%s,lvl:%s}`,
			js(time.Unix(l.Ts, 0).Format("15:04:05")), js(l.Type), js(l.Ch), js(l.Msg), js(l.User), js(l.Lvl))
	}
	b.WriteString("];\n")

	users, _ := s.store.ListUsers()
	b.WriteString("const USERS = [")
	for i, u := range users {
		if i > 0 {
			b.WriteString(",")
		}
		last := "—"
		if u.LastLogin > 0 {
			last = time.Unix(u.LastLogin, 0).Format("01-02 15:04")
		}
		fmt.Fprintf(&b, `{name:%s,role:%s,last:%s,ip:%s,active:%t}`,
			js(u.Name), js(u.Role), js(last), js(u.LastIP), u.Active)
	}
	b.WriteString("];\n")

	b.WriteString(`const PERM_MODULES = ["实时预览","录像回放","录像导出","设备配置","存储策略","用户管理","系统设置"];` + "\n")
	roles, _ := s.store.ListRoles()
	b.WriteString("const ROLE_PERMS = {")
	for i, r := range roles {
		if i > 0 {
			b.WriteString(",")
		}
		perms, _ := json.Marshal(r.Perms)
		fmt.Fprintf(&b, "%s:%s", js(r.Name), perms)
	}
	b.WriteString("};\n")

	alarms, _ := s.store.ListAlarms(8, false)
	b.WriteString("const ALARMS = [")
	for i, a := range alarms {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `{id:%s,type:%s,ch:%s,time:%s,conf:%d,ack:%t,h:%d}`,
			js(a.ID), js(a.Type), js(a.Ch), js(labelTime(a.Ts)), a.Conf, a.Ack, 100+i*23%180)
	}
	b.WriteString("];\n")

	// 预载最近 3 天片段，供时间轴按日期直接查缓存
	b.WriteString("const SEG_CACHE = {")
	keys := 0
	for _, d := range devs {
		for i := 2; i >= 0; i-- {
			day := time.Now().AddDate(0, 0, -i).Format("2006-01-02")
			segs, err := s.store.ListSegments(d.ID, day)
			if err != nil || len(segs) == 0 {
				continue
			}
			if keys > 0 {
				b.WriteString(",")
			}
			keys++
			base := dayStart(day)
			fmt.Fprintf(&b, `"%d|%s":{cont:[`, d.ID, day)
			first := true
			for _, g := range segs {
				if g.Kind != "cont" {
					continue
				}
				if !first {
					b.WriteString(",")
				}
				first = false
				fmt.Fprintf(&b, "[%.2f,%.2f]", float64(g.StartTs-base)/60, float64(g.EndTs-base)/60)
			}
			b.WriteString("],events:[")
			first = true
			for _, g := range segs {
				if g.Kind == "cont" {
					continue
				}
				if !first {
					b.WriteString(",")
				}
				first = false
				fmt.Fprintf(&b, "[%.2f,%.2f,%s]", float64(g.StartTs-base)/60, float64(g.EndTs-base)/60, js(g.Kind))
			}
			b.WriteString("]}")
		}
	}
	b.WriteString("};\n")
	b.WriteString(demoSegmentsJS)
	return b.String()
}

func js(s string) string {
	raw, _ := json.Marshal(s)
	return string(raw)
}

func labelTime(ts int64) string {
	t := time.Unix(ts, 0)
	nowT := time.Now()
	day := func(x time.Time) string { return x.Format("2006-01-02") }
	switch day(t) {
	case day(nowT):
		return "今天 " + t.Format("15:04:05")
	case day(nowT.AddDate(0, 0, -1)):
		return "昨天 " + t.Format("15:04:05")
	}
	return t.Format("01-02 15:04:05")
}

// demoSegmentsJS 保留原型的确定性片段生成器，作为没有真实索引时的兜底。
const demoSegmentsJS = `
function seeded(n){let s=n>>>0;return function(){s=(s+0x6D2B79F5)>>>0;let t=s;t=Math.imul(t^(t>>>15),t|1);t^=t+Math.imul(t^(t>>>7),t|61);return((t^(t>>>14))>>>0)/4294967296;};}
function demoBuildSegments(chId,dateStr){
  if(chId===5)return{cont:[],events:[]};
  let seed=chId*7919;
  for(let i=0;i<dateStr.length;i++)seed=seed*31+dateStr.charCodeAt(i);
  const rnd=seeded(seed);const cont=[],events=[];let cursor=0;
  while(cursor<1440){const len=90+Math.floor(rnd()*300);const end=Math.min(1440,cursor+len);
    if(cursor>0&&rnd()>0.72){cursor=end+4+Math.floor(rnd()*10);continue;}
    cont.push({s:cursor,e:end,type:'cont'});cursor=end+(rnd()>0.55?1+Math.floor(rnd()*6):0);}
  const count=6+Math.floor(rnd()*9);
  for(let i=0;i<count;i++){const s=Math.floor(rnd()*1420);const alarm=rnd()>0.78;
    events.push({s,e:s+1+Math.floor(rnd()*5),type:alarm?'alarm':'motion'});}
  events.sort((a,b)=>a.s-b.s);return{cont,events};
}
function buildSegments(chId,dateStr){
  const hit=SEG_CACHE[chId+'|'+dateStr];
  if(hit&&(hit.cont.length||hit.events.length)){
    return{cont:hit.cont.map(p=>({s:p[0],e:p[1],type:'cont'})),
           events:hit.events.map(p=>({s:p[0],e:p[1],type:p[2]}))};
  }
  return demoBuildSegments(chId,dateStr);
}
`

// liveStatusScript 在页面加载后用真实数据刷新顶栏与侧边栏底部信息。
const liveStatusScript = `<script>
(function(){
  function set(id, html){ var el = document.getElementById(id); if(el) el.innerHTML = html; }
  var online = CH.filter(function(c){ return c.status !== 'offline'; }).length;
  set('stCh', '通道 <b>' + online + '/' + CH.length + '</b> 在线');

  var total = 0, used = 0;
  DISKS.forEach(function(d){ total += d.total || 0; used += d.used || 0; });
  if(total > 0){
    set('stDisk', '存储 <b>' + (used / 1024).toFixed(1) + ' / ' + (total / 1024).toFixed(1) + ' TB</b>');
  } else {
    set('stDisk', '存储 <b>未绑定</b>');
  }

  var unacked = ALARMS.filter(function(a){ return !a.ack; }).length;
  var cnt = document.getElementById('alarmCnt');
  if(cnt){ cnt.textContent = unacked; if(!unacked) cnt.style.display = 'none'; }

  var foot = document.getElementById('railFoot');
  Promise.all([
    fetch('/api/sys/info', {credentials:'include'}).then(function(r){ return r.ok ? r.json() : {}; }).catch(function(){ return {}; }),
    fetch('/api/health').then(function(r){ return r.ok ? r.json() : {}; }).catch(function(){ return {}; }),
    fetch('/api/auth/me', {credentials:'include'}).then(function(r){ return r.ok ? r.json() : {}; }).catch(function(){ return {}; })
  ]).then(function(res){
    var si = res[0] || {}, h = res[1] || {}, me = res[2] || {};
    if(h.version){ set('brandVer', 'v' + h.version + ' · GO'); }
    if(h.status){
      var ok = h.status === 'ok';
      set('stSvc', '<i class="dot"' + (ok ? '' : ' style="background:#f59e0b"') + '></i>服务 <b>' + (ok ? '运行中' : '降级') + '</b>');
    }
    if(si.mem_used){
      set('stMem', '内存 <b>' + (si.mem_used / 1073741824).toFixed(2) + ' / ' + (si.mem_total / 1073741824).toFixed(0) + ' GB</b>');
    }
    if(me.user){
      var name = me.user.name || 'admin';
      set('userName', name);
      set('userRole', me.user.role || '');
      set('userAvatar', name.slice(0, 2).toUpperCase());
    }
    if(foot){
      var up = h.uptime || 0, days = Math.floor(up / 86400);
      var span = days > 0 ? days + ' 天' : (up >= 3600 ? Math.floor(up / 3600) + ' 小时' : Math.max(1, Math.floor(up / 60)) + ' 分钟');
      foot.innerHTML = '<b>' + location.host + '</b><br>' +
        (si.platform || '本机') + ' · ' + (si.cpu_cores || 0) + ' 核<br>' +
        '开机自启 · 已运行 ' + span;
    }
  }).catch(function(){});
})();
</script>`
