package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"
)

// 配置结构
type Config struct {
	SupabaseURL     string `json:"supabase_url"`
	SupabaseKey     string `json:"supabase_key"`
	TableName       string `json:"table_name"`
	IntervalMinutes int    `json:"interval_minutes"`
	ClipboardDelay  int    `json:"clipboard_delay_seconds"`
}

// 默认配置
const (
	DefaultInterval   = 10 // 分钟
	DefaultDelay      = 5  // 秒
	TaskName          = "IpSyncUploader"
	ConfigFile        = "config.json"
)

var config *Config

func main() {
	// 加载配置
	var err error
	config, err = loadConfig()
	if err != nil {
		fmt.Fprintf(os.Stderr, "加载配置失败：%v\n", err)
		os.Exit(1)
	}

	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "get":
			runGetMode()
		case "install":
			installAsTask()
		case "uninstall":
			uninstallTask()
		case "help":
			printUsage()
		default:
			fmt.Printf("未知参数：%s\n\n", os.Args[1])
			printUsage()
			os.Exit(1)
		}
	} else {
		runUploadMode()
	}
}

// 加载配置文件
func loadConfig() (*Config, error) {
	data, err := os.ReadFile(ConfigFile)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("配置文件 %s 不存在", ConfigFile)
		}
		return nil, fmt.Errorf("读取配置文件失败：%v", err)
	}

	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("解析配置文件失败：%v", err)
	}

	if cfg.SupabaseURL == "" || cfg.SupabaseKey == "" {
		return nil, fmt.Errorf("配置文件中缺少 supabase_url 或 supabase_key")
	}

	if cfg.TableName == "" {
		cfg.TableName = "ip_addresses"
	}

	if cfg.IntervalMinutes <= 0 {
		cfg.IntervalMinutes = DefaultInterval
	}

	if cfg.ClipboardDelay <= 0 {
		cfg.ClipboardDelay = DefaultDelay
	}

	return &cfg, nil
}

// 上传模式：后台持续运行
func runUploadMode() {
	fmt.Println("=== IP 同步上传服务 ===")
	fmt.Printf("上传间隔：%d 分钟\n", config.IntervalMinutes)
	fmt.Println("按 Ctrl+C 停止服务\n")

	interval := time.Duration(config.IntervalMinutes) * time.Minute

	// 立即执行一次
	uploadOnce()

	// 定时执行
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for range ticker.C {
		uploadOnce()
	}
}

// 执行一次上传
func uploadOnce() {
	ip, err := getWiFiIP()
	if err != nil {
		fmt.Printf("[%s] 获取 IP 失败：%v\n", time.Now().Format("2006-01-02 15:04:05"), err)
		return
	}

	// 先删除旧记录，再插入新记录（只保留最新一条）
	if err := deleteAllRecords(); err != nil {
		fmt.Printf("[%s] 删除旧记录失败：%v\n", time.Now().Format("2006-01-02 15:04:05"), err)
		return
	}

	if err := uploadIP(ip); err != nil {
		fmt.Printf("[%s] 上传失败：%v\n", time.Now().Format("2006-01-02 15:04:05"), err)
		return
	}

	fmt.Printf("[%s] IP 已上传：%s\n", time.Now().Format("2006-01-02 15:04:05"), ip)
}

// 获取模式：读取 IP 并复制到剪贴板
func runGetMode() {
	ip, err := getLatestIP()
	if err != nil {
		fmt.Fprintf(os.Stderr, "获取 IP 失败：%v\n", err)
		os.Exit(1)
	}

	if err := copyToClipboard(ip); err != nil {
		fmt.Fprintf(os.Stderr, "复制到剪贴板失败：%v\n", err)
		os.Exit(1)
	}

	fmt.Printf("IP 地址已复制到剪贴板：%s\n", ip)
	fmt.Printf("%d 秒后自动关闭...\n", config.ClipboardDelay)

	time.Sleep(time.Duration(config.ClipboardDelay) * time.Second)
}

// 获取 WiFi IP 地址
func getWiFiIP() (string, error) {
	cmd := exec.Command("ipconfig")
	output, err := cmd.Output()
	if err != nil {
		return "", err
	}

	lines := strings.Split(string(output), "\n")
	inWlan := false

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)

		// 检测 WLAN 适配器
		if strings.Contains(line, "WLAN") || strings.Contains(line, "Wireless") {
			inWlan = true
		}

		// 获取 IPv4 地址
		if inWlan && strings.Contains(line, "IPv4") {
			parts := strings.SplitN(line, ":", 2)
			if len(parts) == 2 {
				ip := strings.TrimSpace(parts[1])
				// 去掉括号注释
				if idx := strings.Index(ip, "("); idx > 0 {
					ip = ip[:idx]
				}
				ip = strings.TrimSpace(ip)
				if ip != "" && !strings.HasPrefix(ip, "127.") {
					return ip, nil
				}
			}
		}

		// 遇到其他适配器重置
		if strings.HasPrefix(trimmed, "Ethernet") || strings.HasPrefix(trimmed, "Unknown") {
			inWlan = false
		}
	}

	// 备用：获取第一个非本地 IPv4
	for _, line := range lines {
		if strings.Contains(line, "IPv4") && !strings.Contains(line, "127.0.0.1") {
			parts := strings.SplitN(line, ":", 2)
			if len(parts) == 2 {
				ip := strings.TrimSpace(parts[1])
				if idx := strings.Index(ip, "("); idx > 0 {
					ip = ip[:idx]
				}
				ip = strings.TrimSpace(ip)
				if ip != "" {
					return ip, nil
				}
			}
		}
	}

	return "", fmt.Errorf("未找到 IP 地址")
}

// 上传 IP 到 Supabase
func uploadIP(ip string) error {
	url := fmt.Sprintf("%s/rest/v1/%s", config.SupabaseURL, config.TableName)
	payload := fmt.Sprintf(`{"ip_address":"%s"}`, ip)

	req, err := http.NewRequest("POST", url, strings.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("apikey", config.SupabaseKey)
	req.Header.Set("Authorization", "Bearer "+config.SupabaseKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Prefer", "return=minimal")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("API 返回错误状态码：%d", resp.StatusCode)
	}

	return nil
}

// 删除所有记录
func deleteAllRecords() error {
	url := fmt.Sprintf("%s/rest/v1/%s", config.SupabaseURL, config.TableName)

	req, err := http.NewRequest("DELETE", url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("apikey", config.SupabaseKey)
	req.Header.Set("Authorization", "Bearer "+config.SupabaseKey)
	req.Header.Set("Prefer", "return=minimal")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("API 返回错误状态码：%d", resp.StatusCode)
	}

	return nil
}

// 获取最新 IP
func getLatestIP() (string, error) {
	url := fmt.Sprintf("%s/rest/v1/%s?select=*&order=created_at.desc&limit=1", config.SupabaseURL, config.TableName)

	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("apikey", config.SupabaseKey)
	req.Header.Set("Authorization", "Bearer "+config.SupabaseKey)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("API 返回错误状态码：%d", resp.StatusCode)
	}

	var results []struct {
		ID        int    `json:"id"`
		IPAddress string `json:"ip_address"`
		CreatedAt string `json:"created_at"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&results); err != nil {
		return "", err
	}

	if len(results) == 0 {
		return "", fmt.Errorf("数据库中没有 IP 记录")
	}

	return results[0].IPAddress, nil
}

// 复制到剪贴板
func copyToClipboard(text string) error {
	cmd := exec.Command("powershell", "-Command", fmt.Sprintf("Set-Clipboard '%s'", text))
	return cmd.Run()
}

// 打印使用说明
func printUsage() {
	fmt.Println("IP 同步工具 - 校园网远程桌面 IP 同步")
	fmt.Println()
	fmt.Println("用法:")
	fmt.Println("  ipsync          后台运行，每 10 分钟上传本机 IP 到 Supabase")
	fmt.Println("  ipsync get      从 Supabase 获取 IP 并复制到剪贴板")
	fmt.Println("  ipsync install  安装为 Windows 计划任务（开机自启，崩溃重启）")
	fmt.Println("  ipsync uninstall 删除计划任务")
	fmt.Println("  ipsync help     显示此帮助信息")
	fmt.Println()
	fmt.Println("配置文件：config.json")
	fmt.Println(`  {
    "supabase_url": "https://xxx.supabase.co",
    "supabase_key": "your_anon_key",
    "table_name": "ip_addresses",
    "interval_minutes": 10,
    "clipboard_delay_seconds": 5
  }`)
}

// 安装为计划任务
func installAsTask() {
	exePath, err := os.Executable()
	if err != nil {
		fmt.Fprintf(os.Stderr, "获取程序路径失败：%v\n", err)
		os.Exit(1)
	}

	// 先删除已有任务（避免冲突）
	exec.Command("schtasks", "/Delete", "/TN", TaskName, "/F").Run()

	// 创建计划任务：开机登录后启动
	cmd := exec.Command("schtasks", "/Create", "/TN", TaskName,
		"/TR", fmt.Sprintf("\"%s\"", exePath),
		"/SC", "ONLOGON",
		"/RL", "HIGHEST",
		"/F")
	output, err := cmd.CombinedOutput()
	if err != nil {
		fmt.Fprintf(os.Stderr, "创建计划任务失败：%v\n输出：%s\n", err, string(output))
		os.Exit(1)
	}

	fmt.Println("✓ 已安装为计划任务 '", TaskName, "'")
	fmt.Println("  - 开机登录后 10 秒自动启动")
	fmt.Println("  - 以最高权限运行")
	fmt.Println()
	fmt.Println("管理命令:")
	fmt.Println("  schtasks /Delete /TN", TaskName, " - 删除任务")
	fmt.Println("  schtasks /Run /TN", TaskName, "    - 手动运行")
	fmt.Println("  schtasks /End /TN", TaskName, "    - 停止任务")
}

// 删除计划任务
func uninstallTask() {
	cmd := exec.Command("schtasks", "/Delete", "/TN", TaskName, "/F")
	output, err := cmd.CombinedOutput()
	if err != nil {
		fmt.Fprintf(os.Stderr, "删除任务失败：%v\n输出：%s\n", err, string(output))
		os.Exit(1)
	}
	fmt.Println("✓ 已删除计划任务 '", TaskName, "'")
}
