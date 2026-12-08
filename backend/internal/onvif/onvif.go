// Package onvif 实现最小可用的 ONVIF 客户端：按标准流程
// GetCapabilities → GetProfiles → GetStreamUri 向设备索取真实的 RTSP 地址，
// 而不是靠"猜品牌路径"。这是海康/大华 NVR、Blue Iris、ONVIF Device Manager
// 等录像机添加未知品牌设备时的通用做法。
//
// 若设备不支持 ONVIF 取流或返回失败，再退化为对常见 RTSP 路径做 DESCRIBE 探测
// （并发、短超时），取第一个可用的。
package onvif

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

// Result 是解析结果。
type Result struct {
	URI        string `json:"uri"`
	Profile    string `json:"profile"`
	MediaXAddr string `json:"media_xaddr"`
	Method     string `json:"method"` // onvif / probe
	Note       string `json:"note,omitempty"`
}

const (
	nsSOAP   = "http://www.w3.org/2003/05/soap-envelope"
	nsWSSE   = "http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-wssecurity-secext-1.0.xsd"
	nsWSU    = "http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-wssecurity-utility-1.0.xsd"
	nsDev    = "http://www.onvif.org/ver10/device/wsdl"
	nsMedia  = "http://www.onvif.org/ver10/media/wsdl"
	nsMedia2 = "http://www.onvif.org/ver20/media/wsdl"
	nsSchema = "http://www.onvif.org/ver10/schema"
)

type client struct {
	hc       *http.Client
	user     string
	pass     string
	useBasic bool
}

func newClient(user, pass string, timeout time.Duration) *client {
	return &client{
		hc:   &http.Client{Timeout: timeout},
		user: user,
		pass: pass,
	}
}

// Resolve 通过 ONVIF 标准接口获取设备的 RTSP 取流地址。
// xaddr 为设备的 device_service 地址（http://ip/onvif/device_service），
// 为空时按 ip 拼默认路径。user/pass 可为空（不少设备允许匿名）。
func Resolve(ctx context.Context, xaddr, ip string, user, pass string, timeout time.Duration) (Result, error) {
	if timeout <= 0 {
		timeout = 6 * time.Second
	}
	xaddr = normalizeXAddr(xaddr, ip)
	if xaddr == "" {
		return Result{}, fmt.Errorf("设备未提供 ONVIF 服务地址")
	}
	c := newClient(user, pass, timeout)

	res := Result{}
	media, err := c.mediaXAddr(ctx, xaddr)
	if err != nil {
		return res, err
	}
	res.MediaXAddr = media

	tokens, err := c.profiles(ctx, media)
	if err != nil {
		return res, err
	}
	if len(tokens) == 0 {
		return res, fmt.Errorf("设备未返回任何媒体配置（Profile）")
	}
	token := pickProfile(tokens)
	res.Profile = token

	uri, err := c.streamURI(ctx, media, token)
	if err != nil {
		return res, err
	}
	if uri == "" {
		return res, fmt.Errorf("设备返回的取流地址为空")
	}
	res.URI = uri
	res.Method = "onvif"
	return res, nil
}

// ProbeCandidates 在 ONVIF 取流失败时，按常见路径并发做 RTSP DESCRIBE，
// 返回第一个可用的地址（200 优先，401/403 说明路径存在但凭据不对，次选）。
func ProbeCandidates(ctx context.Context, ip string, port int, user, pass string, timeout time.Duration) (Result, error) {
	if port <= 0 {
		port = 554
	}
	if timeout <= 0 {
		timeout = 1200 * time.Millisecond
	}
	paths := []string{
		"/live/ch0",
		"/onvif1",
		"/Streaming/Channels/101",
		"/cam/realmonitor?channel=1&subtype=0",
		"/media/video1",
		"/h264/ch1/main/av_stream",
		"/stream1",
		"/11",
		"/mpeg4",
	}
	type cand struct {
		path  string
		order int
		code  int
	}
	var (
		wg  sync.WaitGroup
		mu  sync.Mutex
		out []cand
	)
	for i, p := range paths {
		wg.Add(1)
		go func(idx int, path string) {
			defer wg.Done()
			code, err := describe(ctx, ip, port, path, user, pass, timeout)
			if err != nil || (code != 200 && code != 401 && code != 403) {
				return
			}
			mu.Lock()
			out = append(out, cand{path: path, order: idx, code: code})
			mu.Unlock()
		}(i, p)
	}
	wg.Wait()
	if len(out) == 0 {
		return Result{}, fmt.Errorf("ONVIF 取流失败，且常见 RTSP 路径均无应答")
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].code != out[j].code {
			return out[i].code == 200
		}
		return out[i].order < out[j].order
	})
	best := out[0]
	host := ip
	if strings.Contains(ip, ":") {
		host = "[" + ip + "]"
	}
	u := fmt.Sprintf("rtsp://%s:%d%s", host, port, best.path)
	note := ""
	if best.code != 200 {
		note = fmt.Sprintf("路径 %s 返回 %d，可能需要正确的用户名密码", best.path, best.code)
	}
	return Result{URI: u, Method: "probe", Note: note}, nil
}

// ResolveOrProbe 先走标准 ONVIF，失败再退化为路径探测。
func ResolveOrProbe(ctx context.Context, xaddr, ip string, port int, user, pass string) (Result, error) {
	r, err := Resolve(ctx, xaddr, ip, user, pass, 6*time.Second)
	if err == nil {
		return r, nil
	}
	pr, perr := ProbeCandidates(ctx, ip, port, user, pass, 1200*time.Millisecond)
	if perr != nil {
		return Result{}, fmt.Errorf("ONVIF: %v；路径探测: %v", err, perr)
	}
	pr.Note = strings.TrimSpace(fmt.Sprintf("%s ONVIF 未返回取流地址（%v），已按常见路径探测", pr.Note, err))
	return pr, nil
}

func normalizeXAddr(xaddr, ip string) string {
	xaddr = strings.TrimSpace(xaddr)
	if xaddr != "" {
		if !strings.HasPrefix(xaddr, "http://") && !strings.HasPrefix(xaddr, "https://") {
			xaddr = "http://" + xaddr
		}
		if u, err := url.Parse(xaddr); err == nil && u.Host != "" {
			return xaddr
		}
	}
	if ip == "" {
		return ""
	}
	return fmt.Sprintf("http://%s/onvif/device_service", ip)
}

func (c *client) mediaXAddr(ctx context.Context, xaddr string) (string, error) {
	body := `<GetCapabilities xmlns="` + nsDev + `"><Category>Media</Category></GetCapabilities>`
	raw, err := c.call(ctx, xaddr, body)
	if err != nil {
		return "", err
	}
	var env struct {
		Body struct {
			Resp struct {
				Cap struct {
					Media struct {
						XAddr string `xml:"XAddr"`
					} `xml:"Media"`
				} `xml:"Capabilities"`
			} `xml:"GetCapabilitiesResponse"`
		} `xml:"Body"`
	}
	if err := xml.Unmarshal(raw, &env); err != nil {
		return "", fmt.Errorf("解析 GetCapabilities 失败: %w", err)
	}
	media := strings.TrimSpace(env.Body.Resp.Cap.Media.XAddr)
	if media != "" {
		return media, nil
	}
	// 有些设备不返回 Media 段，按约定路径猜：.../onvif/device_service → .../onvif/media_service
	if u, err := url.Parse(xaddr); err == nil {
		u.Path = strings.TrimSuffix(u.Path, "/device_service") + "/media_service"
		return u.String(), nil
	}
	return "", fmt.Errorf("设备未返回 Media 服务地址")
}

func (c *client) profiles(ctx context.Context, media string) ([]string, error) {
	body := `<GetProfiles xmlns="` + nsMedia + `"/>`
	raw, err := c.call(ctx, media, body)
	if err != nil {
		// 部分新固件只实现 Media2
		body2 := `<GetProfiles xmlns="` + nsMedia2 + `"><Type>All</Type></GetProfiles>`
		if raw2, err2 := c.call(ctx, media, body2); err2 == nil {
			return parseProfileTokens(raw2), nil
		}
		return nil, err
	}
	return parseProfileTokens(raw), nil
}

func parseProfileTokens(raw []byte) []string {
	var env struct {
		Body struct {
			Resp struct {
				Profiles []struct {
					Token string `xml:"token,attr"`
				} `xml:"Profiles"`
			} `xml:"GetProfilesResponse"`
		} `xml:"Body"`
	}
	if xml.Unmarshal(raw, &env) == nil {
		out := make([]string, 0, len(env.Body.Resp.Profiles))
		for _, p := range env.Body.Resp.Profiles {
			if t := strings.TrimSpace(p.Token); t != "" {
				out = append(out, t)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	// 兜底：直接扫 token 属性（不同厂商命名空间前缀不一致时）
	out := []string{}
	dec := xml.NewDecoder(bytes.NewReader(raw))
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		if se, ok := tok.(xml.StartElement); ok && se.Name.Local == "Profiles" {
			for _, a := range se.Attr {
				if a.Name.Local == "token" && strings.TrimSpace(a.Value) != "" {
					out = append(out, strings.TrimSpace(a.Value))
				}
			}
		}
	}
	return out
}

func pickProfile(tokens []string) string {
	for _, t := range tokens {
		lt := strings.ToLower(t)
		if strings.Contains(lt, "main") {
			return t
		}
	}
	return tokens[0]
}

func (c *client) streamURI(ctx context.Context, media, token string) (string, error) {
	body := `<GetStreamUri xmlns="` + nsMedia + `">` +
		`<StreamSetup><Stream xmlns="` + nsSchema + `">RTP-Unicast</Stream>` +
		`<Transport xmlns="` + nsSchema + `"><Protocol>RTSP</Protocol></Transport></StreamSetup>` +
		`<ProfileToken>` + xmlEscape(token) + `</ProfileToken></GetStreamUri>`
	raw, err := c.call(ctx, media, body)
	if err != nil {
		body2 := `<GetStreamUri xmlns="` + nsMedia2 + `">` +
			`<Protocol>RTSP</Protocol><ProfileToken>` + xmlEscape(token) + `</ProfileToken></GetStreamUri>`
		raw, err = c.call(ctx, media, body2)
		if err != nil {
			return "", err
		}
	}
	var env struct {
		Body struct {
			Resp struct {
				URI struct {
					Value string `xml:",chardata"`
				} `xml:"Uri"`
			} `xml:"GetStreamUriResponse"`
		} `xml:"Body"`
	}
	if err := xml.Unmarshal(raw, &env); err == nil {
		if u := strings.TrimSpace(env.Body.Resp.URI.Value); u != "" {
			return u, nil
		}
	}
	// Media2 的响应是 MediaUri 同一结构，再扫一遍
	var env2 struct {
		Body struct {
			Resp struct {
				MediaURI struct {
					URI string `xml:"Uri"`
				} `xml:"MediaUri"`
			} `xml:"GetStreamUriResponse"`
		} `xml:"Body"`
	}
	if xml.Unmarshal(raw, &env2) == nil {
		if u := strings.TrimSpace(env2.Body.Resp.MediaURI.URI); u != "" {
			return u, nil
		}
	}
	return "", fmt.Errorf("设备未返回取流地址")
}

func (c *client) call(ctx context.Context, endpoint, body string) ([]byte, error) {
	payload := `<?xml version="1.0" encoding="UTF-8"?>` +
		`<s:Envelope xmlns:s="` + nsSOAP + `">` +
		c.securityHeader() +
		`<s:Body>` + body + `</s:Body></s:Envelope>`

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", `application/soap+xml; charset=utf-8`)
	if c.useBasic && c.user != "" {
		req.SetBasicAuth(c.user, c.pass)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求 %s 失败: %w", endpoint, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))

	if resp.StatusCode == http.StatusUnauthorized && !c.useBasic && c.user != "" {
		// 设备要求 HTTP Basic，重试一次
		c.useBasic = true
		return c.call(ctx, endpoint, body)
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, soapFault(raw))
	}
	if f := soapFault(raw); f != "" {
		return nil, fmt.Errorf("%s", f)
	}
	return raw, nil
}

func (c *client) securityHeader() string {
	if c.user == "" {
		return ""
	}
	nonce := make([]byte, 16)
	_, _ = rand.Read(nonce)
	created := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	digest := passwordDigest(nonce, created, c.pass)
	return `<s:Header><wsse:Security xmlns:wsse="` + nsWSSE + `" xmlns:wsu="` + nsWSU + `">` +
		`<wsse:UsernameToken><wsse:Username>` + xmlEscape(c.user) + `</wsse:Username>` +
		`<wsse:Password Type="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-username-token-profile-1.0#PasswordDigest">` +
		digest + `</wsse:Password>` +
		`<wsse:Nonce EncodingType="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-soap-message-security-1.0#Base64Binary">` +
		base64.StdEncoding.EncodeToString(nonce) + `</wsse:Nonce>` +
		`<wsu:Created>` + created + `</wsu:Created></wsse:UsernameToken></wsse:Security></s:Header>`
}

func passwordDigest(nonce []byte, created, pass string) string {
	h := sha1.New()
	h.Write(nonce)
	h.Write([]byte(created))
	h.Write([]byte(pass))
	return base64.StdEncoding.EncodeToString(h.Sum(nil))
}

func soapFault(raw []byte) string {
	var env struct {
		Body struct {
			Fault struct {
				Reason struct {
					Text string `xml:"Text"`
				} `xml:"Reason"`
				Code struct {
					Value string `xml:"Value"`
				} `xml:"Code"`
			} `xml:"Fault"`
		} `xml:"Body"`
	}
	if xml.Unmarshal(raw, &env) != nil {
		return ""
	}
	t := strings.TrimSpace(env.Body.Fault.Reason.Text)
	if t == "" {
		t = strings.TrimSpace(env.Body.Fault.Code.Value)
	}
	return t
}

// describe 发一次 RTSP DESCRIBE，返回状态码。401/403 表示路径存在但需认证。
func describe(ctx context.Context, ip string, port int, path, user, pass string, timeout time.Duration) (int, error) {
	d := net.Dialer{Timeout: timeout}
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(ip, fmt.Sprint(port)))
	if err != nil {
		return 0, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))

	host := ip
	if strings.Contains(ip, ":") {
		host = "[" + ip + "]"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "DESCRIBE rtsp://%s:%d%s RTSP/1.0\r\n", host, port, path)
	b.WriteString("CSeq: 1\r\n")
	b.WriteString("User-Agent: NVRServer\r\n")
	b.WriteString("Accept: application/sdp\r\n")
	if user != "" {
		b.WriteString("Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pass)) + "\r\n")
	}
	b.WriteString("\r\n")
	if _, err := conn.Write([]byte(b.String())); err != nil {
		return 0, err
	}
	buf := make([]byte, 256)
	n, err := conn.Read(buf)
	if err != nil {
		return 0, err
	}
	line := string(buf[:n])
	if !strings.HasPrefix(line, "RTSP/") {
		return 0, fmt.Errorf("非 RTSP 响应")
	}
	parts := strings.Fields(line)
	if len(parts) < 2 {
		return 0, fmt.Errorf("无法解析响应")
	}
	var code int
	fmt.Sscanf(parts[1], "%d", &code)
	return code, nil
}

func xmlEscape(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}