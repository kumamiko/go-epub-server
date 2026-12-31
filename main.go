package main

import (
	"context"
	"embed"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"go-epub/internal/server"
)

// 前端构建产物直接嵌入二进制
//
//go:embed all:web/dist
var webDist embed.FS

var (
	version = "1.10.0"
	commit  = "dev"
	buildAt = "unknown"
)

func main() {
	log.SetFlags(log.Ltime)
	log.SetPrefix("[go-epub] ")

	var (
		addr     = flag.String("addr", ":8420", "默认允许本机和内网直连。仅本机可用 127.0.0.1:8420。显式指定时按地址监听，不额外限制来源")
		dataDir  = flag.String("data", "", "数据目录（默认：可执行文件同级的 data 目录）")
		cacheMB  = flag.Int("cache", 12, "章节正文缓存上限（MB），0 关闭缓存")
		memLimit = flag.Int("memlimit", 0, "Go 软内存上限（MB），0 表示交给运行时自动决定")
		showVer  = flag.Bool("version", false, "打印版本信息")
	)
	flag.Parse()

	if *showVer {
		fmt.Printf("go-epub %s (commit %s, built %s)\n", version, commit, buildAt)
		return
	}

	if *memLimit > 0 {
		debug.SetMemoryLimit(int64(*memLimit) << 20)
	}

	dir, err := resolveDataDir(*dataDir)
	if err != nil {
		log.Fatalf("数据目录不可用: %v", err)
	}

	srv, err := server.New(server.Options{
		DataDir:    dir,
		Assets:     webDist,
		Version:    version,
		CacheBytes: *cacheMB << 20,
	})
	if err != nil {
		log.Fatalf("启动失败: %v", err)
	}
	defer srv.Close()

	// 默认启用局域网。显式 -addr 保留之前版本的监听语义，兼容已有部署。
	defaultLAN := true
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "addr" {
			defaultLAN = false
		}
	})
	handler := srv.Handler()
	if defaultLAN {
		handler = localNetworkOnly(handler)
	}

	httpServer := &http.Server{
		Addr:              *addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       90 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatalf("端口监听失败: %v", err)
	}

	printBanner(ln.Addr().(*net.TCPAddr), dir, defaultLAN)

	errCh := make(chan error, 1)
	go func() {
		if err := httpServer.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)

	select {
	case err := <-errCh:
		log.Fatalf("服务异常退出: %v", err)
	case <-sig:
		log.Println("正在关闭服务…")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(ctx); err != nil {
			log.Printf("关闭超时: %v", err)
		}
	}
	log.Println("已退出")
}

// resolveDataDir 决定数据目录：优先命令行/环境变量，其次可执行文件同级 data，最后用户配置目录
func resolveDataDir(flagValue string) (string, error) {
	if flagValue != "" {
		return prepareDir(flagValue)
	}
	if env := os.Getenv("GO_EPUB_DATA"); env != "" {
		return prepareDir(env)
	}

	candidates := make([]string, 0, 3)
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), "data"))
	}
	if cfg, err := os.UserConfigDir(); err == nil {
		candidates = append(candidates, filepath.Join(cfg, "go-epub"))
	}
	candidates = append(candidates, "data")

	var lastErr error
	for _, dir := range candidates {
		if d, err := prepareDir(dir); err == nil {
			return d, nil
		} else {
			lastErr = err
		}
	}
	return "", lastErr
}

// prepareDir 创建目录并验证写入权限
func prepareDir(dir string) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	probe, err := os.CreateTemp(dir, ".write-test-*")
	if err != nil {
		return "", err
	}
	_ = probe.Close()
	_ = os.Remove(probe.Name())
	abs, err := filepath.Abs(dir)
	if err != nil {
		return dir, nil
	}
	return abs, nil
}

// 仅检查直连对端，不根据可由请求方填写的转发头判断来源。
func localNetworkOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		peer, err := netip.ParseAddrPort(r.RemoteAddr)
		if err != nil || !isLocalAddress(peer.Addr()) {
			http.Error(w, "仅允许本机和内网访问", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isLocalAddress(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
}

func printBanner(addr *net.TCPAddr, dataDir string, defaultLAN bool) {
	port := addr.Port
	line := strings.Repeat("─", 46)
	fmt.Printf("\n  go-epub %s  ·  EPUB 书库与阅读服务\n  %s\n", version, line)
	if !addr.IP.IsUnspecified() {
		fmt.Printf("  访问地址   http://%s\n", addr.String())
	} else {
		fmt.Printf("  本机访问   http://127.0.0.1:%d\n", port)
		ips := lanIPs(defaultLAN)
		for _, ip := range ips {
			fmt.Printf("  局域网     http://%s\n", (&net.TCPAddr{IP: ip, Port: port}).String())
		}
		if len(ips) == 0 {
			fmt.Printf("  局域网     暂未检测到内网地址，联网后可用本机的局域网 IP 和端口 %d 访问\n", port)
		}
	}
	fmt.Printf("  数据目录   %s\n", dataDir)
	fmt.Printf("  数据库     %s\n", filepath.Join(dataDir, "go-epub.db"))
	fmt.Printf("  %s\n\n", line)
}

func lanIPs(defaultLAN bool) []net.IP {
	var out []net.IP
	ifaces, err := net.Interfaces()
	if err != nil {
		return out
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipnet, ok := a.(*net.IPNet)
			if !ok || ipnet.IP.IsLoopback() {
				continue
			}
			ip, ok := netip.AddrFromSlice(ipnet.IP)
			if !ok || (defaultLAN && !isLocalAddress(ip)) {
				continue
			}
			// 不展示需要设备特定接口编号的 IPv6 链路本地地址。
			if ip.Unmap().Is4() || ip.IsPrivate() {
				out = append(out, ipnet.IP)
			}
		}
	}
	return out
}
