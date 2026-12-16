package dns

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// CloudflareClient interacts with the Cloudflare v4 API using Global API Key credentials.
type CloudflareClient struct {
	Email      string
	APIKey     string
	BaseURL    string
	HTTPClient *http.Client
	zoneCache  map[string]string
}

// NewCloudflareClient constructs a CloudflareClient with default timeout and base URL.
func NewCloudflareClient(email, apiKey string) *CloudflareClient {
	return &CloudflareClient{
		Email:      strings.TrimSpace(email),
		APIKey:     strings.TrimSpace(apiKey),
		BaseURL:    "https://api.cloudflare.com/client/v4",
		HTTPClient: &http.Client{Timeout: 15 * time.Second},
		zoneCache:  make(map[string]string),
	}
}

type cfAPIError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type cfZone struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Record represents a Cloudflare DNS record entry.
type Record struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Name    string `json:"name"`
	Content string `json:"content"`
}

type cfZonesResponse struct {
	Success bool         `json:"success"`
	Errors  []cfAPIError `json:"errors"`
	Result  []cfZone     `json:"result"`
}

type cfZoneDetailResponse struct {
	Success bool         `json:"success"`
	Errors  []cfAPIError `json:"errors"`
	Result  cfZone       `json:"result"`
}

type cfRecordsResponse struct {
	Success bool         `json:"success"`
	Errors  []cfAPIError `json:"errors"`
	Result  []Record     `json:"result"`
}

type cfBasicResponse struct {
	Success bool         `json:"success"`
	Errors  []cfAPIError `json:"errors"`
}

func firstCFError(errs []cfAPIError, fallback string) string {
	if len(errs) > 0 && strings.TrimSpace(errs[0].Message) != "" {
		if errs[0].Code != 0 {
			return fmt.Sprintf("%s (code %d)", errs[0].Message, errs[0].Code)
		}
		return errs[0].Message
	}
	return fallback
}

func (c *CloudflareClient) baseURL() string {
	if strings.TrimSpace(c.BaseURL) != "" {
		return strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	}
	return "https://api.cloudflare.com/client/v4"
}

func (c *CloudflareClient) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{Timeout: 15 * time.Second}
}

func isTransientErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) {
		return false
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
}

func (c *CloudflareClient) doJSON(ctx context.Context, method, fullURL string, body any, out any) error {
	var bodyBytes []byte
	if body != nil {
		var err error
		bodyBytes, err = json.Marshal(body)
		if err != nil {
			return err
		}
	}

	backoffs := []time.Duration{0, 400 * time.Millisecond, 1000 * time.Millisecond}
	var lastErr error

	for attempt, wait := range backoffs {
		if attempt > 0 {
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}

		var bodyReader io.Reader
		if bodyBytes != nil {
			bodyReader = bytes.NewReader(bodyBytes)
		}
		req, err := http.NewRequestWithContext(ctx, method, fullURL, bodyReader)
		if err != nil {
			return err
		}
		req.Header.Set("X-Auth-Email", c.Email)
		req.Header.Set("X-Auth-Key", c.APIKey)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "CloudFastDDNS")

		resp, err := c.httpClient().Do(req)
		if err != nil {
			lastErr = fmt.Errorf("网络请求失败: %w", err)
			if isTransientErr(err) {
				continue
			}
			return lastErr
		}

		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		_ = resp.Body.Close()
		if readErr != nil {
			lastErr = fmt.Errorf("读取响应失败: %w", readErr)
			if isTransientErr(readErr) {
				continue
			}
			return lastErr
		}

		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			lastErr = fmt.Errorf("Cloudflare API 返回 HTTP %d", resp.StatusCode)
			continue
		}

		if err := json.Unmarshal(raw, out); err != nil {
			snippet := strings.TrimSpace(string(raw))
			if len(snippet) > 160 {
				snippet = snippet[:160] + "..."
			}
			return fmt.Errorf("HTTP %d 响应非有效 JSON (%s)", resp.StatusCode, snippet)
		}
		return nil
	}

	if lastErr != nil {
		return lastErr
	}
	return fmt.Errorf("Cloudflare API 请求失败")
}

// ResolveZoneID walks domain labels upward to locate and cache the Cloudflare Zone ID.
func (c *CloudflareClient) ResolveZoneID(ctx context.Context, domain string) (string, error) {
	norm := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(domain)), ".")
	if norm == "" || !strings.Contains(norm, ".") {
		return "", fmt.Errorf("无效域名: %s", domain)
	}

	if c.zoneCache != nil {
		probe := norm
		for probe != "" && strings.Contains(probe, ".") {
			if zid, ok := c.zoneCache[probe]; ok && zid != "" {
				return zid, nil
			}
			dot := strings.IndexByte(probe, '.')
			if dot < 0 {
				break
			}
			probe = probe[dot+1:]
		}
	}

	target := norm
	for target != "" && strings.Contains(target, ".") {
		endpoint := fmt.Sprintf("%s/zones?name=%s", c.baseURL(), url.QueryEscape(target))
		var resp cfZonesResponse
		if err := c.doJSON(ctx, http.MethodGet, endpoint, nil, &resp); err != nil {
			return "", err
		}
		if !resp.Success {
			return "", fmt.Errorf("%s", firstCFError(resp.Errors, "Cloudflare API 认证或请求失败"))
		}
		if len(resp.Result) > 0 && resp.Result[0].ID != "" {
			zid := resp.Result[0].ID
			if c.zoneCache == nil {
				c.zoneCache = make(map[string]string)
			}
			c.zoneCache[target] = zid
			c.zoneCache[norm] = zid
			return zid, nil
		}

		dot := strings.IndexByte(target, '.')
		if dot < 0 {
			break
		}
		target = target[dot+1:]
	}

	return "", fmt.Errorf("域名 [%s] 未在当前 Cloudflare 账号下找到托管的 Zone", domain)
}

// VerifyAccount verifies credentials and domain zone ownership before speed testing.
func (c *CloudflareClient) VerifyAccount(ctx context.Context, firstDomain string) error {
	if c.Email == "" {
		return fmt.Errorf("Cloudflare 账号邮箱 (x_email) 未填写，请检查配置！")
	}
	if c.APIKey == "" {
		return fmt.Errorf("Cloudflare Global API Key (api_key) 未填写，请检查配置！")
	}

	zid, err := c.ResolveZoneID(ctx, firstDomain)
	if err != nil {
		return fmt.Errorf("Cloudflare 验证 / 获取 Zone ID 失败: %w", err)
	}

	endpoint := fmt.Sprintf("%s/zones/%s", c.baseURL(), url.PathEscape(zid))
	var detail cfZoneDetailResponse
	if err := c.doJSON(ctx, http.MethodGet, endpoint, nil, &detail); err != nil {
		return fmt.Errorf("验证 Cloudflare 空间失败: %w", err)
	}
	if !detail.Success {
		return fmt.Errorf("登录错误，检查 cloudflare 账号邮箱和 Global API Key 是否正确 (%s)!", firstCFError(detail.Errors, "账号或密钥无效"))
	}
	return nil
}

// ListRecords queries existing A and AAAA DNS records for fullname within zoneID.
func (c *CloudflareClient) ListRecords(ctx context.Context, zoneID, fullname string) ([]Record, error) {
	listURL := fmt.Sprintf("%s/zones/%s/dns_records?name=%s&per_page=100",
		c.baseURL(), url.PathEscape(zoneID), url.QueryEscape(fullname))

	var resp cfRecordsResponse
	if err := c.doJSON(ctx, http.MethodGet, listURL, nil, &resp); err != nil {
		return nil, err
	}
	if !resp.Success {
		return nil, fmt.Errorf("%s", firstCFError(resp.Errors, "查询 DNS 记录失败"))
	}
	var targets []Record
	for _, r := range resp.Result {
		if r.Type == "A" || r.Type == "AAAA" {
			targets = append(targets, r)
		}
	}
	return targets, nil
}

// DeleteOldRecords removes existing A and AAAA DNS records for fullname within zoneID.
func (c *CloudflareClient) DeleteOldRecords(ctx context.Context, zoneID, fullname string, logInform func(string)) {
	log := func(s string) {
		if logInform != nil {
			logInform(s)
		}
	}

	log(fmt.Sprintf("正在获取并清理域名 [%s] 的旧 DNS 解析记录...", fullname))
	targets, err := c.ListRecords(ctx, zoneID, fullname)
	if err != nil {
		log("  - [提示] 查询旧 DNS 记录超时或失败，直接写入新优选记录")
		return
	}
	if len(targets) == 0 {
		log(fmt.Sprintf("  - 域名 [%s] 当前无旧 A/AAAA 记录，直接添加新解析", fullname))
		return
	}

	for _, r := range targets {
		delURL := fmt.Sprintf("%s/zones/%s/dns_records/%s",
			c.baseURL(), url.PathEscape(zoneID), url.PathEscape(r.ID))
		var delResp cfBasicResponse
		if err := c.doJSON(ctx, http.MethodDelete, delURL, nil, &delResp); err == nil && delResp.Success {
			log(fmt.Sprintf("  - 已成功删除旧记录: %s (%s) -> %s", fullname, r.Type, r.Content))
		} else {
			log(fmt.Sprintf("  - [警告] 删除旧记录失败: %s (%s) -> %s", fullname, r.Type, r.Content))
		}
	}
}

// CreateRecord creates a single A or AAAA DNS record (proxied=false, ttl=60).
func (c *CloudflareClient) CreateRecord(ctx context.Context, zoneID, fullname, ip string) error {
	recordType := "A"
	if strings.Contains(ip, ":") {
		recordType = "AAAA"
	}
	payload := map[string]any{
		"type":    recordType,
		"name":    fullname,
		"content": ip,
		"ttl":     60,
		"proxied": false,
	}
	createURL := fmt.Sprintf("%s/zones/%s/dns_records", c.baseURL(), url.PathEscape(zoneID))
	var resp cfBasicResponse
	if err := c.doJSON(ctx, http.MethodPost, createURL, payload, &resp); err != nil {
		return err
	}
	if !resp.Success {
		return fmt.Errorf("%s", firstCFError(resp.Errors, "未知错误"))
	}
	return nil
}
