package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	DefaultUsername     = "admin"
	DefaultPassword     = "admin"
	SessionCookieName   = "cfd_session"
	EntryCookieName     = "cfd_entry"
	InternalTokenHeader = "X-CFD-Internal-Token"

	pbkdf2Iterations = 100000
	pbkdf2KeyLen     = 32

	MaxLoginFailures = 5
	LockoutWindow    = 15 * time.Minute
	LockoutDuration  = 15 * time.Minute

	DefaultSessionTTL  = 24 * time.Hour
	RememberSessionTTL = 7 * 24 * time.Hour
	EntryCookieTTL     = 30 * 24 * time.Hour
)

var (
	ErrInvalidCredentials = errors.New("账号或密码错误")
	ErrIPLocked           = errors.New("连续登录失败次数过多，当前 IP 已临时锁定")
	safePathRe            = regexp.MustCompile(`^/[A-Za-z0-9_-]{2,48}$`)
)

// State represents the persisted web_auth.json schema.
type State struct {
	Enabled       bool   `json:"enabled"`
	Username      string `json:"username"`
	Salt          string `json:"salt"`
	PasswordHash  string `json:"password_hash"`
	IsDefault     bool   `json:"is_default"`
	SafePath      string `json:"safe_path"`
	SessionSecret string `json:"session_secret"`
}

// PublicStatus is safe to expose to authenticated clients via /api/auth/status.
type PublicStatus struct {
	Enabled   bool   `json:"enabled"`
	Username  string `json:"username"`
	IsDefault bool   `json:"is_default"`
	SafePath  string `json:"safe_path"`
}

// UpdateInput carries settings submitted to /api/auth/update.
type UpdateInput struct {
	Enabled         bool   `json:"enabled"`
	Username        string `json:"username"`
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
	SafePath        string `json:"safe_path"`
}

type failRecord struct {
	count       int
	firstFailed time.Time
	lockedUntil time.Time
}

// Manager coordinates Web console authentication, SafeURL entry gating, IP lockouts, and local IPC tokens.
type Manager struct {
	dataDir       string
	authPath      string
	internalPath  string
	internalToken string

	mu          sync.Mutex
	state       State
	lastModTime time.Time
	lastSize    int64
	lockouts    map[string]*failRecord
	nowFunc     func() time.Time
}

// AuthFilePath returns the web_auth.json path inside dataDir.
func AuthFilePath(dataDir string) string {
	return filepath.Join(dataDir, "web_auth.json")
}

// InternalTokenPath returns the .internal_token path inside dataDir.
func InternalTokenPath(dataDir string) string {
	return filepath.Join(dataDir, ".internal_token")
}

// NewManager loads or initializes web_auth.json and .internal_token in dataDir.
func NewManager(dataDir string) (*Manager, error) {
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		return nil, fmt.Errorf("创建鉴权目录失败: %w", err)
	}
	m := &Manager{
		dataDir:      dataDir,
		authPath:     AuthFilePath(dataDir),
		internalPath: InternalTokenPath(dataDir),
		lockouts:     make(map[string]*failRecord),
		nowFunc:      time.Now,
	}
	if err := m.initInternalToken(); err != nil {
		return nil, err
	}
	if err := m.loadOrInit(); err != nil {
		return nil, err
	}
	return m, nil
}

// ResetToDefault writes a fresh default admin/admin state with empty SafePath to web_auth.json.
// Because SessionSecret is rotated and written atomically, a running server will hot-reload it and clear lockouts.
func ResetToDefault(dataDir string) error {
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		return fmt.Errorf("创建目录失败: %w", err)
	}
	st, err := newDefaultState()
	if err != nil {
		return err
	}
	return writeStateAtomic(AuthFilePath(dataDir), st)
}

func newDefaultState() (State, error) {
	salt, err := randomHex(16)
	if err != nil {
		return State{}, err
	}
	secret, err := randomHex(32)
	if err != nil {
		return State{}, err
	}
	hash := hashPassword(DefaultPassword, salt)
	return State{
		Enabled:       true,
		Username:      DefaultUsername,
		Salt:          salt,
		PasswordHash:  hash,
		IsDefault:     true,
		SafePath:      "",
		SessionSecret: secret,
	}, nil
}

func (m *Manager) now() time.Time {
	if m.nowFunc != nil {
		return m.nowFunc()
	}
	return time.Now()
}

func (m *Manager) initInternalToken() error {
	if raw, err := os.ReadFile(m.internalPath); err == nil {
		tok := strings.TrimSpace(string(raw))
		if len(tok) >= 32 {
			m.internalToken = tok
			return nil
		}
	}
	tok, err := randomHex(32)
	if err != nil {
		return err
	}
	if err := os.WriteFile(m.internalPath, []byte(tok+"\n"), 0600); err != nil {
		return fmt.Errorf("写入内部鉴权令牌失败: %w", err)
	}
	m.internalToken = tok
	return nil
}

// InternalToken returns the local loopback IPC token (used by unit tests and internal helpers).
func (m *Manager) InternalToken() string {
	return m.internalToken
}

func (m *Manager) loadOrInit() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	info, err := os.Stat(m.authPath)
	if os.IsNotExist(err) {
		st, cErr := newDefaultState()
		if cErr != nil {
			return cErr
		}
		if wErr := writeStateAtomic(m.authPath, st); wErr != nil {
			return wErr
		}
		m.state = st
		if fi, sErr := os.Stat(m.authPath); sErr == nil {
			m.lastModTime = fi.ModTime()
			m.lastSize = fi.Size()
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("读取鉴权配置失败: %w", err)
	}
	return m.reloadFromDiskLocked(info)
}

func (m *Manager) reloadFromDiskLocked(info os.FileInfo) error {
	raw, err := os.ReadFile(m.authPath)
	if err != nil {
		return err
	}
	var st State
	if err := json.Unmarshal(raw, &st); err != nil {
		return err
	}
	if st.Username == "" || st.Salt == "" || st.PasswordHash == "" || st.SessionSecret == "" {
		def, dErr := newDefaultState()
		if dErr != nil {
			return dErr
		}
		st = def
		_ = writeStateAtomic(m.authPath, st)
	}
	prevSecret := m.state.SessionSecret
	m.state = st
	m.lastModTime = info.ModTime()
	m.lastSize = info.Size()
	if prevSecret != "" && prevSecret != st.SessionSecret {
		m.lockouts = make(map[string]*failRecord)
	}
	return nil
}

func (m *Manager) syncIfModifiedLocked() {
	info, err := os.Stat(m.authPath)
	if err != nil {
		return
	}
	if !info.ModTime().Equal(m.lastModTime) || info.Size() != m.lastSize {
		_ = m.reloadFromDiskLocked(info)
	}
}

func writeStateAtomic(path string, st State) error {
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0600); err != nil {
		return fmt.Errorf("保存鉴权文件失败: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		if wErr := os.WriteFile(path, raw, 0600); wErr != nil {
			return fmt.Errorf("保存鉴权文件失败: %w", wErr)
		}
	}
	return nil
}

// Status returns the non-sensitive authentication settings snapshot.
func (m *Manager) Status() PublicStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.syncIfModifiedLocked()
	return PublicStatus{
		Enabled:   m.state.Enabled,
		Username:  m.state.Username,
		IsDefault: m.state.IsDefault,
		SafePath:  m.state.SafePath,
	}
}

// NormalizeSafePath validates and normalizes an optional SafeURL entry path.
func NormalizeSafePath(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" || s == "/" {
		return "", nil
	}
	if !strings.HasPrefix(s, "/") {
		s = "/" + s
	}
	s = strings.TrimRight(s, "/")
	if !safePathRe.MatchString(s) {
		return "", fmt.Errorf("安全入口路径格式无效：仅支持 2~48 位字母、数字、下划线或短横线（例如 /mycf）")
	}
	low := strings.ToLower(s)
	reserved := []string{"/login", "/logout", "/api", "/favicon", "/index", "/static", "/assets"}
	for _, p := range reserved {
		if low == p || strings.HasPrefix(low, p+"-") || strings.HasPrefix(low, p+"_") {
			return "", fmt.Errorf("安全入口路径不能使用系统保留路径 (%s)", s)
		}
	}
	return s, nil
}

// Login validates username & password with per-IP brute-force lockout protection.
// On success it returns the signed session token and session TTL.
func (m *Manager) Login(clientIP, username, password string, remember bool) (string, time.Duration, int, time.Duration, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.syncIfModifiedLocked()

	now := m.now()
	if clientIP == "" {
		clientIP = "unknown"
	}

	if rec, ok := m.lockouts[clientIP]; ok {
		if now.Before(rec.lockedUntil) {
			rem := rec.lockedUntil.Sub(now)
			return "", 0, 0, rem, ErrIPLocked
		}
		if !rec.lockedUntil.IsZero() && !now.Before(rec.lockedUntil) {
			delete(m.lockouts, clientIP)
		} else if now.Sub(rec.firstFailed) > LockoutWindow {
			delete(m.lockouts, clientIP)
		}
	}

	userInput := strings.TrimSpace(username)
	userOK := subtle.ConstantTimeCompare([]byte(userInput), []byte(m.state.Username)) == 1
	expectedHash := hashPassword(password, m.state.Salt)
	passOK := subtle.ConstantTimeCompare([]byte(expectedHash), []byte(m.state.PasswordHash)) == 1

	if !userOK || !passOK {
		rec, ok := m.lockouts[clientIP]
		if !ok || now.Sub(rec.firstFailed) > LockoutWindow {
			rec = &failRecord{count: 0, firstFailed: now}
			m.lockouts[clientIP] = rec
		}
		rec.count++
		remaining := MaxLoginFailures - rec.count
		if remaining <= 0 {
			rec.lockedUntil = now.Add(LockoutDuration)
			return "", 0, 0, LockoutDuration, ErrIPLocked
		}
		return "", 0, remaining, 0, ErrInvalidCredentials
	}

	delete(m.lockouts, clientIP)
	ttl := DefaultSessionTTL
	if remember {
		ttl = RememberSessionTTL
	}
	tok, err := issueSessionTokenLocked(m.state.Username, m.state.SessionSecret, now.Add(ttl))
	if err != nil {
		return "", 0, 0, 0, err
	}
	return tok, ttl, MaxLoginFailures, 0, nil
}

// Update modifies authentication settings, verifying CurrentPassword whenever login protection was enabled.
// Returns updated PublicStatus, a fresh session token (if Enabled), and a fresh entry token (if SafePath != "").
func (m *Manager) Update(in UpdateInput) (PublicStatus, string, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.syncIfModifiedLocked()

	if m.state.Enabled {
		if in.CurrentPassword == "" {
			return PublicStatus{}, "", "", fmt.Errorf("请输入当前登录密码以确认修改")
		}
		currHash := hashPassword(in.CurrentPassword, m.state.Salt)
		if subtle.ConstantTimeCompare([]byte(currHash), []byte(m.state.PasswordHash)) != 1 {
			return PublicStatus{}, "", "", fmt.Errorf("当前登录密码不正确")
		}
	}

	newUser := strings.TrimSpace(in.Username)
	if newUser == "" {
		newUser = m.state.Username
	}
	if len(newUser) < 2 || len(newUser) > 32 || strings.ContainsAny(newUser, " \t\r\n|:") {
		return PublicStatus{}, "", "", fmt.Errorf("管理员账号长度需为 2~32 位且不能包含空白字符")
	}

	normSafe, err := NormalizeSafePath(in.SafePath)
	if err != nil {
		return PublicStatus{}, "", "", err
	}

	next := m.state
	next.Enabled = in.Enabled
	next.Username = newUser
	next.SafePath = normSafe

	rotateSecret := false
	if in.NewPassword != "" {
		if len(in.NewPassword) < 4 || len(in.NewPassword) > 128 {
			return PublicStatus{}, "", "", fmt.Errorf("新密码长度需在 4~128 位之间")
		}
		salt, sErr := randomHex(16)
		if sErr != nil {
			return PublicStatus{}, "", "", sErr
		}
		next.Salt = salt
		next.PasswordHash = hashPassword(in.NewPassword, salt)
		next.IsDefault = (newUser == DefaultUsername && in.NewPassword == DefaultPassword)
		rotateSecret = true
	} else if newUser != m.state.Username {
		rotateSecret = true
		if newUser != DefaultUsername {
			next.IsDefault = false
		}
	}

	if next.Enabled != m.state.Enabled || next.SafePath != m.state.SafePath {
		rotateSecret = true
	}

	if rotateSecret {
		sec, secErr := randomHex(32)
		if secErr != nil {
			return PublicStatus{}, "", "", secErr
		}
		next.SessionSecret = sec
		m.lockouts = make(map[string]*failRecord)
	}

	if err := writeStateAtomic(m.authPath, next); err != nil {
		return PublicStatus{}, "", "", err
	}
	m.state = next
	if fi, sErr := os.Stat(m.authPath); sErr == nil {
		m.lastModTime = fi.ModTime()
		m.lastSize = fi.Size()
	}

	var sessTok, entryTok string
	if next.Enabled {
		sessTok, _ = issueSessionTokenLocked(next.Username, next.SessionSecret, m.now().Add(RememberSessionTTL))
		if next.SafePath != "" {
			entryTok = issueEntryTokenLocked(next.SafePath, next.SessionSecret)
		}
	}

	return PublicStatus{
		Enabled:   next.Enabled,
		Username:  next.Username,
		IsDefault: next.IsDefault,
		SafePath:  next.SafePath,
	}, sessTok, entryTok, nil
}

// IsInternalRequest checks whether r comes from loopback AND carries the valid .internal_token header.
func (m *Manager) IsInternalRequest(r *http.Request) bool {
	if m.internalToken == "" {
		return false
	}
	hdr := strings.TrimSpace(r.Header.Get(InternalTokenHeader))
	if hdr == "" {
		return false
	}
	host := extractRemoteIP(r.RemoteAddr)
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(hdr), []byte(m.internalToken)) == 1
}

// IsAuthenticated reports whether r is authorized to access protected Web UI or API endpoints.
func (m *Manager) IsAuthenticated(r *http.Request) bool {
	if m.IsInternalRequest(r) {
		return true
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.syncIfModifiedLocked()

	if !m.state.Enabled {
		return true
	}

	var tok string
	if c, err := r.Cookie(SessionCookieName); err == nil && c.Value != "" {
		tok = c.Value
	} else if authz := strings.TrimSpace(r.Header.Get("Authorization")); strings.HasPrefix(strings.ToLower(authz), "bearer ") {
		tok = strings.TrimSpace(authz[7:])
	}
	if tok == "" {
		return false
	}
	return verifySessionTokenLocked(tok, m.state.Username, m.state.SessionSecret, m.now())
}

// MatchSafeEntry checks if urlPath matches the configured SafePath and returns an entry cookie value when matched.
func (m *Manager) MatchSafeEntry(urlPath string) (matched bool, entryToken string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.syncIfModifiedLocked()

	if !m.state.Enabled || m.state.SafePath == "" {
		return false, ""
	}
	clean := strings.TrimRight(urlPath, "/")
	if clean == "" {
		clean = "/"
	}
	if subtle.ConstantTimeCompare([]byte(clean), []byte(m.state.SafePath)) == 1 {
		return true, issueEntryTokenLocked(m.state.SafePath, m.state.SessionSecret)
	}
	return false, ""
}

// AllowSafeGate reports whether r is allowed past the optional SafePath stealth gate.
// When SafePath is empty or auth is disabled, it always returns true.
func (m *Manager) AllowSafeGate(r *http.Request) bool {
	if m.IsInternalRequest(r) {
		return true
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.syncIfModifiedLocked()

	if !m.state.Enabled || m.state.SafePath == "" {
		return true
	}
	if c, err := r.Cookie(SessionCookieName); err == nil && c.Value != "" {
		if verifySessionTokenLocked(c.Value, m.state.Username, m.state.SessionSecret, m.now()) {
			return true
		}
	}
	if c, err := r.Cookie(EntryCookieName); err == nil && c.Value != "" {
		expected := issueEntryTokenLocked(m.state.SafePath, m.state.SessionSecret)
		if subtle.ConstantTimeCompare([]byte(c.Value), []byte(expected)) == 1 {
			return true
		}
	}
	return false
}

// ClientIP extracts the direct peer IP from r.RemoteAddr (ignoring spoofable X-Forwarded-For headers for lockout safety).
func ClientIP(r *http.Request) string {
	return extractRemoteIP(r.RemoteAddr)
}

func extractRemoteIP(remoteAddr string) string {
	s := strings.TrimSpace(remoteAddr)
	if host, _, err := net.SplitHostPort(s); err == nil {
		return strings.Trim(host, "[]")
	}
	return strings.Trim(s, "[]")
}

func issueSessionTokenLocked(username, secret string, exp time.Time) (string, error) {
	nonce, err := randomHex(12)
	if err != nil {
		return "", err
	}
	uEnc := base64.RawURLEncoding.EncodeToString([]byte(username))
	payload := fmt.Sprintf("%s.%d.%s", uEnc, exp.Unix(), nonce)
	sig := signHMAC(payload, secret)
	return payload + "." + sig, nil
}

func verifySessionTokenLocked(token, expectedUser, secret string, now time.Time) bool {
	parts := strings.Split(token, ".")
	if len(parts) != 4 {
		return false
	}
	payload := parts[0] + "." + parts[1] + "." + parts[2]
	expectedSig := signHMAC(payload, secret)
	if subtle.ConstantTimeCompare([]byte(parts[3]), []byte(expectedSig)) != 1 {
		return false
	}
	expUnix, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || now.Unix() > expUnix {
		return false
	}
	uBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(uBytes, []byte(expectedUser)) == 1
}

func issueEntryTokenLocked(safePath, secret string) string {
	return signHMAC("entry|"+safePath, secret)
}

func signHMAC(payload, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(payload))
	return hex.EncodeToString(mac.Sum(nil))
}

func randomHex(nBytes int) (string, error) {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("生成随机密钥失败: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// hashPassword computes PBKDF2-HMAC-SHA256 using only the Go standard library.
func hashPassword(password, saltHex string) string {
	salt, err := hex.DecodeString(saltHex)
	if err != nil || len(salt) == 0 {
		salt = []byte(saltHex)
	}
	dk := pbkdf2SHA256([]byte(password), salt, pbkdf2Iterations, pbkdf2KeyLen)
	return hex.EncodeToString(dk)
}

func pbkdf2SHA256(password, salt []byte, iter, keyLen int) []byte {
	prf := func(key, data []byte) []byte {
		h := hmac.New(sha256.New, key)
		_, _ = h.Write(data)
		return h.Sum(nil)
	}
	hashLen := sha256.Size
	numBlocks := (keyLen + hashLen - 1) / hashLen
	var dk []byte
	var blockBuf [4]byte

	for block := 1; block <= numBlocks; block++ {
		binary.BigEndian.PutUint32(blockBuf[:], uint32(block))
		saltBlock := make([]byte, len(salt)+4)
		copy(saltBlock, salt)
		copy(saltBlock[len(salt):], blockBuf[:])

		u := prf(password, saltBlock)
		t := make([]byte, len(u))
		copy(t, u)

		for i := 2; i <= iter; i++ {
			u = prf(password, u)
			for j := range t {
				t[j] ^= u[j]
			}
		}
		dk = append(dk, t...)
	}
	return dk[:keyLen]
}
