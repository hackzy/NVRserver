// Package deps 管理项目内置的第三方可执行文件（ffmpeg / ffprobe / mediamtx）。
//
// 目标：用户不需要自己装环境。二进制放在项目内的 third_party/<os>-<arch>/ 下，
// 程序启动时自动按「配置显式路径 → 内置目录 → 系统 PATH」的顺序查找；
// 缺失时可用 `nvr-server -fetch-deps` 自动下载对应平台的文件。
package deps

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/ulikunitz/xz"
)

// Version 是内置二进制的版本记录，升级时改这里。
var Version = map[string]string{
	"ffmpeg":   "7.1",
	"ffprobe":  "7.1",
	"mediamtx": "v1.22.1",
}

// PlatformDir 返回当前平台的内置目录名，例如 windows-amd64。
func PlatformDir() string { return runtime.GOOS + "-" + runtime.GOARCH }

// ExeName 补上 Windows 的 .exe 后缀。
func ExeName(name string) string {
	if runtime.GOOS == "windows" && !strings.HasSuffix(strings.ToLower(name), ".exe") {
		return name + ".exe"
	}
	return name
}

// Dir 返回内置二进制目录（不存在也会返回路径）。
func Dir(root string) string { return filepath.Join(root, PlatformDir()) }

// SearchPaths 返回查找顺序：内置目录 → 程序同级 bin/ → 系统 PATH。
func SearchPaths(root, name string) []string {
	exe := ExeName(name)
	out := []string{filepath.Join(Dir(root), exe)}
	if self, err := os.Executable(); err == nil {
		out = append(out, filepath.Join(filepath.Dir(self), exe))
	}
	if p, err := exec.LookPath(exe); err == nil {
		out = append(out, p)
	}
	return out
}

// Resolve 决定最终使用的可执行文件路径。
// configured 为配置文件里的值：含路径分隔符时视为显式指定，优先使用；
// 否则（例如 "ffmpeg"）先找内置副本，再退回 PATH。
func Resolve(root, configured, name string) string {
	if configured != "" && (strings.ContainsAny(configured, `/\`) || strings.Contains(configured, ":")) {
		if st, err := os.Stat(configured); err == nil && !st.IsDir() {
			return configured
		}
	}
	for _, p := range SearchPaths(root, name) {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return configured // 交给 exec 去 PATH 里找，失败时报错更直观
}

// Found 报告某个依赖当前是否能在本机解析到。
func Found(root, configured, name string) (string, bool) {
	p := Resolve(root, configured, name)
	if p == "" {
		return "", false
	}
	if st, err := os.Stat(p); err == nil && !st.IsDir() {
		return p, true
	}
	if lp, err := exec.LookPath(p); err == nil {
		return lp, true
	}
	return p, false
}

type source struct {
	url  string
	kind string // zip / tar.gz / gz（单文件）
}

// sources 按优先级返回某个依赖在当前平台的下载地址。
// 国内访问 GitHub 常被重置，所以 GitHub 走镜像；gyan.dev 可直连。
func sources(name string) ([]source, error) {
	mtxVer := Version["mediamtx"]
	switch name {
	case "mediamtx":
		switch {
		case runtime.GOOS == "windows" && runtime.GOARCH == "amd64":
			f := fmt.Sprintf("mediamtx_%s_windows_amd64.zip", mtxVer)
			return ghMirrors(f, "zip"), nil
		case runtime.GOOS == "linux" && runtime.GOARCH == "amd64":
			f := fmt.Sprintf("mediamtx_%s_linux_amd64.tar.gz", mtxVer)
			return ghMirrors(f, "tar.gz"), nil
		case runtime.GOOS == "linux" && runtime.GOARCH == "arm64":
			f := fmt.Sprintf("mediamtx_%s_linux_arm64.tar.gz", mtxVer)
			return ghMirrors(f, "tar.gz"), nil
		}
	case "ffmpeg", "ffprobe":
		switch {
		case runtime.GOOS == "windows" && runtime.GOARCH == "amd64":
			return []source{
				{"https://www.gyan.dev/ffmpeg/builds/ffmpeg-release-essentials.zip", "zip"},
				{"https://ghfast.top/https://github.com/GyanD/codexffmpeg/releases/download/7.1/ffmpeg-7.1-essentials_build.zip", "zip"},
			}, nil
		case runtime.GOOS == "linux" && (runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64"):
			arch := "linux64"
			if runtime.GOARCH == "arm64" {
				arch = "linuxarm64"
			}
			f := "ffmpeg-master-latest-" + arch + "-gpl.tar.xz"
			return []source{
				{"https://ghfast.top/https://github.com/FFmpeg-Builds/FFmpeg-Builds/releases/download/latest/" + f, "tar.xz"},
				{"https://gh-proxy.com/https://github.com/FFmpeg-Builds/FFmpeg-Builds/releases/download/latest/" + f, "tar.xz"},
			}, nil
		}
	}
	return nil, fmt.Errorf("暂不支持自动下载 %s（%s/%s），请手动放入 %s", name, runtime.GOOS, runtime.GOARCH, Dir("third_party"))
}

func ghMirrors(asset, kind string) []source {
	base := "https://github.com/bluenviron/mediamtx/releases/download/" + Version["mediamtx"] + "/" + asset
	return []source{
		{"https://ghfast.top/" + base, kind},
		{base, kind},
		{"https://gh-proxy.com/" + base, kind},
	}
}

// Fetch 下载并解压指定依赖到 root/<platform>/，返回可执行文件绝对路径。
func Fetch(ctx context.Context, root, name string) (string, error) {
	srcs, err := sources(name)
	if err != nil {
		return "", err
	}
	dir := Dir(root)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp("", "nvr-dep-*")
	if err != nil {
		return "", err
	}
	tmpPath := tmp.Name()
	tmp.Close()
	defer os.Remove(tmpPath)

	var lastErr error
	for _, s := range srcs {
		if err := download(ctx, s.url, tmpPath); err != nil {
			lastErr = err
			continue
		}
		if err := extract(tmpPath, s.kind, dir, name); err != nil {
			lastErr = err
			continue
		}
		out := filepath.Join(dir, ExeName(name))
		if st, err := os.Stat(out); err == nil && st.Size() > 0 {
			_ = os.Chmod(out, 0o755)
			_ = os.WriteFile(filepath.Join(dir, ".version"), []byte(Version[name]), 0o644)
			return out, nil
		}
		lastErr = fmt.Errorf("解压后未找到 %s", ExeName(name))
	}
	if lastErr == nil {
		lastErr = errors.New("没有可用的下载源")
	}
	return "", fmt.Errorf("下载 %s 失败: %w", name, lastErr)
}

func download(ctx context.Context, url, dst string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 nvr-server")
	hc := &http.Client{Timeout: 20 * time.Minute}
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer f.Close()
	n, err := io.Copy(f, resp.Body)
	if err != nil {
		return err
	}
	if n < 1024 {
		return fmt.Errorf("响应过小（%d 字节），可能被拦截", n)
	}
	return nil
}

// extract 从压缩包里挑出目标可执行文件（zip 内可能有多层目录）。
func extract(archivePath, kind, dstDir, name string) error {
	want := ExeName(name)
	switch kind {
	case "zip":
		zr, err := zip.OpenReader(archivePath)
		if err != nil {
			return err
		}
		defer zr.Close()
		for _, f := range zr.File {
			if f.FileInfo().IsDir() || !strings.EqualFold(filepath.Base(f.Name), want) {
				continue
			}
			rc, err := f.Open()
			if err != nil {
				return err
			}
			err = writeFile(filepath.Join(dstDir, want), rc)
			rc.Close()
			return err
		}
		return fmt.Errorf("压缩包内没有 %s", want)
	case "tar.gz", "tar.xz":
		f, err := os.Open(archivePath)
		if err != nil {
			return err
		}
		defer f.Close()
		var r io.Reader = f
		switch kind {
		case "tar.gz":
			gr, err := gzip.NewReader(f)
			if err != nil {
				return err
			}
			defer gr.Close()
			r = gr
		case "tar.xz":
			xr, err := xz.NewReader(f)
			if err != nil {
				return err
			}
			r = xr
		}
		tr := tar.NewReader(r)
		for {
			h, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return err
			}
			if h.Typeflag != tar.TypeReg || !strings.EqualFold(filepath.Base(h.Name), want) {
				continue
			}
			return writeFile(filepath.Join(dstDir, want), tr)
		}
		return fmt.Errorf("压缩包内没有 %s", want)
	case "gz":
		f, err := os.Open(archivePath)
		if err != nil {
			return err
		}
		defer f.Close()
		gr, err := gzip.NewReader(f)
		if err != nil {
			return err
		}
		defer gr.Close()
		return writeFile(filepath.Join(dstDir, want), gr)
	}
	return fmt.Errorf("未知压缩格式 %s", kind)
}

func writeFile(dst string, r io.Reader) error {
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(f, r)
	return err
}

// Needed 返回项目运行所需的全部依赖名。
func Needed() []string { return []string{"ffmpeg", "ffprobe", "mediamtx"} }