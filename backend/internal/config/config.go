// Package config 负责加载 / 保存服务端配置。
// 优先级：环境变量 > config.yaml > 内置默认值。
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

type Server struct {
	Listen      string   `yaml:"listen"`       // ":8088"
	BaseURL     string   `yaml:"base_url"`     // 反向代理/外网访问地址，用于生成分享链接
	CORSOrigins []string `yaml:"cors_origins"` // 允许跨域的前端来源，空表示只允许同源
	TLSCert     string   `yaml:"tls_cert"`
	TLSKey      string   `yaml:"tls_key"`
	TrustProxy  bool     `yaml:"trust_proxy"`
}

type Auth struct {
	AdminPassword string `yaml:"admin_password"` // 仅首次建库时使用
	SessionHours  int    `yaml:"session_hours"`
	MaxFail       int    `yaml:"max_fail"`
	LockMinutes   int    `yaml:"lock_minutes"`
}

type Storage struct {
	// RecordRoots 是"录像目录 = 一块硬盘"的列表，按顺序写入，前一卷写满自动切下一卷。
	RecordRoots      []string `yaml:"record_roots"`
	RecordRoot       string   `yaml:"record_root"` // 兼容旧配置，等于 record_roots[0]
	SnapshotRoot     string   `yaml:"snapshot_root"`
	ExportRoot       string   `yaml:"export_root"`
	SegmentMinutes   int      `yaml:"segment_minutes"`
	OverwritePercent int      `yaml:"overwrite_percent"`
	OverwriteEnabled bool     `yaml:"overwrite_enabled"`
	KeepDays         int      `yaml:"keep_days"`
	MinFreeGB        int      `yaml:"min_free_gb"`
}

type Media struct {
	FFmpeg        string `yaml:"ffmpeg"`
	FFprobe       string `yaml:"ffprobe"`
	MaxStreams    int    `yaml:"max_streams"`
	MediaMTXAPI   string `yaml:"mediamtx_api"` // http://127.0.0.1:9997
	WHEPBase      string `yaml:"whep_base"`    // http://127.0.0.1:8889
	Demo          bool   `yaml:"demo"`         // true 时无设备也生成演示通道
	RecordEnabled bool   `yaml:"record_enabled"`

	// MediaMTX 内置托管
	MediaMTXBin       string `yaml:"mediamtx_bin"`       // 空=自动使用 third_party 内置副本
	MediaMTXAutostart *bool  `yaml:"mediamtx_autostart"` // 默认 true
	RTSPPort          string `yaml:"rtsp_listen"`        // 默认 :8554
	// 没有内置依赖时是否允许从网上下载
	AutoFetch bool `yaml:"auto_fetch_deps"`
	// H.265 等浏览器不支持的编码是否自动转码为 H.264
	TranscodeHEVC bool `yaml:"transcode_hevc"`
	// 预览统一转码成 H.264（无 B 帧）。浏览器 WebRTC 对 H.264 B 帧、
	// 以及部分 IPC 的非标准 SPS 兼容性很差，转发原流会在播放几十秒后断开。
	PreviewTranscode bool `yaml:"preview_transcode"`
}

type Config struct {
	Path    string `yaml:"-"`
	DBPath  string `yaml:"db_path"`
	WebRoot string `yaml:"web_root"`
	// ThirdParty 是内置二进制目录的上级（项目内 third_party/），空则自动推导
	ThirdParty string  `yaml:"third_party"`
	Server     Server  `yaml:"server"`
	Auth       Auth    `yaml:"auth"`
	Storage    Storage `yaml:"storage"`
	Media      Media   `yaml:"media"`
}

func defaults() *Config {
	return &Config{
		DBPath:  "./data/nvr.db",
		WebRoot: "..",
		Server:  Server{Listen: ":8088", TrustProxy: true},
		Auth:    Auth{AdminPassword: "admin123", SessionHours: 12, MaxFail: 5, LockMinutes: 10},
		Storage: Storage{
			RecordRoots:      []string{"./data/record"},
			RecordRoot:       "./data/record",
			SnapshotRoot:     "./data/snap",
			ExportRoot:       "./data/export",
			SegmentMinutes:   10,
			OverwritePercent: 90,
			KeepDays:         180,
			MinFreeGB:        10,
		},
		Media: Media{
			FFmpeg:      "ffmpeg",
			FFprobe:     "ffprobe",
			MaxStreams:  12,
			MediaMTXAPI: "http://127.0.0.1:9997",
			WHEPBase:    "http://127.0.0.1:8889",
			Demo:        true,
			RTSPPort:    ":8554",

			AutoFetch:        true,
			TranscodeHEVC:    true,
			PreviewTranscode: true,
		},
	}
}

// Load 读取配置文件；文件不存在时写入一份默认配置。
func Load(path string) (*Config, error) {
	cfg := defaults()
	cfg.Path = path

	raw, err := os.ReadFile(path)
	switch {
	case err == nil:
		if err := yaml.Unmarshal(raw, cfg); err != nil {
			return nil, fmt.Errorf("解析配置文件失败: %w", err)
		}
	case os.IsNotExist(err):
		if err := cfg.Save(); err != nil {
			return nil, fmt.Errorf("写入默认配置失败: %w", err)
		}
	default:
		return nil, err
	}

	cfg.applyEnv()
	cfg.fixPaths()
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func (c *Config) applyEnv() {
	if v := os.Getenv("NVR_PORT"); v != "" {
		c.Server.Listen = ":" + strings.TrimPrefix(v, ":")
	}
	if v := os.Getenv("NVR_LISTEN"); v != "" {
		c.Server.Listen = v
	}
	if v := os.Getenv("NVR_BASE_URL"); v != "" {
		c.Server.BaseURL = v
	}
	if v := os.Getenv("NVR_DB"); v != "" {
		c.DBPath = v
	}
	if v := os.Getenv("NVR_WEB_ROOT"); v != "" {
		c.WebRoot = v
	}
	if v := os.Getenv("NVR_RECORD_ROOT"); v != "" {
		c.Storage.RecordRoot = v
	}
	if v := os.Getenv("NVR_SNAPSHOT_ROOT"); v != "" {
		c.Storage.SnapshotRoot = v
	}
	if v := os.Getenv("NVR_EXPORT_ROOT"); v != "" {
		c.Storage.ExportRoot = v
	}
	if v := os.Getenv("NVR_MAX_STREAMS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			c.Media.MaxStreams = n
		}
	}
	if v := os.Getenv("NVR_ADMIN_PASSWORD"); v != "" {
		c.Auth.AdminPassword = v
	}
	if v := os.Getenv("NVR_MEDIAMTX_API"); v != "" {
		c.Media.MediaMTXAPI = v
	}
	if v := os.Getenv("NVR_WHEP_BASE"); v != "" {
		c.Media.WHEPBase = v
	}
	if v := os.Getenv("NVR_DEMO"); v != "" {
		c.Media.Demo = v == "1" || strings.EqualFold(v, "true")
	}
	if v := os.Getenv("NVR_RECORD_ENABLED"); v != "" {
		c.Media.RecordEnabled = v == "1" || strings.EqualFold(v, "true")
	}
	if v := os.Getenv("NVR_PREVIEW_TRANSCODE"); v != "" {
		c.Media.PreviewTranscode = v == "1" || strings.EqualFold(v, "true")
	}
	if v := os.Getenv("NVR_FFMPEG"); v != "" {
		c.Media.FFmpeg = v
	}
	if v := os.Getenv("NVR_THIRD_PARTY"); v != "" {
		c.ThirdParty = v
	}
	if v := os.Getenv("NVR_MEDIAMTX_BIN"); v != "" {
		c.Media.MediaMTXBin = v
	}
	if v := os.Getenv("NVR_MEDIAMTX_AUTOSTART"); v != "" {
		b := v == "1" || strings.EqualFold(v, "true")
		c.Media.MediaMTXAutostart = &b
	}
}

// fixPaths 把相对路径统一挂到配置文件所在目录，避免工作目录不同导致找不到数据。
func (c *Config) fixPaths() {
	base, err := filepath.Abs(filepath.Dir(c.Path))
	if err != nil {
		return
	}
	resolve := func(p string) string {
		if p == "" || filepath.IsAbs(p) {
			return p
		}
		return filepath.Clean(filepath.Join(base, p))
	}
	c.DBPath = resolve(c.DBPath)
	for i, r := range c.Storage.RecordRoots {
		c.Storage.RecordRoots[i] = resolve(r)
	}
	if len(c.Storage.RecordRoots) == 0 && c.Storage.RecordRoot != "" {
		c.Storage.RecordRoots = []string{resolve(c.Storage.RecordRoot)}
	}
	if len(c.Storage.RecordRoots) > 0 {
		c.Storage.RecordRoot = c.Storage.RecordRoots[0]
	} else {
		c.Storage.RecordRoot = resolve(c.Storage.RecordRoot)
	}
	c.Storage.SnapshotRoot = resolve(c.Storage.SnapshotRoot)
	c.Storage.ExportRoot = resolve(c.Storage.ExportRoot)
	c.WebRoot = resolve(c.WebRoot)
	if c.ThirdParty == "" {
		c.ThirdParty = resolve("third_party")
	} else {
		c.ThirdParty = resolve(c.ThirdParty)
	}
	if c.Media.MediaMTXBin != "" {
		c.Media.MediaMTXBin = resolve(c.Media.MediaMTXBin)
	}
	if c.Media.FFmpeg != "" && strings.ContainsAny(c.Media.FFmpeg, `/\`) {
		c.Media.FFmpeg = resolve(c.Media.FFmpeg)
	}
}

func (c *Config) Validate() error {
	if c.Server.Listen == "" {
		return fmt.Errorf("server.listen 不能为空")
	}
	if c.Storage.SegmentMinutes <= 0 {
		c.Storage.SegmentMinutes = 10
	}
	if c.Auth.SessionHours <= 0 {
		c.Auth.SessionHours = 12
	}
	if c.Auth.MaxFail <= 0 {
		c.Auth.MaxFail = 5
	}
	return nil
}

func (c *Config) Save() error {
	out, err := yaml.Marshal(c)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(c.Path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(c.Path, out, 0o600)
}

// Roots 返回录像目录列表（record_roots 为空时退回单目录）。
func (s *Storage) Roots() []string {
	if len(s.RecordRoots) > 0 {
		return s.RecordRoots
	}
	if s.RecordRoot != "" {
		return []string{s.RecordRoot}
	}
	return nil
}

func (c *Config) EnsureDirs() error {
	dirs := []string{filepath.Dir(c.DBPath), c.Storage.SnapshotRoot, c.Storage.ExportRoot}
	dirs = append(dirs, c.Storage.Roots()...)
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return fmt.Errorf("创建目录 %s 失败: %w", d, err)
		}
	}
	return nil
}
