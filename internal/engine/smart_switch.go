package engine

import (
	"encoding/json"
	"fmt"
	"math"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const historyMaxAgeSeconds = 24 * 3600

type domainApplied struct {
	IPs      []string `json:"ips"`
	AvgSpeed float64  `json:"avg_speed"`
}

type appliedHistory struct {
	UpdatedAt int64                    `json:"updated_at"`
	Domains   map[string]domainApplied `json:"domains"`
}

type domainRecheck struct {
	ips      []string
	healthy  bool
	avgSpeed float64
	reason   string
}

func historyFilePath(dataDir string) string {
	return filepath.Join(dataDir, "cf_ddns", ".last_applied.json")
}

func loadAppliedHistory(dataDir string) appliedHistory {
	h := appliedHistory{Domains: make(map[string]domainApplied)}
	raw, err := os.ReadFile(historyFilePath(dataDir))
	if err != nil {
		return h
	}
	if err := json.Unmarshal(raw, &h); err != nil || h.Domains == nil {
		h.Domains = make(map[string]domainApplied)
	}
	return h
}

func saveAppliedHistory(dataDir string, h appliedHistory) {
	if h.Domains == nil {
		h.Domains = make(map[string]domainApplied)
	}
	h.UpdatedAt = time.Now().Unix()
	cfDir := filepath.Join(dataDir, "cf_ddns")
	_ = os.MkdirAll(cfDir, 0755)
	raw, err := json.MarshalIndent(h, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(historyFilePath(dataDir), append(raw, '\n'), 0644)
}

func parseNonNegFloat(raw string, def float64) float64 {
	s := strings.TrimSpace(raw)
	if s == "" {
		return def
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return def
	}
	return v
}

func canonicalIP(raw string) string {
	s := strings.TrimSpace(raw)
	if ip := net.ParseIP(s); ip != nil {
		return ip.String()
	}
	return strings.ToLower(s)
}

func sameIPSet(a, b []string) bool {
	if len(a) == 0 || len(a) != len(b) {
		return false
	}
	counts := make(map[string]int, len(a))
	for _, ip := range a {
		counts[canonicalIP(ip)]++
	}
	for _, ip := range b {
		k := canonicalIP(ip)
		if counts[k] <= 0 {
			return false
		}
		counts[k]--
	}
	return true
}

func evaluateDomainProbe(activeIPs []string, probedSpeeds map[string]float64, expectedCount int, minSpeedSL float64) domainRecheck {
	if len(activeIPs) == 0 {
		return domainRecheck{
			ips:     nil,
			healthy: false,
			reason:  "当前无现役 DNS 解析记录",
		}
	}
	if expectedCount < 1 {
		expectedCount = 1
	}
	if len(activeIPs) < expectedCount {
		return domainRecheck{
			ips:     activeIPs,
			healthy: false,
			reason:  fmt.Sprintf("现役解析 IP 数量 (%d) 少于目标数量 (%d)", len(activeIPs), expectedCount),
		}
	}

	var sum float64
	for _, rawIP := range activeIPs {
		cip := canonicalIP(rawIP)
		spd, ok := probedSpeeds[cip]
		if !ok {
			return domainRecheck{
				ips:     activeIPs,
				healthy: false,
				reason:  fmt.Sprintf("现役 IP %s 延迟超标、丢包淘汰或不可达", rawIP),
			}
		}
		if spd <= 0 || (minSpeedSL > 0 && spd+1e-6 < minSpeedSL) {
			return domainRecheck{
				ips:      activeIPs,
				healthy:  false,
				avgSpeed: spd,
				reason:   fmt.Sprintf("现役 IP %s 实测速度 %.2f MB/s 低于下限 %.2f MB/s", rawIP, spd, minSpeedSL),
			}
		}
		sum += spd
	}

	return domainRecheck{
		ips:      activeIPs,
		healthy:  true,
		avgSpeed: sum / float64(len(activeIPs)),
	}
}

func shouldSwitchByThreshold(newIPs []string, newAvgSpeed float64, baseIPs []string, baseAvgSpeed float64, thresholdPct float64) (bool, string) {
	if len(baseIPs) == 0 || baseAvgSpeed <= 0 {
		return true, "缺少有效基准速度记录，执行解析更新"
	}
	if sameIPSet(newIPs, baseIPs) {
		return false, fmt.Sprintf("新优选 IP (%s) 与现役解析记录完全相同，跳过重复改写", strings.Join(newIPs, ", "))
	}
	gainPct := ((newAvgSpeed - baseAvgSpeed) / baseAvgSpeed) * 100.0
	targetSpeed := baseAvgSpeed * (1.0 + thresholdPct/100.0)
	if newAvgSpeed+1e-6 < targetSpeed {
		return false, fmt.Sprintf("新优选速度 %.2f MB/s 较基准 %.2f MB/s 变化 %+.1f%%（未达触发阈值 +%.1f%%），保留现有解析不变", newAvgSpeed, baseAvgSpeed, gainPct, thresholdPct)
	}
	return true, fmt.Sprintf("新优选速度 %.2f MB/s 较基准 %.2f MB/s 提升 +%.1f%%（达到触发阈值 +%.1f%%），执行解析切换", newAvgSpeed, baseAvgSpeed, gainPct, thresholdPct)
}
