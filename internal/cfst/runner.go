package cfst

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/xbajiu/CloudFastDDNS/internal/config"
)

// ResultItem represents one row from cfst's result.csv.
type ResultItem struct {
	Rank    int    `json:"rank"`
	IP      string `json:"ip"`
	Sent    string `json:"sent"`
	Recv    string `json:"recv"`
	Loss    string `json:"loss"`
	Latency string `json:"latency"`
	Speed   string `json:"speed"`
	Colo    string `json:"colo"`
}

// ResultsResponse matches the /api/results response payload.
type ResultsResponse struct {
	UpdatedAt *string      `json:"updated_at"`
	Items     []ResultItem `json:"items"`
}

// Params holds normalized cfst CLI parameters.
type Params struct {
	IPPrIP      string
	URL         string
	TP          string
	DT          string
	STM         string
	HttpingCode string
	Cfcolo      string
	N           string
	T           string
	DN          int
	P           int
	TL          string
	TLL         string
	TLR         string
	SL          string
}

// NormalizeParams validates and applies defaults matching init_cfst_defaults.
func NormalizeParams(cfg config.Config, minDN int) Params {
	if minDN < 1 {
		minDN = 1
	}

	ipPrIP := cfg.IP_PR_IP
	if ipPrIP != "0" && ipPrIP != "1" && ipPrIP != "2" {
		ipPrIP = "0"
	}

	tp := parseUintInRange(cfg.CFST_TP, 1, 65535, 443)
	dt := parseUintMin(cfg.CFST_DT, 1, 10)
	n := parseUintMin(cfg.CFST_N, 1, 200)
	t := parseUintMin(cfg.CFST_T, 1, 4)
	dn := parseUintMin(cfg.CFST_DN, 1, 10)
	tl := parseUintMin(cfg.CFST_TL, 1, 300)
	tll := parseUintMin(cfg.CFST_TLL, 0, 0)
	tlr := parseUFloatDefault(cfg.CFST_TLR, "0.2")
	sl := parseUFloatDefault(cfg.CFST_SL, "5")

	if dn < minDN {
		dn = minDN
	}

	return Params{
		IPPrIP:      ipPrIP,
		URL:         strings.TrimSpace(cfg.CFST_URL),
		TP:          strconv.Itoa(tp),
		DT:          strconv.Itoa(dt),
		STM:         strings.TrimSpace(cfg.CFST_STM),
		HttpingCode: strings.Join(strings.Fields(cfg.HttpingCode), ""),
		Cfcolo:      strings.Join(strings.Fields(cfg.Cfcolo), ""),
		N:           strconv.Itoa(n),
		T:           strconv.Itoa(t),
		DN:          dn,
		P:           dn,
		TL:          strconv.Itoa(tl),
		TLL:         strconv.Itoa(tll),
		TLR:         tlr,
		SL:          sl,
	}
}

func parseUintInRange(raw string, minVal, maxVal, def int) int {
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || v < minVal || v > maxVal {
		return def
	}
	return v
}

func parseUintMin(raw string, minVal, def int) int {
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || v < minVal {
		return def
	}
	return v
}

func parseUFloatDefault(raw, def string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return def
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v < 0 {
		return def
	}
	return s
}

// ReadResults parses result.csv (either in dataDir or dataDir/cf_ddns).
func ReadResults(dataDir string) ResultsResponse {
	primary := filepath.Join(dataDir, "result.csv")
	alt := filepath.Join(dataDir, "cf_ddns", "result.csv")

	target := ""
	if _, err := os.Stat(primary); err == nil {
		target = primary
	} else if _, err := os.Stat(alt); err == nil {
		target = alt
	}

	resp := ResultsResponse{
		UpdatedAt: nil,
		Items:     []ResultItem{},
	}
	if target == "" {
		return resp
	}

	info, err := os.Stat(target)
	if err == nil {
		ts := info.ModTime().Format("2006-01-02 15:04:05")
		resp.UpdatedAt = &ts
	}

	items := parseResultCSV(target)
	if items != nil {
		resp.Items = items
	}
	return resp
}

func parseResultCSV(target string) []ResultItem {
	f, err := os.Open(target)
	if err != nil {
		return nil
	}
	defer f.Close()

	reader := csv.NewReader(f)
	reader.FieldsPerRecord = -1
	rows, err := reader.ReadAll()
	if err != nil || len(rows) <= 1 {
		return nil
	}

	items := make([]ResultItem, 0, len(rows)-1)
	rank := 1
	for _, row := range rows[1:] {
		if len(row) == 0 {
			continue
		}
		ip := strings.TrimSpace(row[0])
		if ip == "" {
			continue
		}
		getCol := func(idx int) string {
			if idx < len(row) {
				return strings.TrimSpace(row[idx])
			}
			return ""
		}
		items = append(items, ResultItem{
			Rank:    rank,
			IP:      ip,
			Sent:    getCol(1),
			Recv:    getCol(2),
			Loss:    getCol(3),
			Latency: getCol(4),
			Speed:   getCol(5),
			Colo:    getCol(6),
		})
		rank++
	}
	return items
}

// ProbeIPs runs a targeted cfst check on a small list of currently active DNS IPs
// (with -sl 0 so real degraded download speeds are still measured and returned).
func ProbeIPs(
	ctx context.Context,
	dataDir string,
	cfg config.Config,
	ips []string,
	onLine func(string),
	onProgress func(progressText, phaseText, stage string),
) ([]ResultItem, error) {
	params := NormalizeParams(cfg, 1)
	wantV6 := params.IPPrIP == "0" && strings.EqualFold(strings.TrimSpace(cfg.IP_ADDR), "ipv6")

	seen := make(map[string]struct{}, len(ips))
	validIPs := make([]string, 0, len(ips))
	for _, raw := range ips {
		s := strings.TrimSpace(raw)
		parsed := net.ParseIP(s)
		if parsed == nil {
			continue
		}
		isV6 := strings.Contains(s, ":")
		if wantV6 != isV6 {
			continue
		}
		norm := parsed.String()
		if _, dup := seen[norm]; dup {
			continue
		}
		seen[norm] = struct{}{}
		validIPs = append(validIPs, norm)
	}
	if len(validIPs) == 0 {
		return nil, nil
	}

	binPath := BinaryPath(dataDir)
	if !IsReady(dataDir) {
		return nil, fmt.Errorf("未找到 cfst 可执行程序: %s", binPath)
	}

	cfDir := filepath.Join(dataDir, "cf_ddns")
	if err := os.MkdirAll(cfDir, 0755); err != nil {
		return nil, err
	}
	probeIPFile := filepath.Join(cfDir, ".probe_ips.txt")
	probeCSVFile := filepath.Join(cfDir, ".probe_result.csv")
	_ = os.Remove(probeCSVFile)
	defer func() {
		_ = os.Remove(probeIPFile)
		_ = os.Remove(probeCSVFile)
	}()

	if err := os.WriteFile(probeIPFile, []byte(strings.Join(validIPs, "\n")+"\n"), 0644); err != nil {
		return nil, fmt.Errorf("写入复检 IP 列表失败: %w", err)
	}

	countStr := strconv.Itoa(len(validIPs))
	nThreads := len(validIPs)
	if nThreads < 4 {
		nThreads = 4
	}
	var args []string
	if strings.HasPrefix(params.URL, "http") {
		args = append(args, "-url", params.URL)
	}
	args = append(args,
		"-t", params.T,
		"-n", strconv.Itoa(nThreads),
		"-dn", countStr,
		"-tl", params.TL,
		"-dt", params.DT,
		"-tp", params.TP,
		"-sl", "0",
		"-p", "0",
		"-tlr", params.TLR,
	)
	stmLower := strings.ToLower(params.STM)
	if stmLower != "" && stmLower != "false" && stmLower != "tcping" {
		args = append(args, "-httping")
		if params.HttpingCode != "" {
			args = append(args, "-httping-code", params.HttpingCode)
		}
	}
	args = append(args, "-f", probeIPFile, "-o", probeCSVFile)

	cmd := exec.Command(binPath, args...)
	cmd.Dir = cfDir
	configureCmd(cmd)

	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw

	if err := cmd.Start(); err != nil {
		_ = pr.Close()
		_ = pw.Close()
		return nil, fmt.Errorf("启动 cfst 复检失败: %w", err)
	}

	waitDone := make(chan error, 1)
	go func() {
		err := cmd.Wait()
		_ = pw.Close()
		waitDone <- err
	}()

	stopWatch := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			killProcessTree(cmd)
		case <-stopWatch:
		}
	}()

	proc := NewStreamProcessor(nil, onProgress, nil)
	buf := make([]byte, 4096)
	for {
		n, err := pr.Read(buf)
		if n > 0 {
			proc.Feed(buf[:n])
		}
		if err != nil {
			break
		}
	}
	proc.Flush()
	_ = pr.Close()

	waitErr := <-waitDone
	close(stopWatch)

	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if waitErr != nil {
		if onLine != nil {
			onLine(fmt.Sprintf("[提示] 现役 IP 复检退出异常 (%v)，将继续执行全量测速", waitErr))
		}
	}
	return parseResultCSV(probeCSVFile), nil
}

// RunSpeedtest runs cfst with normalized arguments and returns parsed ResultItems.
func RunSpeedtest(
	ctx context.Context,
	dataDir string,
	cfg config.Config,
	minDN int,
	onLine func(string),
	onProgress func(progressText, phaseText, stage string),
) ([]ResultItem, error) {
	log := func(msg string) {
		if onLine != nil {
			onLine(msg)
		}
	}

	cfDir := filepath.Join(dataDir, "cf_ddns")
	csvFile := filepath.Join(cfDir, "result.csv")
	rootCSV := filepath.Join(dataDir, "result.csv")
	_ = os.Remove(csvFile)
	_ = os.Remove(rootCSV)

	params := NormalizeParams(cfg, minDN)

	var ipFile string
	switch {
	case params.IPPrIP != "0":
		log(fmt.Sprintf("当前工作模式为反代 IP (线路 %s)", params.IPPrIP))
		var key, urlStr, label string
		if params.IPPrIP == "1" {
			key, urlStr, label = "pr1_expires", "https://cf.vbar.fun/pr_ip.txt", "线路1"
		} else {
			key, urlStr, label = "pr2_expires", "https://cf.vbar.fun/zip_baipiao_eu_org/pr_ip.txt", "线路2"
		}
		if err := ensureProxyIPList(ctx, cfDir, key, urlStr, label, log); err != nil {
			return nil, err
		}
		ipFile = filepath.Join(cfDir, "pr_ip.txt")
	case cfg.IP_ADDR == "ipv6":
		ipFile = filepath.Join(cfDir, "ipv6.txt")
		if _, err := os.Stat(ipFile); os.IsNotExist(err) {
			return nil, fmt.Errorf("当前工作模式为ipv6，但该目录下没有【ipv6.txt】，请配置【ipv6.txt】。下载地址：https://github.com/XIU2/CloudflareSpeedTest/releases")
		}
		log("当前工作模式为ipv6")
	default:
		ipFile = filepath.Join(cfDir, "ip.txt")
		if _, err := os.Stat(ipFile); os.IsNotExist(err) {
			return nil, fmt.Errorf("当前工作模式为ipv4，但该目录下没有【ip.txt】，请配置【ip.txt】。")
		}
		log("当前工作模式为ipv4")
	}

	binPath := BinaryPath(dataDir)
	if !IsReady(dataDir) {
		return nil, fmt.Errorf("未找到 cfst 可执行程序: %s", binPath)
	}

	var args []string
	if strings.HasPrefix(params.URL, "http") {
		args = append(args, "-url", params.URL)
	}
	args = append(args,
		"-t", params.T,
		"-n", params.N,
		"-dn", strconv.Itoa(params.DN),
		"-tl", params.TL,
		"-dt", params.DT,
		"-tp", params.TP,
	)
	if params.IPPrIP == "0" {
		args = append(args, "-tll", params.TLL)
	}
	args = append(args,
		"-sl", params.SL,
		"-p", strconv.Itoa(params.P),
		"-tlr", params.TLR,
	)

	stmLower := strings.ToLower(params.STM)
	if stmLower != "" && stmLower != "false" && stmLower != "tcping" {
		args = append(args, "-httping")
		if params.HttpingCode != "" {
			args = append(args, "-httping-code", params.HttpingCode)
		}
		if params.Cfcolo != "" {
			args = append(args, "-cfcolo", params.Cfcolo)
		}
	}
	args = append(args, "-f", ipFile, "-o", csvFile)

	cmd := exec.Command(binPath, args...)
	cmd.Dir = cfDir
	configureCmd(cmd)

	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw

	if err := cmd.Start(); err != nil {
		_ = pr.Close()
		_ = pw.Close()
		return nil, fmt.Errorf("启动 cfst 失败: %w", err)
	}

	waitDone := make(chan error, 1)
	go func() {
		err := cmd.Wait()
		_ = pw.Close()
		waitDone <- err
	}()

	stopWatch := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			killProcessTree(cmd)
		case <-stopWatch:
		}
	}()

	proc := NewStreamProcessor(onLine, onProgress, onLine)
	buf := make([]byte, 4096)
	for {
		n, err := pr.Read(buf)
		if n > 0 {
			proc.Feed(buf[:n])
		}
		if err != nil {
			break
		}
	}
	proc.Flush()
	_ = pr.Close()

	waitErr := <-waitDone
	close(stopWatch)

	if _, err := os.Stat(csvFile); err == nil {
		_ = copyFile(csvFile, rootCSV, 0644)
	}

	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if waitErr != nil {
		return nil, fmt.Errorf("cfst 测速异常退出 (%w)", waitErr)
	}

	log("测速完毕")
	return ReadResults(dataDir).Items, nil
}

func ensureProxyIPList(ctx context.Context, cfDir, key, urlStr, label string, log func(string)) error {
	tsFile := filepath.Join(cfDir, ".pr_ip_timestamp")
	prFile := filepath.Join(cfDir, "pr_ip.txt")

	nowTS := time.Now().Unix()
	expTS := readExpiry(tsFile, key)
	prInfo, prErr := os.Stat(prFile)
	hasCache := prErr == nil && prInfo.Size() > 0

	if hasCache && expTS > nowTS {
		return nil
	}

	dlCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()

	client := &http.Client{Timeout: 60 * time.Second}
	req, err := http.NewRequestWithContext(dlCtx, http.MethodGet, urlStr, nil)
	if err == nil {
		req.Header.Set("User-Agent", "CloudFastDDNS")
		if resp, err := client.Do(req); err == nil {
			body, readErr := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if readErr == nil && resp.StatusCode >= 200 && resp.StatusCode < 300 && len(body) > 0 {
				tmp := prFile + ".tmp"
				if writeErr := os.WriteFile(tmp, body, 0644); writeErr == nil {
					if renErr := os.Rename(tmp, prFile); renErr == nil {
						tsPayload, _ := json.Marshal(map[string]string{key: strconv.FormatInt(nowTS+86400, 10)})
						_ = os.WriteFile(tsFile, append(tsPayload, '\n'), 0644)
						log(fmt.Sprintf("已更新%s的反向代理列表", label))
						return nil
					}
					_ = os.Remove(tmp)
				}
			}
		}
	}

	if hasCache {
		log(fmt.Sprintf("[警告] 更新%s反向代理列表失败，继续使用本地缓存: %s", label, prFile))
		return nil
	}
	return fmt.Errorf("下载%s反向代理列表失败且无可用缓存，请检查网络", label)
}

func readExpiry(tsFile, key string) int64 {
	data, err := os.ReadFile(tsFile)
	if err != nil {
		return 0
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		return 0
	}
	raw, ok := m[key]
	if !ok {
		return 0
	}
	switch v := raw.(type) {
	case string:
		n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		if err == nil {
			return n
		}
	case float64:
		return int64(v)
	}
	return 0
}
