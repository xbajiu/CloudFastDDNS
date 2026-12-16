package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	assets "github.com/xbajiu/CloudFastDDNS"
	"github.com/xbajiu/CloudFastDDNS/internal/cron"
)

// Config holds all CloudFastDDNS configuration keys compatible with config.conf and the Web UI.
type Config struct {
	PROXY             string   `json:"PROXY"`
	AUTO_RUN          string   `json:"AUTO_RUN"`
	TIMING            string   `json:"TIMING"`
	IP_ADDR           string   `json:"IP_ADDR"`
	IP_PR_IP          string   `json:"IP_PR_IP"`
	IP_TO_HOSTS       string   `json:"IP_TO_HOSTS"`
	SMART_SWITCH      string   `json:"SMART_SWITCH"`
	SWITCH_THRESHOLD  string   `json:"SWITCH_THRESHOLD"`
	KEEP_SPEED_MIN    string   `json:"KEEP_SPEED_MIN"`
	Hostname          []string `json:"hostname"`
	XEmail            string   `json:"x_email"`
	APIKey            string   `json:"api_key"`
	MULTI_IP          string   `json:"MULTI_IP"`
	MULTI_IP_NUM      string   `json:"MULTI_IP_NUM"`
	CFST_URL          string   `json:"CFST_URL"`
	CFST_TP           string   `json:"CFST_TP"`
	CFST_DT           string   `json:"CFST_DT"`
	CFST_STM          string   `json:"CFST_STM"`
	HttpingCode       string   `json:"httping_code"`
	Cfcolo            string   `json:"cfcolo"`
	CFST_N            string   `json:"CFST_N"`
	CFST_T            string   `json:"CFST_T"`
	CFST_DN           string   `json:"CFST_DN"`
	CFST_TL           string   `json:"CFST_TL"`
	CFST_TLL          string   `json:"CFST_TLL"`
	CFST_TLR          string   `json:"CFST_TLR"`
	CFST_SL           string   `json:"CFST_SL"`
	TelegramBotToken  string   `json:"telegramBotToken"`
	TelegramBotUserID string   `json:"telegramBotUserId"`
	ProxyTG           string   `json:"Proxy_TG"`
	PushPlusToken     string   `json:"PushPlusToken"`
	ServerSendKey     string   `json:"ServerSendKey"`
	PushDeerPushKey   string   `json:"PushDeerPushKey"`
	CORPID            string   `json:"CORPID"`
	SECRET            string   `json:"SECRET"`
	AGENTID           string   `json:"AGENTID"`
	USERID            string   `json:"USERID"`
	ProxyWX           string   `json:"Proxy_WX"`
	SynologyChatURL   string   `json:"Synology_Chat_URL"`
}

var (
	hostnameLineRe  = regexp.MustCompile(`(?m)^\s*hostname\s*=\s*\(([^)]*)\)`)
	unsafeHostChars = regexp.MustCompile(`[\r\n\s"'()$` + "`" + `;&|<>\\]+`)
	unsafeRawChars  = regexp.MustCompile(`[\r\n\s"'` + "`" + `$;|&<>()\\]+`)
	hostSplitRe     = regexp.MustCompile(`[\s,]+`)
)

// Default returns a Config populated with default values matching config.conf.
func Default() Config {
	return Config{
		PROXY:        "https://gh-proxy.com/",
		AUTO_RUN:     "true",
		TIMING:       "0 */6 * * *",
		IP_ADDR:      "ipv4",
		IP_PR_IP:         "0",
		IP_TO_HOSTS:      "false",
		SMART_SWITCH:     "0",
		SWITCH_THRESHOLD: "20",
		KEEP_SPEED_MIN:   "0",
		Hostname:         []string{},
		MULTI_IP:     "false",
		MULTI_IP_NUM: "3",
		CFST_URL:     "https://cf.xiu2.xyz/url",
		CFST_TP:      "443",
		CFST_DT:      "10",
		CFST_N:       "200",
		CFST_T:       "4",
		CFST_DN:      "10",
		CFST_TL:      "300",
		CFST_TLL:     "0",
		CFST_TLR:     "0.2",
		CFST_SL:      "5",
	}
}

// ResolveDataDir resolves the writable data directory in priority order:
// explicit flag -> DATA_DIR env -> executable directory (unless go run temp dir) -> current dir.
func ResolveDataDir(flagDir string) string {
	if v := strings.TrimSpace(flagDir); v != "" {
		return filepath.Clean(v)
	}
	if v := strings.TrimSpace(os.Getenv("DATA_DIR")); v != "" {
		return filepath.Clean(v)
	}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		tempDir := filepath.Clean(os.TempDir())
		lowExe := strings.ToLower(exeDir)
		lowTmp := strings.ToLower(tempDir)
		if !strings.HasPrefix(lowExe, lowTmp) && !strings.Contains(lowExe, "go-build") {
			return exeDir
		}
	}
	if wd, err := os.Getwd(); err == nil && wd != "" {
		return wd
	}
	return "."
}

// ConfigPath returns the config.conf path under dataDir.
func ConfigPath(dataDir string) string {
	return filepath.Join(dataDir, "config.conf")
}

// EnsureFiles initializes dataDir, cf_ddns subdirectory, and missing default config / IP list files.
func EnsureFiles(dataDir string) error {
	cfDir := filepath.Join(dataDir, "cf_ddns")
	if err := os.MkdirAll(cfDir, 0755); err != nil {
		return fmt.Errorf("创建数据目录失败: %w", err)
	}

	writeIfMissing := func(path, content string) error {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			normalized := strings.ReplaceAll(content, "\r\n", "\n")
			if err := os.WriteFile(path, []byte(normalized), 0644); err != nil {
				return fmt.Errorf("写入默认文件 %s 失败: %w", path, err)
			}
		}
		return nil
	}

	if err := writeIfMissing(ConfigPath(dataDir), assets.DefaultConfig); err != nil {
		return err
	}
	if err := writeIfMissing(filepath.Join(cfDir, "ip.txt"), assets.DefaultIPv4List); err != nil {
		return err
	}
	if err := writeIfMissing(filepath.Join(cfDir, "ipv6.txt"), assets.DefaultIPv6List); err != nil {
		return err
	}
	return nil
}

// Load reads config.conf from disk, falling back to Default() for missing/required empty fields.
func Load(configPath string) (Config, error) {
	cfg := Default()
	data, err := os.ReadFile(configPath)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return cfg, fmt.Errorf("读取配置文件失败: %w", err)
	}

	content := strings.ReplaceAll(string(data), "\r\n", "\n")
	if m := hostnameLineRe.FindStringSubmatch(content); len(m) == 2 {
		rawHosts := strings.Fields(strings.TrimSpace(m[1]))
		hosts := make([]string, 0, len(rawHosts))
		for _, h := range rawHosts {
			cleaned := strings.Trim(h, `"'`)
			if cleaned != "" {
				hosts = append(hosts, cleaned)
			}
		}
		cfg.Hostname = hosts
	}

	for _, line := range strings.Split(content, "\n") {
		stripped := strings.TrimSpace(line)
		if stripped == "" || strings.HasPrefix(stripped, "#") || strings.HasPrefix(stripped, "hostname=") {
			continue
		}
		eq := strings.IndexByte(stripped, '=')
		if eq < 0 {
			continue
		}
		k := strings.TrimSpace(stripped[:eq])
		v := parseConfValue(strings.TrimSpace(stripped[eq+1:]))
		setKey(&cfg, k, v)
	}

	applyRequiredDefaults(&cfg)
	return cfg, nil
}

func parseConfValue(raw string) string {
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, `"`) {
		var out strings.Builder
		escaped := false
		for i := 1; i < len(raw); i++ {
			ch := raw[i]
			if escaped {
				switch ch {
				case '"', '\\', '$', '`':
					out.WriteByte(ch)
				default:
					out.WriteByte('\\')
					out.WriteByte(ch)
				}
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
				continue
			}
			if ch == '"' {
				return out.String()
			}
			out.WriteByte(ch)
		}
		return out.String()
	}
	if strings.HasPrefix(raw, "'") {
		if end := strings.IndexByte(raw[1:], '\''); end >= 0 {
			return raw[1 : 1+end]
		}
		return raw[1:]
	}
	if hash := strings.IndexByte(raw, '#'); hash >= 0 {
		raw = raw[:hash]
	}
	return strings.TrimSpace(raw)
}

func setKey(cfg *Config, k, v string) {
	switch k {
	case "PROXY":
		cfg.PROXY = v
	case "AUTO_RUN":
		cfg.AUTO_RUN = v
	case "TIMING":
		cfg.TIMING = v
	case "IP_ADDR":
		cfg.IP_ADDR = v
	case "IP_PR_IP":
		if v == "false" {
			v = "0"
		} else if v == "true" {
			v = "1"
		}
		cfg.IP_PR_IP = v
	case "IP_TO_HOSTS":
		cfg.IP_TO_HOSTS = v
	case "SMART_SWITCH":
		cfg.SMART_SWITCH = normalizeSmartSwitch(v)
	case "SWITCH_THRESHOLD":
		cfg.SWITCH_THRESHOLD = v
	case "KEEP_SPEED_MIN":
		cfg.KEEP_SPEED_MIN = v
	case "x_email":
		cfg.XEmail = v
	case "api_key":
		cfg.APIKey = v
	case "MULTI_IP":
		cfg.MULTI_IP = v
	case "MULTI_IP_NUM":
		cfg.MULTI_IP_NUM = v
	case "CFST_URL":
		cfg.CFST_URL = v
	case "CFST_TP":
		cfg.CFST_TP = v
	case "CFST_DT":
		cfg.CFST_DT = v
	case "CFST_STM":
		cfg.CFST_STM = v
	case "httping_code":
		cfg.HttpingCode = v
	case "cfcolo":
		cfg.Cfcolo = v
	case "CFST_N":
		cfg.CFST_N = v
	case "CFST_T":
		cfg.CFST_T = v
	case "CFST_DN":
		cfg.CFST_DN = v
	case "CFST_TL":
		cfg.CFST_TL = v
	case "CFST_TLL":
		cfg.CFST_TLL = v
	case "CFST_TLR":
		cfg.CFST_TLR = v
	case "CFST_SL":
		cfg.CFST_SL = v
	case "telegramBotToken":
		cfg.TelegramBotToken = v
	case "telegramBotUserId":
		cfg.TelegramBotUserID = v
	case "Proxy_TG":
		cfg.ProxyTG = v
	case "PushPlusToken":
		cfg.PushPlusToken = v
	case "ServerSendKey":
		cfg.ServerSendKey = v
	case "PushDeerPushKey":
		cfg.PushDeerPushKey = v
	case "CORPID":
		cfg.CORPID = v
	case "SECRET":
		cfg.SECRET = v
	case "AGENTID":
		cfg.AGENTID = v
	case "USERID":
		cfg.USERID = v
	case "Proxy_WX":
		cfg.ProxyWX = v
	case "Synology_Chat_URL":
		cfg.SynologyChatURL = v
	}
}

func applyRequiredDefaults(cfg *Config) {
	def := Default()
	if cfg.AUTO_RUN == "" {
		cfg.AUTO_RUN = def.AUTO_RUN
	}
	if cfg.TIMING == "" {
		cfg.TIMING = def.TIMING
	}
	if cfg.IP_ADDR == "" {
		cfg.IP_ADDR = def.IP_ADDR
	}
	if cfg.IP_PR_IP == "" {
		cfg.IP_PR_IP = def.IP_PR_IP
	}
	if cfg.IP_TO_HOSTS == "" {
		cfg.IP_TO_HOSTS = def.IP_TO_HOSTS
	}
	cfg.SMART_SWITCH = normalizeSmartSwitch(cfg.SMART_SWITCH)
	if cfg.SWITCH_THRESHOLD == "" {
		cfg.SWITCH_THRESHOLD = def.SWITCH_THRESHOLD
	}
	if cfg.KEEP_SPEED_MIN == "" {
		cfg.KEEP_SPEED_MIN = def.KEEP_SPEED_MIN
	}
	if cfg.MULTI_IP == "" {
		cfg.MULTI_IP = def.MULTI_IP
	}
	if cfg.MULTI_IP_NUM == "" {
		cfg.MULTI_IP_NUM = def.MULTI_IP_NUM
	}
	if cfg.CFST_TP == "" {
		cfg.CFST_TP = def.CFST_TP
	}
	if cfg.CFST_DT == "" {
		cfg.CFST_DT = def.CFST_DT
	}
	if cfg.CFST_N == "" {
		cfg.CFST_N = def.CFST_N
	}
	if cfg.CFST_T == "" {
		cfg.CFST_T = def.CFST_T
	}
	if cfg.CFST_DN == "" {
		cfg.CFST_DN = def.CFST_DN
	}
	if cfg.CFST_TL == "" {
		cfg.CFST_TL = def.CFST_TL
	}
	if cfg.CFST_TLL == "" {
		cfg.CFST_TLL = def.CFST_TLL
	}
	if cfg.CFST_TLR == "" {
		cfg.CFST_TLR = def.CFST_TLR
	}
	if cfg.CFST_SL == "" {
		cfg.CFST_SL = def.CFST_SL
	}
	if cfg.Hostname == nil {
		cfg.Hostname = []string{}
	}
}

// ApplyMap merges decoded JSON fields into cfg, tolerating string, bool, or numeric scalars.
func ApplyMap(cfg *Config, raw map[string]any) {
	for k, val := range raw {
		if k == "hostname" {
			cfg.Hostname = normalizeHostnameAny(val)
			continue
		}
		setKey(cfg, k, anyToString(val))
	}
	applyRequiredDefaults(cfg)
}

func anyToString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		if x {
			return "true"
		}
		return "false"
	case json.Number:
		return x.String()
	case float64:
		return fmt.Sprintf("%v", x)
	default:
		return fmt.Sprintf("%v", x)
	}
}

func normalizeHostnameAny(v any) []string {
	var rawList []string
	switch x := v.(type) {
	case string:
		rawList = hostSplitRe.Split(strings.TrimSpace(x), -1)
	case []string:
		rawList = x
	case []any:
		for _, item := range x {
			s := strings.TrimSpace(anyToString(item))
			if s != "" {
				rawList = append(rawList, s)
			}
		}
	}
	return sanitizeHostnames(rawList)
}

func sanitizeHostnames(items []string) []string {
	out := make([]string, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for _, h := range items {
		cleaned := unsafeHostChars.ReplaceAllString(strings.TrimSpace(h), "")
		if cleaned == "" {
			continue
		}
		if _, ok := seen[cleaned]; ok {
			continue
		}
		seen[cleaned] = struct{}{}
		out = append(out, cleaned)
	}
	return out
}

func normalizeSmartSwitch(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "recheck":
		return "recheck"
	case "2", "history":
		return "history"
	default:
		return "0"
	}
}

func rawOrDefault(val, def string) string {
	cleaned := unsafeRawChars.ReplaceAllString(strings.TrimSpace(val), "")
	if cleaned == "" {
		return def
	}
	return cleaned
}

func quoteConf(val string) string {
	s := strings.ReplaceAll(val, "\r", "")
	s = strings.ReplaceAll(s, "\n", "")
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	s = strings.ReplaceAll(s, `$`, `\$`)
	s = strings.ReplaceAll(s, "`", "\\`")
	return `"` + s + `"`
}

// Save sanitizes, validates, and writes cfg to configPath in bash-compatible config.conf format.
func Save(configPath string, cfg Config) (Config, error) {
	def := Default()
	cfg.Hostname = sanitizeHostnames(cfg.Hostname)
	cfg.AUTO_RUN = rawOrDefault(cfg.AUTO_RUN, def.AUTO_RUN)
	cfg.IP_ADDR = rawOrDefault(cfg.IP_ADDR, def.IP_ADDR)
	cfg.IP_PR_IP = rawOrDefault(cfg.IP_PR_IP, def.IP_PR_IP)
	cfg.IP_TO_HOSTS = rawOrDefault(cfg.IP_TO_HOSTS, def.IP_TO_HOSTS)
	cfg.SMART_SWITCH = normalizeSmartSwitch(cfg.SMART_SWITCH)
	cfg.SWITCH_THRESHOLD = rawOrDefault(cfg.SWITCH_THRESHOLD, def.SWITCH_THRESHOLD)
	cfg.KEEP_SPEED_MIN = rawOrDefault(cfg.KEEP_SPEED_MIN, def.KEEP_SPEED_MIN)
	cfg.MULTI_IP = rawOrDefault(cfg.MULTI_IP, def.MULTI_IP)
	cfg.MULTI_IP_NUM = rawOrDefault(cfg.MULTI_IP_NUM, def.MULTI_IP_NUM)
	cfg.CFST_TP = rawOrDefault(cfg.CFST_TP, def.CFST_TP)
	cfg.CFST_DT = rawOrDefault(cfg.CFST_DT, def.CFST_DT)
	cfg.CFST_N = rawOrDefault(cfg.CFST_N, def.CFST_N)
	cfg.CFST_T = rawOrDefault(cfg.CFST_T, def.CFST_T)
	cfg.CFST_DN = rawOrDefault(cfg.CFST_DN, def.CFST_DN)
	cfg.CFST_TL = rawOrDefault(cfg.CFST_TL, def.CFST_TL)
	cfg.CFST_TLL = rawOrDefault(cfg.CFST_TLL, def.CFST_TLL)
	cfg.CFST_TLR = rawOrDefault(cfg.CFST_TLR, def.CFST_TLR)
	cfg.CFST_SL = rawOrDefault(cfg.CFST_SL, def.CFST_SL)

	timing := strings.Join(strings.Fields(strings.NewReplacer("\r", " ", "\n", " ").Replace(cfg.TIMING)), " ")
	if timing == "" {
		timing = def.TIMING
	}
	if _, err := cron.Parse(timing); err != nil {
		return cfg, err
	}
	cfg.TIMING = timing

	cfg.PROXY = strings.TrimSpace(cfg.PROXY)
	cfg.XEmail = strings.TrimSpace(cfg.XEmail)
	cfg.APIKey = strings.TrimSpace(cfg.APIKey)
	cfg.CFST_URL = strings.TrimSpace(cfg.CFST_URL)
	cfg.CFST_STM = strings.TrimSpace(cfg.CFST_STM)
	cfg.HttpingCode = strings.TrimSpace(cfg.HttpingCode)
	cfg.Cfcolo = strings.TrimSpace(cfg.Cfcolo)
	cfg.TelegramBotToken = strings.TrimSpace(cfg.TelegramBotToken)
	cfg.TelegramBotUserID = strings.TrimSpace(cfg.TelegramBotUserID)
	cfg.ProxyTG = strings.TrimSpace(cfg.ProxyTG)
	cfg.PushPlusToken = strings.TrimSpace(cfg.PushPlusToken)
	cfg.ServerSendKey = strings.TrimSpace(cfg.ServerSendKey)
	cfg.PushDeerPushKey = strings.TrimSpace(cfg.PushDeerPushKey)
	cfg.CORPID = strings.TrimSpace(cfg.CORPID)
	cfg.SECRET = strings.TrimSpace(cfg.SECRET)
	cfg.AGENTID = strings.TrimSpace(cfg.AGENTID)
	cfg.USERID = strings.TrimSpace(cfg.USERID)
	cfg.ProxyWX = strings.TrimSpace(cfg.ProxyWX)
	cfg.SynologyChatURL = strings.TrimSpace(cfg.SynologyChatURL)

	hostsStr := strings.Join(cfg.Hostname, " ")
	lines := []string{
		"# ==============================================================================",
		"# CloudFastDDNS 配置文件",
		"# ==============================================================================",
		"",
		"# ------------------------------------------基础与工作模式配置------------------------------------------",
		"# --GitHub 代理地址--",
		fmt.Sprintf("PROXY=%s", quoteConf(cfg.PROXY)),
		"",
		"# --是否开启定时运行--",
		fmt.Sprintf("AUTO_RUN=%s", cfg.AUTO_RUN),
		"",
		"# --定时运行 Cron 表达式--",
		fmt.Sprintf("TIMING=%s", quoteConf(cfg.TIMING)),
		"",
		"# --运行模式-- (ipv4 or ipv6)",
		fmt.Sprintf("IP_ADDR=%s", cfg.IP_ADDR),
		"",
		"# --是否使用反代ip-- (0=关闭，1=线路1，2=线路2)",
		fmt.Sprintf("IP_PR_IP=%s", cfg.IP_PR_IP),
		"",
		"# --是否同步更新到hosts-- (true or false)",
		fmt.Sprintf("IP_TO_HOSTS=%s", cfg.IP_TO_HOSTS),
		"",
		"# --智能防抖切 IP 模式-- (0=关闭每次必更，recheck=现役IP实测复检，history=历史测速对比)",
		fmt.Sprintf("SMART_SWITCH=%s", cfg.SMART_SWITCH),
		"",
		"# --切换触发速度提升阈值(%)-- (新优选速度需比现役/历史基准快出该百分比才改解析)",
		fmt.Sprintf("SWITCH_THRESHOLD=%s", cfg.SWITCH_THRESHOLD),
		"",
		"# --现役达标免全量测速保底速度(MB/s)-- (仅 recheck 模式生效，0=不跳过全量测速)",
		fmt.Sprintf("KEEP_SPEED_MIN=%s", cfg.KEEP_SPEED_MIN),
		"",
		"# --填写需要DDNS的完整域名--",
		fmt.Sprintf("hostname=(%s)", hostsStr),
		"",
		"# ------------------------------------------cloudflare配置------------------------------------------",
		"# --cloudflare账号邮箱--",
		fmt.Sprintf("x_email=%s", quoteConf(cfg.XEmail)),
		"",
		"# --Global API Key--",
		fmt.Sprintf("api_key=%s", quoteConf(cfg.APIKey)),
		"",
		"# --一个域名解析多个IP-- (false=一个域名一个IP，true=一个域名多个IP)",
		fmt.Sprintf("MULTI_IP=%s", cfg.MULTI_IP),
		"",
		"# --每个域名解析的IP数量-- (仅 MULTI_IP=true 时生效)",
		fmt.Sprintf("MULTI_IP_NUM=%s", cfg.MULTI_IP_NUM),
		"",
		"# ----------------------------------------CloudflareST配置----------------------------------------",
		"# --测速地址--",
		fmt.Sprintf("CFST_URL=%s", quoteConf(cfg.CFST_URL)),
		"",
		"# --测速地址端口--",
		fmt.Sprintf("CFST_TP=%s", cfg.CFST_TP),
		"",
		"# --下载测速时间--",
		fmt.Sprintf("CFST_DT=%s", cfg.CFST_DT),
		"",
		"# --测速模式--",
		fmt.Sprintf("CFST_STM=%s", quoteConf(cfg.CFST_STM)),
		"",
		"# --有效状态代码--",
		fmt.Sprintf("httping_code=%s", quoteConf(cfg.HttpingCode)),
		"",
		"# --匹配指定地区--",
		fmt.Sprintf("cfcolo=%s", quoteConf(cfg.Cfcolo)),
		"",
		"# --测速线程数量--",
		fmt.Sprintf("CFST_N=%s", cfg.CFST_N),
		"",
		"# --延迟测速次数--",
		fmt.Sprintf("CFST_T=%s", cfg.CFST_T),
		"",
		"# --下载测速数量--",
		fmt.Sprintf("CFST_DN=%s", cfg.CFST_DN),
		"",
		"# --平均延迟上限--",
		fmt.Sprintf("CFST_TL=%s", cfg.CFST_TL),
		"",
		"# --平均延迟下限--",
		fmt.Sprintf("CFST_TLL=%s", cfg.CFST_TLL),
		"",
		"# --丢包几率上限--",
		fmt.Sprintf("CFST_TLR=%s", cfg.CFST_TLR),
		"",
		"# --下载速度下限--",
		fmt.Sprintf("CFST_SL=%s", cfg.CFST_SL),
		"",
		"# --------------------------------------------推送设置--------------------------------------------",
		"# ----TG推送设置----",
		fmt.Sprintf("telegramBotToken=%s", quoteConf(cfg.TelegramBotToken)),
		fmt.Sprintf("telegramBotUserId=%s", quoteConf(cfg.TelegramBotUserID)),
		fmt.Sprintf("Proxy_TG=%s", quoteConf(cfg.ProxyTG)),
		"",
		"# ----PushPlus设置----",
		fmt.Sprintf("PushPlusToken=%s", quoteConf(cfg.PushPlusToken)),
		"",
		"# ----Server 酱推送设置----",
		fmt.Sprintf("ServerSendKey=%s", quoteConf(cfg.ServerSendKey)),
		"",
		"# ----PushDeer推送设置----",
		fmt.Sprintf("PushDeerPushKey=%s", quoteConf(cfg.PushDeerPushKey)),
		"",
		"# ----企业微信推送设置----",
		fmt.Sprintf("CORPID=%s", quoteConf(cfg.CORPID)),
		fmt.Sprintf("SECRET=%s", quoteConf(cfg.SECRET)),
		fmt.Sprintf("AGENTID=%s", quoteConf(cfg.AGENTID)),
		fmt.Sprintf("USERID=%s", quoteConf(cfg.USERID)),
		fmt.Sprintf("Proxy_WX=%s", quoteConf(cfg.ProxyWX)),
		"",
		"# ----Synology Chat推送----",
		fmt.Sprintf("Synology_Chat_URL=%s", quoteConf(cfg.SynologyChatURL)),
		"",
	}

	if err := os.MkdirAll(filepath.Dir(configPath), 0755); err != nil {
		return cfg, fmt.Errorf("创建配置目录失败: %w", err)
	}
	if err := os.WriteFile(configPath, []byte(strings.Join(lines, "\n")), 0644); err != nil {
		return cfg, fmt.Errorf("保存配置文件失败: %w", err)
	}
	return cfg, nil
}
