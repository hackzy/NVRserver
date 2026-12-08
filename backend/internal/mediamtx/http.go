// MediaMTX 管理 API 调用与地址工具。
package mediamtx

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func (m *Manager) RemovePath(ch int) {
	_, _, _ = m.do(http.MethodDelete, "/v3/config/paths/delete/"+PathName(ch), nil)
}

// WebRTCPathURL 返回浏览器可用的 WHEP 地址。
func (m *Manager) WebRTCPathURL(ch int) string {
	return fmt.Sprintf("http://%s/%s/whep", hostOnly(m.opt.WHEPAddr, 8889), PathName(ch))
}

func (m *Manager) do(method, path string, body []byte) (int, []byte, error) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, "http://"+m.opt.APIAddr+path, rd)
	if err != nil {
		return 0, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	c := &http.Client{Timeout: 4 * time.Second}
	resp, err := c.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("MediaMTX 管理接口不可达: %w", err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	return resp.StatusCode, out, nil
}

func hostOnly(addr string, defPort int) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Sprintf("127.0.0.1:%d", defPort)
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, port)
}

func portInUse(addr string) bool {
	c, err := net.DialTimeout("tcp", addr, 500*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// ProxyWHEP 把浏览器的 WHEP 请求转发到 MediaMTX（同源，避免前端跨端口）。
func ProxyTarget(base, pathName string) (*url.URL, error) {
	b, err := url.Parse(strings.TrimRight(base, "/"))
	if err != nil {
		return nil, err
	}
	return b.JoinPath(pathName, "whep"), nil
}
