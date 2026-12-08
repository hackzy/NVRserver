// Package netscan 通过 ONVIF WS-Discovery 发现局域网内的网络摄像机。
//
// 关键点：Windows（以及多网卡 Linux）上把 UDP 绑定到 0.0.0.0 时，组播包往往从
// 默认路由以外的网卡（虚拟网卡、VPN、蓝牙等）发出，设备根本收不到 Probe，
// 表现为"扫描永远 0 台但没有任何报错"。因此这里对每块可用网卡分别绑定其
// 单播地址再发组播，并把每块网卡的应答数作为诊断信息返回。
package netscan

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"net"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

type Found struct {
	IP    string `json:"ip"`
	Brand string `json:"brand"`
	Model string `json:"model"`
	Proto string `json:"proto"`
	MAC   string `json:"mac"`
	XAddr string `json:"xaddr"`
}

// IfaceDiag 记录单块网卡的探测情况，便于前端在"搜不到"时给出可读原因。
type IfaceDiag struct {
	Name    string `json:"name"`
	IP      string `json:"ip"`
	Replies int    `json:"replies"`
	Error   string `json:"error,omitempty"`
}

// Result 是扫描结果 + 诊断信息。
type Result struct {
	Devices    []Found     `json:"devices"`
	Interfaces []IfaceDiag `json:"interfaces"`
	Probes     int         `json:"probes"`
	TimeoutMS  int         `json:"timeout_ms"`
}

type probeMatches struct {
	XMLName xml.Name `xml:"Envelope"`
	Body    struct {
		Matches struct {
			Match []struct {
				XAddrs string `xml:"XAddrs"`
				Scopes string `xml:"Scopes"`
				Types  string `xml:"Types"`
			} `xml:"ProbeMatch"`
		} `xml:"ProbeMatches"`
	} `xml:"Body"`
}

const probeTemplate = `<?xml version="1.0" encoding="UTF-8"?>
<e:Envelope xmlns:e="http://www.w3.org/2003/05/soap-envelope"
 xmlns:w="http://schemas.xmlsoap.org/ws/2004/08/addressing"
 xmlns:d="http://schemas.xmlsoap.org/ws/2005/04/discovery"
 xmlns:dn="http://www.onvif.org/ver10/network/wsdl">
 <e:Header>
  <w:MessageID>uuid:%s</w:MessageID>
  <w:To e:mustUnderstand="true">urn:schemas-xmlsoap-org:ws:2005:04:discovery</w:To>
  <w:Action e:mustUnderstand="true">http://schemas.xmlsoap.org/ws/2005/04/discovery/Probe</w:Action>
 </e:Header>
 <e:Body>
  <d:Probe><d:Types>dn:NetworkVideoTransmitter</d:Types></d:Probe>
 </e:Body>
</e:Envelope>`

const groupAddr = "239.255.255.250:3702"

// probeRounds 是每块网卡重复发送 Probe 的轮数；UDP 组播本身不保证送达，
// 摄像机固件对首个包的处理也常有延迟，多轮发送能显著提高命中率。
const probeRounds = 3

// Discover 向所有可用网卡分别发送 WS-Discovery Probe，收集 timeout 内的应答。
func Discover(ctx context.Context, timeout time.Duration) (Result, error) {
	res := Result{Devices: []Found{}, Interfaces: []IfaceDiag{}, TimeoutMS: int(timeout / time.Millisecond)}
	ifaces, err := usableInterfaces()
	if err != nil {
		return res, err
	}
	if len(ifaces) == 0 {
		return res, fmt.Errorf("未找到可用的 IPv4 网卡，请检查网络连接")
	}

	deadline := time.Now().Add(timeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}

	type hit struct {
		found Found
		iface int
	}

	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		hits []hit
		diag = make([]IfaceDiag, len(ifaces))
	)
	group, _ := net.ResolveUDPAddr("udp4", groupAddr)

	for i, ni := range ifaces {
		wg.Add(1)
		go func(idx int, ni net.Interface, ip net.IP) {
			defer wg.Done()
			d := IfaceDiag{Name: ni.Name, IP: ip.String()}
			conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: ip, Port: 0})
			if err != nil {
				d.Error = "绑定网卡失败: " + err.Error()
				mu.Lock()
				diag[idx] = d
				mu.Unlock()
				return
			}
			defer conn.Close()

			msg := []byte(fmt.Sprintf(probeTemplate, uuid()))
			sent := 0
			for r := 0; r < probeRounds; r++ {
				if _, err := conn.WriteToUDP(msg, group); err != nil {
					d.Error = "发送探测失败: " + err.Error()
					break
				}
				sent++
				if r < probeRounds-1 {
					time.Sleep(250 * time.Millisecond)
				}
			}
			mu.Lock()
			res.Probes += sent
			mu.Unlock()

			_ = conn.SetReadDeadline(deadline)
			buf := make([]byte, 64*1024)
			local := map[string]bool{}
			for {
				if ctx.Err() != nil || !time.Now().Before(deadline) {
					break
				}
				n, addr, err := conn.ReadFromUDP(buf)
				if err != nil {
					break
				}
				var pm probeMatches
				if xml.Unmarshal(buf[:n], &pm) != nil {
					continue
				}
				for _, m := range pm.Body.Matches.Match {
					f := Found{
						IP:    addr.IP.String(),
						Brand: guessBrand(m.Scopes),
						Model: guessModel(m.Scopes),
						Proto: "ONVIF",
						XAddr: strings.TrimSpace(m.XAddrs),
					}
					if first := strings.Fields(m.XAddrs); len(first) > 0 {
						if u, err := url.Parse(first[0]); err == nil && u.Hostname() != "" {
							f.IP = u.Hostname()
						}
					}
					if f.IP == "" {
						continue
					}
					if local[f.IP] {
						continue
					}
					local[f.IP] = true
					mu.Lock()
					hits = append(hits, hit{found: f, iface: idx})
					mu.Unlock()
				}
			}
			d.Replies = len(local)
			mu.Lock()
			diag[idx] = d
			mu.Unlock()
		}(i, ni.Interface, ni.ip)
	}
	wg.Wait()

	seen := map[string]bool{}
	for _, h := range hits {
		if seen[h.found.IP] {
			continue
		}
		seen[h.found.IP] = true
		res.Devices = append(res.Devices, h.found)
	}
	sort.Slice(res.Devices, func(i, j int) bool { return ipLess(res.Devices[i].IP, res.Devices[j].IP) })
	res.Interfaces = diag
	return res, nil
}

// usableInterfaces 返回可参与组播探测的 IPv4 地址列表。
func usableInterfaces() ([]struct {
	net.Interface
	ip net.IP
}, error) {
	all, err := net.Interfaces()
	if err != nil {
		return nil, fmt.Errorf("枚举网卡失败: %w", err)
	}
	out := make([]struct {
		net.Interface
		ip net.IP
	}, 0, 4)
	for _, ni := range all {
		if ni.Flags&net.FlagUp == 0 || ni.Flags&net.FlagLoopback != 0 || ni.Flags&net.FlagMulticast == 0 {
			continue
		}
		addrs, err := ni.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip4 := ipn.IP.To4()
			if ip4 == nil || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() {
				continue
			}
			out = append(out, struct {
				net.Interface
				ip net.IP
			}{ni, ip4})
		}
	}
	return out, nil
}

func ipLess(a, b string) bool {
	ia, ib := net.ParseIP(a).To4(), net.ParseIP(b).To4()
	if ia == nil || ib == nil {
		return a < b
	}
	for i := 0; i < 4; i++ {
		if ia[i] != ib[i] {
			return ia[i] < ib[i]
		}
	}
	return false
}

func guessBrand(scopes string) string {
	s := strings.ToLower(scopes)
	switch {
	case strings.Contains(s, "hikvision"):
		return "海康威视"
	case strings.Contains(s, "dahua"):
		return "大华"
	case strings.Contains(s, "uniview") || strings.Contains(s, "unv"):
		return "宇视"
	case strings.Contains(s, "tp-link") || strings.Contains(s, "tplink"):
		return "TP-LINK"
	case strings.Contains(s, "axis"):
		return "Axis"
	case strings.Contains(s, "hanwha") || strings.Contains(s, "samsung"):
		return "韩华"
	case strings.Contains(s, "tiandy"):
		return "天地伟业"
	}
	return "ONVIF 设备"
}

func guessModel(scopes string) string {
	for _, part := range strings.Fields(scopes) {
		if i := strings.Index(strings.ToLower(part), "/hardware/"); i >= 0 {
			return part[i+len("/hardware/"):]
		}
	}
	return ""
}

func uuid() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%s-%s-%s-%s-%s", hex.EncodeToString(b[0:4]), hex.EncodeToString(b[4:6]),
		hex.EncodeToString(b[6:8]), hex.EncodeToString(b[8:10]), hex.EncodeToString(b[10:16]))
}