package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xbajiu/CloudFastDDNS/internal/cfst"
	"github.com/xbajiu/CloudFastDDNS/internal/config"
	"github.com/xbajiu/CloudFastDDNS/internal/cron"
	"github.com/xbajiu/CloudFastDDNS/internal/dns"
	"github.com/xbajiu/CloudFastDDNS/internal/hosts"
	"github.com/xbajiu/CloudFastDDNS/internal/push"
)

// StatusPayload matches /api/status JSON schema consumed by the Web UI.
type StatusPayload struct {
	Status       string  `json:"status"`
	Running      bool    `json:"running"`
	Phase        string  `json:"phase"`
	PID          *int    `json:"pid"`
	StartTime    *string `json:"start_time"`
	EndTime      *string `json:"end_time"`
	Duration     int64   `json:"duration"`
	LastExitCode *int    `json:"last_exit_code"`
	Initialized  bool    `json:"initialized"`
	CFSTReady    bool    `json:"cfst_ready"`
	Proxy        string  `json:"proxy"`
	ConfigPath   string  `json:"config_path"`
	DataDir      string  `json:"data_dir"`
	Platform     string  `json:"platform"`
	Version      string  `json:"version"`
	AutoRun      bool    `json:"auto_run"`
	Timing       string  `json:"timing"`
	NextRun      *string `json:"next_run,omitempty"`
}

// Engine coordinates task execution, live logs, cron scheduling, and runtime state.
type Engine struct {
	dataDir string
	version string
	runLog  string
	baseCtx context.Context

	mu                     sync.Mutex
	status                 string
	phase                  string
	running                bool
	startTime              *time.Time
	endTime                *time.Time
	lastExitCode           *int
	cancel                 context.CancelFunc
	logLines               []string
	transientLine          string
	maxLogLines            int
	lastStdoutProgressTS   time.Time
	lastStdoutProgressText string
	cfstStage              string

	scheduler *cron.Scheduler
}

// NewEngine creates an Engine rooted at dataDir and loads persisted run logs.
func NewEngine(baseCtx context.Context, dataDir, version string) *Engine {
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	if version == "" {
		version = "dev"
	}
	e := &Engine{
		dataDir:     dataDir,
		version:     version,
		runLog:      filepath.Join(dataDir, "run.log"),
		baseCtx:     baseCtx,
		status:      "idle",
		phase:       "空闲待命",
		maxLogLines: 1500,
	}
	e.loadExistingLogs()
	e.scheduler = cron.NewScheduler(func(trigger string) {
		_, _ = e.Start(trigger)
	})
	if cfg, err := config.Load(config.ConfigPath(dataDir)); err == nil {
		_ = e.UpdateSchedule(cfg)
	}
	return e
}

// DataDir returns the engine's configured data directory.
func (e *Engine) DataDir() string {
	return e.dataDir
}

// StartScheduler runs the built-in cron scheduler loop until ctx is canceled.
func (e *Engine) StartScheduler(ctx context.Context) {
	go e.scheduler.Start(ctx)
}

// UpdateSchedule updates the in-process cron schedule from cfg.
func (e *Engine) UpdateSchedule(cfg config.Config) error {
	enabled := strings.EqualFold(cfg.AUTO_RUN, "true")
	return e.scheduler.Update(enabled, cfg.TIMING)
}

// InitOnStartupAsync initializes cfst in the background on startup when not yet installed.
func (e *Engine) InitOnStartupAsync() {
	if cfst.IsInitialized(e.dataDir) && cfst.IsReady(e.dataDir) {
		return
	}

	e.mu.Lock()
	if e.running {
		e.mu.Unlock()
		return
	}
	now := time.Now()
	ctx, cancel := context.WithCancel(e.baseCtx)
	e.running = true
	e.status = "running"
	e.phase = "正在初始化环境与组件..."
	e.startTime = &now
	e.endTime = nil
	e.transientLine = ""
	e.lastStdoutProgressText = ""
	e.lastStdoutProgressTS = time.Time{}
	e.cfstStage = ""
	e.cancel = cancel
	e.mu.Unlock()

	go func() {
		defer cancel()
		e.appendLog(fmt.Sprintf("[%s] >>> 首次部署初始化 <<<", time.Now().Format("2006-01-02 15:04:05")))

		cfg, _ := config.Load(config.ConfigPath(e.dataDir))
		err := cfst.EnsureInstalled(ctx, e.dataDir, cfg.PROXY, e.appendLog)

		endNow := time.Now()
		exitCode := 0
		if err != nil {
			exitCode = 1
			e.appendLog("[错误] 初始化 cfst 组件失败: " + err.Error())
		}

		e.mu.Lock()
		e.running = false
		e.cancel = nil
		e.endTime = &endNow
		e.lastExitCode = &exitCode
		e.transientLine = ""
		e.cfstStage = ""
		if e.status == "stopped" || ctx.Err() != nil {
			e.status = "stopped"
			e.phase = "已手动终止运行"
		} else if err != nil {
			e.status = "error"
			e.phase = "初始化失败，请检查代理或网络"
		} else {
			e.status = "idle"
			e.phase = "组件初始化完成，空闲待命"
		}
		e.mu.Unlock()
	}()
}

// Start launches a speedtest + DDNS task in the background if none is currently active.
func (e *Engine) Start(trigger string) (bool, string) {
	if trigger == "" {
		trigger = "手动触发"
	}

	e.mu.Lock()
	if e.running {
		e.mu.Unlock()
		return false, "优选任务正在运行中，请勿重复启动"
	}
	now := time.Now()
	ctx, cancel := context.WithCancel(e.baseCtx)
	e.running = true
	e.status = "running"
	e.phase = "正在启动优选任务..."
	e.startTime = &now
	e.endTime = nil
	e.transientLine = ""
	e.lastStdoutProgressText = ""
	e.lastStdoutProgressTS = time.Time{}
	e.cfstStage = ""
	e.cancel = cancel
	e.mu.Unlock()

	e.appendLog(fmt.Sprintf("[%s] >>> 开始运行 (%s) <<<", now.Format("2006-01-02 15:04:05"), trigger))

	go func() {
		defer cancel()
		err := e.executeTask(ctx)
		e.finishTask(ctx, err)
	}()
	return true, "任务已开始运行"
}

// RunOnce runs a single speedtest + DDNS cycle synchronously (used by CLI --run-once).
func (e *Engine) RunOnce(ctx context.Context, trigger string) error {
	if trigger == "" {
		trigger = "CLI单次运行"
	}

	e.mu.Lock()
	if e.running {
		e.mu.Unlock()
		return fmt.Errorf("优选任务正在运行中")
	}
	now := time.Now()
	runCtx, cancel := context.WithCancel(ctx)
	e.running = true
	e.status = "running"
	e.phase = "正在启动优选任务..."
	e.startTime = &now
	e.endTime = nil
	e.transientLine = ""
	e.cancel = cancel
	e.mu.Unlock()
	defer cancel()

	e.appendLog(fmt.Sprintf("[%s] >>> 开始运行 (%s) <<<", now.Format("2006-01-02 15:04:05"), trigger))
	err := e.executeTask(runCtx)
	e.finishTask(runCtx, err)
	return err
}

func (e *Engine) finishTask(ctx context.Context, err error) {
	e.commitTransientProgress()
	endNow := time.Now()
	exitCode := 0
	if err != nil {
		exitCode = 1
	}

	e.mu.Lock()
	wasStopped := e.status == "stopped" || ctx.Err() != nil
	e.running = false
	e.cancel = nil
	e.endTime = &endNow
	e.lastExitCode = &exitCode
	e.transientLine = ""
	e.cfstStage = ""
	switch {
	case wasStopped:
		e.status = "stopped"
		e.phase = "已手动终止运行"
	case err == nil:
		e.status = "idle"
		e.phase = "上次运行已完成"
	default:
		e.status = "error"
		e.phase = "运行异常退出 (代码: 1)"
	}
	e.mu.Unlock()

	if !wasStopped && err == nil {
		e.appendLog(fmt.Sprintf("[%s] >>> 任务执行完成 <<<", endNow.Format("2006-01-02 15:04:05")))
	}
}

// Stop cancels the active task if one is running.
func (e *Engine) Stop() (bool, string) {
	e.mu.Lock()
	if !e.running || e.cancel == nil {
		e.status = "idle"
		e.phase = "空闲待命"
		e.mu.Unlock()
		return false, "当前没有正在运行的任务"
	}
	e.status = "stopped"
	e.phase = "正在终止运行..."
	cancel := e.cancel
	e.mu.Unlock()

	cancel()
	e.appendLog(fmt.Sprintf("[%s] [停止] 用户已手动终止运行任务", time.Now().Format("2006-01-02 15:04:05")))

	e.mu.Lock()
	now := time.Now()
	e.endTime = &now
	e.phase = "已手动终止运行"
	e.transientLine = ""
	e.cfstStage = ""
	e.mu.Unlock()
	return true, "已停止运行任务"
}

// ClearLogs clears both in-memory logs and the persisted run.log file.
func (e *Engine) ClearLogs() {
	e.mu.Lock()
	e.logLines = nil
	e.transientLine = ""
	e.lastStdoutProgressText = ""
	e.cfstStage = ""
	_ = os.WriteFile(e.runLog, []byte(""), 0644)
	e.mu.Unlock()
}

// GetLogs returns a snapshot of current log lines plus any active transient progress line.
func (e *Engine) GetLogs() []string {
	e.mu.Lock()
	defer e.mu.Unlock()

	out := make([]string, len(e.logLines))
	copy(out, e.logLines)
	if e.running && e.transientLine != "" {
		out = append(out, e.transientLine)
	}
	return out
}

// GetResults reads the latest speedtest result.csv items.
func (e *Engine) GetResults() cfst.ResultsResponse {
	return cfst.ReadResults(e.dataDir)
}

// GetStatus returns a StatusPayload snapshot for the Web UI.
func (e *Engine) GetStatus() StatusPayload {
	e.mu.Lock()
	running := e.running
	status := e.status
	if running {
		status = "running"
	}
	phase := e.phase
	var pidPtr *int
	if running {
		pid := os.Getpid()
		pidPtr = &pid
	}
	var startStr, endStr *string
	var duration int64
	if e.startTime != nil {
		s := e.startTime.Format("2006-01-02 15:04:05")
		startStr = &s
		endT := *e.startTime
		if running {
			endT = time.Now()
		} else if e.endTime != nil {
			endT = *e.endTime
		}
		d := int64(endT.Sub(*e.startTime).Seconds())
		if d > 0 {
			duration = d
		}
	}
	if e.endTime != nil {
		s := e.endTime.Format("2006-01-02 15:04:05")
		endStr = &s
	}
	lastExit := e.lastExitCode
	e.mu.Unlock()

	cfgPath := config.ConfigPath(e.dataDir)
	cfg, _ := config.Load(cfgPath)

	var nextRunStr *string
	if next := e.scheduler.NextRun(); next != nil {
		s := next.Format("2006-01-02 15:04:05")
		nextRunStr = &s
	}

	return StatusPayload{
		Status:       status,
		Running:      running,
		Phase:        phase,
		PID:          pidPtr,
		StartTime:    startStr,
		EndTime:      endStr,
		Duration:     duration,
		LastExitCode: lastExit,
		Initialized:  cfst.IsInitialized(e.dataDir),
		CFSTReady:    cfst.IsReady(e.dataDir),
		Proxy:        cfg.PROXY,
		ConfigPath:   cfgPath,
		DataDir:      e.dataDir,
		Platform:     runtime.GOOS + "/" + runtime.GOARCH,
		Version:      e.version,
		AutoRun:      strings.EqualFold(cfg.AUTO_RUN, "true"),
		Timing:       cfg.TIMING,
		NextRun:      nextRunStr,
	}
}

func (e *Engine) setPhase(phase string) {
	e.mu.Lock()
	e.phase = phase
	e.mu.Unlock()
}

func (e *Engine) loadExistingLogs() {
	raw, err := os.ReadFile(e.runLog)
	if err != nil {
		return
	}
	var cleaned []string
	for _, line := range strings.Split(string(raw), "\n") {
		s := cfst.SanitizeLine(line)
		if s != "" && (len(cleaned) == 0 || cleaned[len(cleaned)-1] != s) {
			cleaned = append(cleaned, s)
		}
	}
	if len(cleaned) > e.maxLogLines {
		cleaned = cleaned[len(cleaned)-e.maxLogLines:]
	}
	e.logLines = cleaned
	var body string
	if len(cleaned) > 0 {
		body = strings.Join(cleaned, "\n") + "\n"
	}
	_ = os.WriteFile(e.runLog, []byte(body), 0644)
}

func (e *Engine) writeLogLine(clean string) {
	_ = os.MkdirAll(e.dataDir, 0755)
	f, err := os.OpenFile(e.runLog, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return
	}
	_, _ = f.WriteString(clean + "\n")
	_ = f.Close()
}

func (e *Engine) commitTransientProgress() {
	var lineToLog string
	shouldPrint := false

	e.mu.Lock()
	if e.transientLine != "" {
		lineToLog = e.transientLine
		e.transientLine = ""
		e.cfstStage = ""
		if len(e.logLines) == 0 || e.logLines[len(e.logLines)-1] != lineToLog {
			e.logLines = append(e.logLines, lineToLog)
			if len(e.logLines) > e.maxLogLines {
				e.logLines = e.logLines[len(e.logLines)-e.maxLogLines:]
			}
			e.writeLogLine(lineToLog)
			shouldPrint = lineToLog != e.lastStdoutProgressText
			if shouldPrint {
				e.lastStdoutProgressText = lineToLog
				e.lastStdoutProgressTS = time.Now()
			}
		}
	}
	e.mu.Unlock()

	if shouldPrint && lineToLog != "" {
		fmt.Println(lineToLog)
	}
}

func (e *Engine) appendLog(line string) {
	clean := cfst.SanitizeLine(line)
	if clean == "" {
		return
	}
	isProgress := strings.HasPrefix(clean, "[测速进度]")
	if !isProgress {
		e.commitTransientProgress()
	}

	shouldPrint := true
	e.mu.Lock()
	if isProgress {
		e.transientLine = ""
		e.cfstStage = ""
	}
	if len(e.logLines) > 0 && e.logLines[len(e.logLines)-1] == clean {
		e.mu.Unlock()
		return
	}
	e.logLines = append(e.logLines, clean)
	if len(e.logLines) > e.maxLogLines {
		e.logLines = e.logLines[len(e.logLines)-e.maxLogLines:]
	}
	e.detectPhaseLocked(clean)
	e.writeLogLine(clean)
	if isProgress {
		shouldPrint = clean != e.lastStdoutProgressText
		if shouldPrint {
			e.lastStdoutProgressText = clean
			e.lastStdoutProgressTS = time.Now()
		}
	}
	e.mu.Unlock()

	if shouldPrint {
		fmt.Println(clean)
	}
}

func (e *Engine) updateProgress(progressText, phaseText, stage string) {
	now := time.Now()
	var shouldPrint bool

	e.mu.Lock()
	prevTransient := e.transientLine
	e.transientLine = progressText
	e.phase = phaseText
	if stage != "" {
		e.cfstStage = stage
	}
	changed := progressText != e.lastStdoutProgressText
	elapsed := now.Sub(e.lastStdoutProgressTS)
	isComplete := strings.Contains(progressText, "(100%)")
	shouldPrint = (changed && (isComplete || elapsed >= 1500*time.Millisecond)) ||
		(!changed && prevTransient != "" && elapsed >= 20*time.Second)
	if shouldPrint {
		e.lastStdoutProgressTS = now
		e.lastStdoutProgressText = progressText
	}
	e.mu.Unlock()

	if shouldPrint {
		fmt.Println(progressText)
	}
}

func (e *Engine) detectPhaseLocked(line string) {
	switch {
	case strings.Contains(line, "首次部署初始化") || strings.Contains(line, "正在下载:"):
		e.phase = "正在初始化环境与组件..."
	case strings.Contains(line, "实测复检现役"):
		e.phase = "正在复检现役 DNS 解析 IP..."
	case strings.Contains(line, "反向代理列表"):
		e.phase = "正在更新反代 IP 列表..."
	case strings.Contains(line, "开始延迟测速"):
		e.phase = "正在执行延迟测速..."
		e.cfstStage = "latency"
	case strings.Contains(line, "开始下载测速"):
		e.phase = "正在执行下载测速..."
		e.cfstStage = "download"
	case strings.Contains(line, "正在更新域名") || strings.Contains(line, "成功指向IP地址") || strings.Contains(line, "更新成功") || strings.Contains(line, "已成功"):
		e.phase = "正在同步更新 DNS 解析记录..."
		e.cfstStage = ""
	case strings.Contains(line, "推送"):
		e.phase = "正在发送消息推送通知..."
		e.cfstStage = ""
	case strings.Contains(line, "测速完毕"):
		e.phase = "测速完成，准备更新解析..."
		e.cfstStage = ""
	}
}

func (e *Engine) executeTask(ctx context.Context) error {
	var informBuf []string
	logInform := func(msg string) {
		e.appendLog(msg)
		informBuf = append(informBuf, msg)
	}
	sendInformPush := func() {
		if len(informBuf) == 0 || ctx.Err() != nil {
			return
		}
		e.setPhase("正在发送消息推送通知...")
		cfg, _ := config.Load(config.ConfigPath(e.dataDir))
		push.SendAll(ctx, cfg, strings.Join(informBuf, "\n"), e.appendLog)
	}

	cfg, err := config.Load(config.ConfigPath(e.dataDir))
	if err != nil {
		logInform("[错误] " + err.Error())
		sendInformPush()
		return err
	}

	if err := cfst.EnsureInstalled(ctx, e.dataDir, cfg.PROXY, e.appendLog); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		logInform("[错误] " + err.Error())
		sendInformPush()
		return err
	}

	ipToCF := cfg.APIKey != ""
	ipToHosts := strings.EqualFold(cfg.IP_TO_HOSTS, "true")

	if !ipToCF && !ipToHosts {
		logInform("未填写 Cloudflare Global API Key（且未开启更新 hosts）！！！")
		sendInformPush()
		return fmt.Errorf("未填写 Cloudflare Global API Key")
	}
	e.appendLog("配置获取成功！")

	if len(cfg.Hostname) == 0 {
		logInform("[错误] 未配置任何需要 DDNS 的域名 (hostname 为空)，请先在配置中添加域名！")
		sendInformPush()
		return fmt.Errorf("hostname 为空")
	}

	multiIP := strings.EqualFold(cfg.MULTI_IP, "true")
	multiIPNum := 3
	if parsed, convErr := strconv.Atoi(strings.TrimSpace(cfg.MULTI_IP_NUM)); convErr == nil && parsed >= 1 {
		multiIPNum = parsed
	}

	minDN := len(cfg.Hostname)
	if multiIP {
		minDN = multiIPNum
	}

	var cfClient *dns.CloudflareClient
	if multiIP {
		e.appendLog(fmt.Sprintf("DNS服务商: Cloudflare (工作模式: 一个域名多个IP，每域名 %d 个IP)", multiIPNum))
	} else {
		e.appendLog("DNS服务商: Cloudflare (工作模式: 一个域名单IP)")
	}
	if ipToCF {
		e.setPhase("正在验证 Cloudflare 账号...")
		cfClient = dns.NewCloudflareClient(cfg.XEmail, cfg.APIKey)
		if err := cfClient.VerifyAccount(ctx, cfg.Hostname[0]); err != nil {
			logInform(err.Error())
			sendInformPush()
			return err
		}
		e.appendLog("Cloudflare 账号及域名空间验证成功")
	} else {
		e.appendLog("未配置 Cloudflare 账号")
	}

	smartMode := cfg.SMART_SWITCH
	thresholdPct := parseNonNegFloat(cfg.SWITCH_THRESHOLD, 20)
	keepSpeedMin := parseNonNegFloat(cfg.KEEP_SPEED_MIN, 0)
	minSpeedSL := parseNonNegFloat(cfg.CFST_SL, 0)
	wantV6 := (cfg.IP_PR_IP == "" || cfg.IP_PR_IP == "0") && strings.EqualFold(strings.TrimSpace(cfg.IP_ADDR), "ipv6")
	wantRecType := "A"
	if wantV6 {
		wantRecType = "AAAA"
	}

	hist := loadAppliedHistory(e.dataDir)
	recheckMap := make(map[string]domainRecheck, len(cfg.Hostname))

	if smartMode == "recheck" {
		e.appendLog(fmt.Sprintf("[智能防抖] 已启用现役 IP 实测复检模式 (切换提升阈值: +%.1f%%, 免测速保底: %.1f MB/s)", thresholdPct, keepSpeedMin))
		activeByDomain := make(map[string][]string, len(cfg.Hostname))
		var allActiveIPs []string
		seenActive := make(map[string]struct{})

		for _, h := range cfg.Hostname {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			var domIPs []string
			if ipToCF && cfClient != nil {
				if zid, zErr := cfClient.ResolveZoneID(ctx, h); zErr == nil {
					if recs, lErr := cfClient.ListRecords(ctx, zid, h); lErr == nil {
						for _, r := range recs {
							if r.Type == wantRecType && strings.TrimSpace(r.Content) != "" {
								domIPs = append(domIPs, strings.TrimSpace(r.Content))
							}
						}
					}
				}
			} else if prev, ok := hist.Domains[h]; ok {
				domIPs = append(domIPs, prev.IPs...)
			}
			activeByDomain[h] = domIPs
			for _, ip := range domIPs {
				cip := canonicalIP(ip)
				if _, dup := seenActive[cip]; !dup {
					seenActive[cip] = struct{}{}
					allActiveIPs = append(allActiveIPs, ip)
				}
			}
		}

		if len(allActiveIPs) > 0 {
			e.setPhase("正在复检现役 DNS 解析 IP...")
			e.appendLog(fmt.Sprintf("[智能防抖] 正在实测复检 %d 个现役解析 IP (%s)...", len(allActiveIPs), strings.Join(allActiveIPs, ", ")))
			probedItems, _ := cfst.ProbeIPs(ctx, e.dataDir, cfg, allActiveIPs, e.appendLog, e.updateProgress)
			if ctx.Err() != nil {
				return ctx.Err()
			}

			probedSpeeds := make(map[string]float64, len(probedItems))
			for _, item := range probedItems {
				spd := parseNonNegFloat(item.Speed, 0)
				probedSpeeds[canonicalIP(item.IP)] = spd
				e.appendLog(fmt.Sprintf("[智能防抖] 现役 IP %s 实测结果: 速度 %s MB/s | 延迟 %s ms | 丢包 %s", item.IP, item.Speed, item.Latency, item.Loss))
			}

			expectedPerDomain := 1
			if multiIP {
				expectedPerDomain = multiIPNum
			}
			allHealthyAndAboveFloor := keepSpeedMin > 0
			for _, h := range cfg.Hostname {
				rc := evaluateDomainProbe(activeByDomain[h], probedSpeeds, expectedPerDomain, minSpeedSL)
				recheckMap[h] = rc
				if !rc.healthy || rc.avgSpeed+1e-6 < keepSpeedMin {
					allHealthyAndAboveFloor = false
				}
			}

			if allHealthyAndAboveFloor {
				for _, h := range cfg.Hostname {
					rc := recheckMap[h]
					e.appendLog(fmt.Sprintf("[智能防抖] 域名 [%s] 现役 IP (%s) 实测均速 %.2f MB/s ≥ 免测速保底阈值 %.2f MB/s，节点健康稳定！", h, strings.Join(rc.ips, ", "), rc.avgSpeed, keepSpeedMin))
				}
				e.appendLog("[智能防抖] 所有域名现役节点均已满足保底速度要求，跳过本轮全量测速与 DNS 更新。")
				return nil
			}
		} else {
			e.appendLog("[智能防抖] 当前尚未检测到现役解析 IP，直接进入全量优选测速")
			for _, h := range cfg.Hostname {
				recheckMap[h] = domainRecheck{healthy: false, reason: "当前无现役解析记录"}
			}
		}
	} else if smartMode == "history" {
		e.appendLog(fmt.Sprintf("[智能防抖] 已启用历史测速对比模式 (切换提升阈值: +%.1f%%)", thresholdPct))
	}

	items, err := cfst.RunSpeedtest(ctx, e.dataDir, cfg, minDN, e.appendLog, e.updateProgress)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		logInform("[错误] 测速执行失败，已保留旧 DNS 解析记录！")
		sendInformPush()
		return err
	}

	var hostsEntries []hosts.Entry
	anyUpdated := false

	decideDomainUpdate := func(domain string, candidateIPs []string, candidateAvgSpeed float64) (doUpdate bool, keptFallbackIP string) {
		switch smartMode {
		case "recheck":
			rc, ok := recheckMap[domain]
			if !ok || !rc.healthy {
				reason := "当前无现役解析记录"
				if ok && rc.reason != "" {
					reason = rc.reason
				}
				e.appendLog(fmt.Sprintf("[智能防抖] 域名 [%s] 现役记录未达标 (%s)，将切换为新优选 IP", domain, reason))
				return true, ""
			}
			sw, msg := shouldSwitchByThreshold(candidateIPs, candidateAvgSpeed, rc.ips, rc.avgSpeed, thresholdPct)
			e.appendLog(fmt.Sprintf("[智能防抖] 域名 [%s] %s", domain, msg))
			if !sw && len(rc.ips) > 0 {
				return false, rc.ips[0]
			}
			return sw, ""
		case "history":
			prev, ok := hist.Domains[domain]
			fresh := ok && len(prev.IPs) > 0 && prev.AvgSpeed > 0 && hist.UpdatedAt > 0 && (time.Now().Unix()-hist.UpdatedAt) <= historyMaxAgeSeconds
			if !fresh {
				e.appendLog(fmt.Sprintf("[智能防抖] 域名 [%s] 无 24 小时内历史测速基准，执行解析更新", domain))
				return true, ""
			}
			sw, msg := shouldSwitchByThreshold(candidateIPs, candidateAvgSpeed, prev.IPs, prev.AvgSpeed, thresholdPct)
			e.appendLog(fmt.Sprintf("[智能防抖] 域名 [%s] (历史对比) %s", domain, msg))
			if !sw && len(prev.IPs) > 0 {
				return false, prev.IPs[0]
			}
			return sw, ""
		default:
			return true, ""
		}
	}

	if multiIP {
		var validIPs []string
		var speedSum float64
		for idx, item := range items {
			if len(validIPs) >= multiIPNum {
				break
			}
			spd := parseNonNegFloat(item.Speed, 0)
			if item.Speed == "" || item.Speed == "0.00" || spd <= 0 {
				e.appendLog(fmt.Sprintf("第%d个---%s 测速为0或不可用，跳过！", idx+1, item.IP))
				continue
			}
			if item.IP != "" {
				validIPs = append(validIPs, item.IP)
				speedSum += spd
			}
		}

		if len(validIPs) == 0 {
			logInform(fmt.Sprintf("[警告] 未获取到有效可用测速 IP（测速为0或结果为空；当前下载速度下限 CFST_SL=%s MB/s），保留旧 DNS 解析记录，不执行删除与更新！", cfg.CFST_SL))
			sendInformPush()
			return nil
		}
		newAvgSpeed := speedSum / float64(len(validIPs))

		e.appendLog(fmt.Sprintf("成功获取到 %d 个可用优选 IP: %s (均速 %.2f MB/s)", len(validIPs), strings.Join(validIPs, " "), newAvgSpeed))
		if len(validIPs) < multiIPNum {
			e.appendLog(fmt.Sprintf("[提示] 期望每域名解析 %d 个 IP，本次共有 %d 个 IP 满足测速条件（受 CFST_SL=%s MB/s、CFST_TL=%s ms 等过滤参数限制；如需更多可用 IP，可适当调低 CFST_SL 或检查 CFST_URL）。", multiIPNum, len(validIPs), cfg.CFST_SL, cfg.CFST_TL))
		}

		e.setPhase("正在同步更新 DNS 解析记录...")
		announcedUpdate := false

		for _, h := range cfg.Hostname {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			doUpdate, keptIP := decideDomainUpdate(h, validIPs, newAvgSpeed)
			if !doUpdate {
				if ipToHosts && keptIP != "" {
					hostsEntries = append(hostsEntries, hosts.Entry{IP: keptIP, Hostname: h})
				}
				continue
			}

			if !announcedUpdate {
				e.appendLog(fmt.Sprintf("正在更新域名解析，请稍等 (模式: 一个域名多IP，每域名 %d 个IP)...", len(validIPs)))
				announcedUpdate = true
			}

			if ipToHosts {
				hostsEntries = append(hostsEntries, hosts.Entry{IP: validIPs[0], Hostname: h})
				if !ipToCF {
					hist.Domains[h] = domainApplied{IPs: append([]string(nil), validIPs...), AvgSpeed: newAvgSpeed}
					anyUpdated = true
				}
			}
			if ipToCF && cfClient != nil {
				zid, zErr := cfClient.ResolveZoneID(ctx, h)
				if zErr != nil {
					logInform(fmt.Sprintf("[错误] 域名 [%s] 获取空间 Zone ID 失败 (%v)，请检查该域名是否托管在当前 Cloudflare 账号！", h, zErr))
					continue
				}
				cfClient.DeleteOldRecords(ctx, zid, h, logInform)
				added := 0
				for _, ip := range validIPs {
					recType := "A"
					if strings.Contains(ip, ":") {
						recType = "AAAA"
					}
					if cErr := cfClient.CreateRecord(ctx, zid, h, ip); cErr != nil {
						logInform(fmt.Sprintf("  x [失败] %s (%s) -> %s: %v", h, recType, ip, cErr))
					} else {
						logInform(fmt.Sprintf("  + [成功] %s (%s) -> %s", h, recType, ip))
						added++
					}
					sleepWithContext(ctx, time.Second)
				}
				if added > 0 {
					hist.Domains[h] = domainApplied{IPs: append([]string(nil), validIPs...), AvgSpeed: newAvgSpeed}
					anyUpdated = true
				}
				logInform(fmt.Sprintf("域名 [%s] 优选 IP 解析更新完毕，共添加 %d 条记录。", h, added))
			}
		}
	} else {
		if len(items) == 0 {
			logInform(fmt.Sprintf("[警告] 未获取到有效测速 IP（测速结果为空；当前下载速度下限 CFST_SL=%s MB/s），保留旧 DNS 解析记录！", cfg.CFST_SL))
			sendInformPush()
			return nil
		}

		e.setPhase("正在同步更新 DNS 解析记录...")
		announcedUpdate := false

		for x, h := range cfg.Hostname {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			var ipAddr, ipSpeed string
			if x < len(items) {
				ipAddr = items[x].IP
				ipSpeed = items[x].Speed
			}
			spd := parseNonNegFloat(ipSpeed, 0)

			if ipSpeed == "" || ipSpeed == "0.00" || spd <= 0 || ipAddr == "" {
				logInform(fmt.Sprintf("第%d个---域名 [%s] 无可用优选 IP（测速为0或可用 IP 不足，当前 CFST_SL=%s MB/s），跳过更新，保留旧解析记录！", x+1, h, cfg.CFST_SL))
				continue
			}

			doUpdate, keptIP := decideDomainUpdate(h, []string{ipAddr}, spd)
			if !doUpdate {
				if ipToHosts && keptIP != "" {
					hostsEntries = append(hostsEntries, hosts.Entry{IP: keptIP, Hostname: h})
				}
				continue
			}

			if !announcedUpdate {
				e.appendLog("正在更新域名解析，请稍等 (模式: 一个域名单IP)...")
				announcedUpdate = true
			}

			if ipToHosts {
				hostsEntries = append(hostsEntries, hosts.Entry{IP: ipAddr, Hostname: h})
				if !ipToCF {
					hist.Domains[h] = domainApplied{IPs: []string{ipAddr}, AvgSpeed: spd}
					anyUpdated = true
				}
			}

			recType := "A"
			if strings.Contains(ipAddr, ":") {
				recType = "AAAA"
			}

			if ipToCF && cfClient != nil {
				zid, zErr := cfClient.ResolveZoneID(ctx, h)
				if zErr != nil {
					logInform(fmt.Sprintf("[错误] 域名 [%s] 获取空间 Zone ID 失败 (%v)，跳过！", h, zErr))
				} else {
					cfClient.DeleteOldRecords(ctx, zid, h, logInform)
					if cErr := cfClient.CreateRecord(ctx, zid, h, ipAddr); cErr != nil {
						logInform(fmt.Sprintf("  x [失败] %s 更新失败: %v", h, cErr))
					} else {
						logInform(fmt.Sprintf("  + [成功] %s (%s) -> %s", h, recType, ipAddr))
						hist.Domains[h] = domainApplied{IPs: []string{ipAddr}, AvgSpeed: spd}
						anyUpdated = true
					}
				}
				sleepWithContext(ctx, time.Second)
			}
		}
	}

	if anyUpdated {
		saveAppliedHistory(e.dataDir, hist)
		if ipToHosts && len(hostsEntries) > 0 {
			if err := hosts.Update(hosts.DefaultPath(), hostsEntries); err != nil {
				logInform("[警告] 更新 Hosts 失败: " + err.Error())
			} else {
				logInform("hosts已更新")
			}
		}
	} else if smartMode != "0" {
		e.appendLog("[智能防抖] 本轮测速波动未达切换阈值，已保留现有 DNS 解析记录不变。")
	}

	sendInformPush()
	return nil
}

func sleepWithContext(ctx context.Context, d time.Duration) {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}
