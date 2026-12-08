package onvif

// ONVIF 事件订阅（PullPoint）。国内 IPC 的"移动侦测"通常通过
// tns1:RuleEngine/CellMotionDetector/Motion、tns1:VideoSource/MotionAlarm
// 或 tns1:RuleEngine/FieldDetector/ObjectsInside 这几个主题上报，
// Data 里带一个布尔项（IsMotion / State / LogicalState / Value）。
// 本文件只做"最小可用"：建订阅 → 长轮询拉消息 → 解析成 Event 回调。

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"log"
	"net/url"
	"strings"
	"time"
)

const nsEvents = "http://www.onvif.org/ver10/events/wsdl"
const nsTNS1 = "http://www.onvif.org/ver10/topics"

// Event 是一条摄像头事件。
type Event struct {
	Topic   string `json:"topic"`
	Channel string `json:"channel"`
	Kind    string `json:"kind"`   // motion | alarm | other
	Active  bool   `json:"active"` // true=事件开始，false=事件结束
	Value   string `json:"value"`
	Initial bool   `json:"-"` // PropertyOperation=Initialized 的状态快照
	At      time.Time
	Raw     string `json:"-"`
}

// SubInfo 用来向界面反馈订阅状态。
type SubInfo struct {
	XAddr      string   `json:"xaddr"`
	Topics     []string `json:"topics"`
	Subscribed bool     `json:"subscribed"`
}

func (c *client) eventsXAddr(ctx context.Context, xaddr string) (string, error) {
	body := `<GetCapabilities xmlns="` + nsDev + `"><Category>Events</Category></GetCapabilities>`
	raw, err := c.call(ctx, xaddr, body)
	if err != nil {
		return "", err
	}
	var env struct {
		Body struct {
			Resp struct {
				Cap struct {
					Events struct {
						XAddr string `xml:"XAddr"`
					} `xml:"Events"`
				} `xml:"Capabilities"`
			} `xml:"GetCapabilitiesResponse"`
		} `xml:"Body"`
	}
	if err := xml.Unmarshal(raw, &env); err != nil {
		return "", fmt.Errorf("解析事件服务地址失败: %w", err)
	}
	if x := strings.TrimSpace(env.Body.Resp.Cap.Events.XAddr); x != "" {
		return x, nil
	}
	// 部分设备不返回 Events 段，按约定路径猜
	if u, err := url.Parse(xaddr); err == nil {
		u.Path = strings.TrimSuffix(u.Path, "/device_service") + "/events_service"
		return u.String(), nil
	}
	return "", fmt.Errorf("设备未提供事件服务地址")
}

// EventTopics 读 GetEventProperties 里声明的主题，便于判断设备支持哪些事件。
func EventTopics(ctx context.Context, xaddr, ip, user, pass string, timeout time.Duration) ([]string, error) {
	if timeout <= 0 {
		timeout = 8 * time.Second
	}
	xaddr = normalizeXAddr(xaddr, ip)
	if xaddr == "" {
		return nil, fmt.Errorf("设备未提供 ONVIF 服务地址")
	}
	c := newClient(user, pass, timeout)
	ev, err := c.eventsXAddr(ctx, xaddr)
	if err != nil {
		return nil, err
	}
	raw, err := c.call(ctx, ev, `<GetEventProperties xmlns="`+nsEvents+`"/>`)
	if err != nil {
		return nil, err
	}
	// TopicSet 是嵌套结构，直接扫所有 Topic 元素的 Name 属性
	var out []string
	dec := xml.NewDecoder(bytes.NewReader(raw))
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		if se.Name.Local == "Topic" || se.Name.Local == "tns1:TopicNamespace" {
			for _, a := range se.Attr {
				if a.Name.Local == "Name" && strings.TrimSpace(a.Value) != "" {
					out = append(out, strings.TrimSpace(a.Value))
				}
			}
		}
		// 形如 <tns1:RuleEngine><CellMotionDetector><Motion/></...> 的层级主题
		if strings.EqualFold(se.Name.Space, nsTNS1) && se.Name.Local != "" {
			out = append(out, "tns1:"+se.Name.Local)
		}
	}
	return dedupe(out), nil
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

// SubscribeEvents 维持一条 PullPoint 订阅，事件通过 onEvent 回调，订阅建立后回调 onReady。
// 函数会一直运行到 ctx 结束；断线/超时会自动重建订阅。
func SubscribeEvents(ctx context.Context, xaddr, ip, user, pass string, onEvent func(Event), onReady func()) error {
	xaddr = normalizeXAddr(xaddr, ip)
	if xaddr == "" {
		return fmt.Errorf("设备未提供 ONVIF 服务地址")
	}
	c := newClient(user, pass, 10*time.Second)
	ev, err := c.eventsXAddr(ctx, xaddr)
	if err != nil {
		return err
	}
	c.hc.Timeout = 45 * time.Second // PullMessages 是长轮询

	var subAddr string
	var subAt time.Time
	backoff := 2 * time.Second
	renewAt := time.Now()
	for ctx.Err() == nil {
		if subAddr == "" || time.Now().After(renewAt) {
			addr, err := c.createPullPoint(ctx, ev)
			if err != nil {
				if ctx.Err() != nil {
					return nil
				}
				log.Printf("ONVIF 事件订阅失败（%s）: %v，%s 后重试", ip, err, backoff)
				sleepCtx(ctx, backoff)
				if backoff < 30*time.Second {
					backoff *= 2
				}
				continue
			}
			subAddr = addr
			subAt = time.Now()
			renewAt = time.Now().Add(90 * time.Second)
			backoff = 2 * time.Second
			log.Printf("ONVIF 事件订阅已建立（%s）: %s", ip, subAddr)
			if onReady != nil {
				onReady()
			}
		}

		events, err := c.pullMessages(ctx, subAddr, 20*time.Second)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			log.Printf("ONVIF 事件拉取失败（%s）: %v，重新订阅", ip, err)
			subAddr = ""
			sleepCtx(ctx, time.Second)
			continue
		}
		for _, e := range events {
			// 只压掉订阅刚建立 5 秒内的 Initialized 状态快照；之后的 Initialized
			// 是 DM36X 这类固件在持续上报真实运动，必须放行。
			if e.Initial && time.Since(subAt) < 5*time.Second {
				continue
			}
			onEvent(e)
		}
	}
	return nil
}

func sleepCtx(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

func (c *client) createPullPoint(ctx context.Context, eventsXAddr string) (string, error) {
	body := `<CreatePullPointSubscription xmlns="` + nsEvents + `">` +
		`<InitialTerminationTime>PT120S</InitialTerminationTime>` +
		`</CreatePullPointSubscription>`
	raw, err := c.call(ctx, eventsXAddr, body)
	if err != nil {
		return "", err
	}
	var env struct {
		Body struct {
			Resp struct {
				Ref struct {
					Address string `xml:"Address"`
				} `xml:"SubscriptionReference"`
				Address string `xml:"Address"`
			} `xml:"CreatePullPointSubscriptionResponse"`
		} `xml:"Body"`
	}
	if err := xml.Unmarshal(raw, &env); err != nil {
		return "", fmt.Errorf("解析订阅响应失败: %w", err)
	}
	addr := strings.TrimSpace(env.Body.Resp.Ref.Address)
	if addr == "" {
		addr = strings.TrimSpace(env.Body.Resp.Address)
	}
	if addr == "" {
		return "", fmt.Errorf("设备未返回订阅地址")
	}
	// 有的设备返回 http://0.0.0.0/... 或相对主机，替换成设备实际地址
	if u, err := url.Parse(addr); err == nil {
		if u.Host == "" || strings.HasPrefix(u.Host, "0.0.0.0") || strings.HasPrefix(u.Host, "127.0.0.1") {
			if base, err := url.Parse(eventsXAddr); err == nil && base.Host != "" {
				u.Host = base.Host
			}
			addr = u.String()
		}
	}
	return addr, nil
}

func (c *client) pullMessages(ctx context.Context, subAddr string, wait time.Duration) ([]Event, error) {
	if wait < 10*time.Second {
		wait = 10 * time.Second
	}
	body := `<PullMessages xmlns="` + nsEvents + `">` +
		`<Timeout>PT` + fmt.Sprint(int(wait.Seconds())) + `S</Timeout>` +
		`<MessageLimit>20</MessageLimit></PullMessages>`
	raw, err := c.call(ctx, subAddr, body)
	if err != nil {
		return nil, err
	}
	return parseNotifications(raw), nil
}

// parseNotifications 从 PullMessagesResponse 里抠出每条 NotificationMessage。
func parseNotifications(raw []byte) []Event {
	var out []Event
	dec := xml.NewDecoder(bytes.NewReader(raw))
	var cur *notification
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local == "NotificationMessage" {
				cur = &notification{at: time.Now()}
			} else if cur != nil {
				switch t.Name.Local {
				case "Message":
					// PropertyOperation=Initialized 只是订阅建立后的"初始状态快照"，
					// 不代表真的发生了动作，必须忽略，否则一订阅就误报一次。
					cur.op = attrVal(t, "PropertyOperation")
					if u := attrVal(t, "UtcTime"); u != "" {
						if ts, err := time.Parse(time.RFC3339, u); err == nil {
							cur.at = ts.Local()
						}
					}
				case "Topic":
					cur.topic = textOf(dec, t.Name)
				case "SimpleItem":
					name, val := attrVal(t, "Name"), attrVal(t, "Value")
					switch {
					case strings.EqualFold(name, "Topic"):
						cur.topic = val
					case strings.EqualFold(name, "Source"):
						cur.source = val
					case strings.EqualFold(name, "IsMotion"),
						strings.EqualFold(name, "State"),
						strings.EqualFold(name, "LogicalState"),
						strings.EqualFold(name, "Value"),
						strings.EqualFold(name, "Motion"):
						if cur.value == "" {
							cur.value = val
						}
					}
				}
			}
		case xml.EndElement:
			if t.Name.Local == "NotificationMessage" && cur != nil {
				out = append(out, cur.toEvent())
				cur = nil
			}
		}
	}
	return out
}

type notification struct {
	topic  string
	source string
	value  string
	op     string
	at     time.Time
}

func (n *notification) toEvent() Event {
	e := Event{Topic: n.topic, Channel: n.source, Value: n.value, At: n.at}
	low := strings.ToLower(n.topic)
	switch {
	case strings.Contains(low, "motion"), strings.Contains(low, "cellmotion"), strings.Contains(low, "fielddetector"),
		strings.Contains(low, "objectsin"), strings.Contains(low, "linedetector"), strings.Contains(low, "crossed"):
		e.Kind = "motion"
		if strings.Contains(low, "crossed") || strings.Contains(low, "linedetector") || strings.Contains(low, "fielddetector") {
			e.Kind = "alarm"
		}
	case strings.Contains(low, "alarm"), strings.Contains(low, "tamper"), strings.Contains(low, "intrusion"),
		strings.Contains(low, "sound"), strings.Contains(low, "face"):
		e.Kind = "alarm"
	default:
		e.Kind = "other"
	}
	v := strings.ToLower(strings.TrimSpace(n.value))
	e.Active = v == "true" || v == "1" || v == "active" || v == "on" || v == "alarm" || v == "detected"
	if v == "" && e.Kind != "other" {
		e.Active = true // 有些设备只在"触发"时发一条无 Data 的消息
	}
	e.Initial = strings.EqualFold(n.op, "Initialized")
	return e
}

func textOf(dec *xml.Decoder, name xml.Name) string {
	var b strings.Builder
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
		case xml.EndElement:
			depth--
			if depth == 0 {
				return strings.TrimSpace(b.String())
			}
		case xml.CharData:
			b.Write(t)
		}
	}
	return strings.TrimSpace(b.String())
}

func attrVal(se xml.StartElement, name string) string {
	for _, a := range se.Attr {
		if strings.EqualFold(a.Name.Local, name) {
			return strings.TrimSpace(a.Value)
		}
	}
	return ""
}
