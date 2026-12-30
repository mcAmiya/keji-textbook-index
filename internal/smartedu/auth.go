// Package smartedu implements the platform's optional, user-initiated QR
// login and on-demand downloads of officially hosted PDF files.
package smartedu

import (
	"bytes"
	"context"
	"crypto/des"
	"crypto/md5"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	defaultGatewayURL = "https://uc-gateway.ykt.eduyun.cn"
	defaultQRBaseURL  = "https://uc-h5.ykt.eduyun.cn/uc11/qrcode-login/index.html?ticket="
	qrLifetime        = 120 * time.Second
)

// ErrQRExpired means that the login ticket is no longer valid.
var ErrQRExpired = errors.New("登录二维码已过期，请重新运行 login")

// Client talks to the official UC gateway used by the public login page.
type Client struct {
	GatewayBaseURL string
	QRBaseURL      string
	HTTP           *http.Client
	Now            func() time.Time
	Rand           io.Reader
	PollInterval   time.Duration
}

// NewClient returns a client with conservative login polling defaults.
func NewClient() *Client {
	return &Client{
		GatewayBaseURL: defaultGatewayURL,
		QRBaseURL:      defaultQRBaseURL,
		HTTP:           &http.Client{Timeout: 30 * time.Second},
		Now:            time.Now,
		Rand:           rand.Reader,
		PollInterval:   2 * time.Second,
	}
}

func (c *Client) clock() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *Client) random() io.Reader {
	if c.Rand != nil {
		return c.Rand
	}
	return rand.Reader
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

func (c *Client) gateway() string {
	if c.GatewayBaseURL != "" {
		return strings.TrimRight(c.GatewayBaseURL, "/")
	}
	return defaultGatewayURL
}

func (c *Client) qrBase() string {
	if c.QRBaseURL != "" {
		return c.QRBaseURL
	}
	return defaultQRBaseURL
}

// LoginOptions controls where the QR code and human-readable prompts go.
// Login never prints or returns session_key.
type LoginOptions struct {
	QRWriter     io.Writer
	StatusWriter io.Writer
	// RenderQR is optional. If set, the CLI can draw the official ticket URL
	// as a terminal QR code; otherwise the URL itself is written to QRWriter.
	RenderQR func(string) error
}

type gatewayError struct {
	Status  int
	Code    string
	Message string
}

func (e *gatewayError) Error() string {
	switch {
	case e.Code != "" && e.Message != "":
		return fmt.Sprintf("UC 网关返回 HTTP %d: %s (%s)", e.Status, e.Code, e.Message)
	case e.Code != "":
		return fmt.Sprintf("UC 网关返回 HTTP %d: %s", e.Status, e.Code)
	case e.Message != "":
		return fmt.Sprintf("UC 网关返回 HTTP %d: %s", e.Status, e.Message)
	default:
		return fmt.Sprintf("UC 网关返回 HTTP %d", e.Status)
	}
}

func gatewayErrorFrom(status int, body []byte) error {
	var payload struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(body, &payload)
	return &gatewayError{Status: status, Code: payload.Code, Message: payload.Message}
}

func (c *Client) doJSON(ctx context.Context, method, path string, payload []byte) (int, []byte, error) {
	var body io.Reader
	if payload != nil {
		body = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.gateway()+path, body)
	if err != nil {
		return 0, nil, fmt.Errorf("创建 UC 请求失败: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	// Deliberately omit SDP-APP-ID. The status endpoint rejects it unless
	// browser-only Origin/Referer headers are also present.
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("请求 UC 网关失败: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return resp.StatusCode, nil, fmt.Errorf("读取 UC 网关响应失败: %w", err)
	}
	return resp.StatusCode, raw, nil
}

// GenerateDeviceID creates the short-lived device identifier expected by the
// official SDK. The UUID is fresh for each login.
func GenerateDeviceID(random io.Reader) (string, error) {
	if random == nil {
		random = rand.Reader
	}
	u := make([]byte, 16)
	if _, err := io.ReadFull(random, u); err != nil {
		return "", fmt.Errorf("生成设备标识失败: %w", err)
	}
	u[6] = (u[6] & 0x0f) | 0x40
	u[8] = (u[8] & 0x3f) | 0x80
	uuid := fmt.Sprintf("%x-%x-%x-%x-%x", u[0:4], u[4:6], u[6:8], u[8:10], u[10:16])
	raw := "Mac/Chrome131/" + uuid
	// These are the bytes of the GBK-encoded constant used by the SDK.
	salt := []byte{0xA3, 0xAC, 0xA1, 0xA3, 0x66, 0x64, 0x6A, 0x66, 0x2C, 0x6A, 0x6B, 0x67, 0x66, 0x6B, 0x6C}
	sum := md5.Sum(append(append([]byte(nil), raw...), salt...))
	check := base64.StdEncoding.EncodeToString([]byte(hex.EncodeToString(sum[:])))[2]
	return string(check) + "w" + raw, nil
}

type sessionResponse struct {
	SessionID  string `json:"session_id"`
	SessionKey string `json:"session_key"`
	IsNormal   bool   `json:"is_normal"`
}

type ticketResponse struct {
	Ticket   string `json:"ticket"`
	ExpireAt int64  `json:"expire_at"`
}

// Login performs the same three gateway calls as the official web login page:
// create a device session, create a QR ticket, then wait for the user to scan
// and confirm in the official app. Only an explicit status=2 is accepted.
func (c *Client) Login(ctx context.Context, opts LoginOptions) (*Credentials, error) {
	if opts.StatusWriter == nil {
		opts.StatusWriter = io.Discard
	}
	if opts.QRWriter == nil {
		opts.QRWriter = io.Discard
	}
	deviceID, err := GenerateDeviceID(c.random())
	if err != nil {
		return nil, err
	}
	sessionBody, _ := json.Marshal(map[string]string{"device_id": deviceID})
	status, body, err := c.doJSON(ctx, http.MethodPost, "/v1.1/sessions", sessionBody)
	if err != nil {
		return nil, err
	}
	if status != http.StatusCreated {
		return nil, gatewayErrorFrom(status, body)
	}
	var session sessionResponse
	if err := json.Unmarshal(body, &session); err != nil || session.SessionID == "" || len(session.SessionKey) != 8 {
		return nil, fmt.Errorf("UC 网关返回了无效的设备会话")
	}

	status, body, err = c.doJSON(ctx, http.MethodPost, "/v1.1/qr_tickets", nil)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, gatewayErrorFrom(status, body)
	}
	var ticket ticketResponse
	if err := json.Unmarshal(body, &ticket); err != nil || ticket.Ticket == "" {
		return nil, fmt.Errorf("UC 网关返回了无效的二维码票据")
	}
	created := c.clock()
	deadline := created.Add(qrLifetime)
	if ticket.ExpireAt > 0 {
		expires := time.UnixMilli(ticket.ExpireAt)
		// Use the server expiry when it is plausible; the local 120s bound
		// still works if this machine's clock is badly skewed.
		if expires.After(created) && expires.Before(deadline.Add(10*time.Second)) {
			deadline = expires
		}
	}
	qrURL := c.qrBase() + ticket.Ticket
	if opts.RenderQR != nil {
		if err := opts.RenderQR(qrURL); err != nil {
			return nil, fmt.Errorf("输出登录二维码失败: %w", err)
		}
	} else {
		if _, err := fmt.Fprintln(opts.QRWriter, qrURL); err != nil {
			return nil, fmt.Errorf("输出登录二维码失败: %w", err)
		}
	}
	// qrterminal is used by the CLI; the package itself only emits the URL so
	// Login can also be embedded in tests or another front end.
	fmt.Fprintln(opts.StatusWriter, "请使用官方「智慧中小学」App 扫描上方二维码（或上方链接生成的二维码），并在手机上确认。")
	fmt.Fprintln(opts.StatusWriter, "二维码约 2 分钟内有效；等待期间请不要关闭本程序。")

	pollPath := "/v1.1/qr_tickets/" + urlPathEscape(ticket.Ticket) + "/sessions/" + urlPathEscape(session.SessionID) + "/status_info"
	informedScanned := false
	interval := c.PollInterval
	if interval <= 0 {
		interval = 2 * time.Second
	}
	for {
		if !c.clock().Before(deadline) {
			return nil, ErrQRExpired
		}
		if err := waitUntil(ctx, interval, deadline, c.clock); err != nil {
			return nil, err
		}
		status, body, err := c.doJSON(ctx, http.MethodGet, pollPath, nil)
		if err != nil {
			if ctx.Err() != nil {
				return nil, fmt.Errorf("等待扫码超时，请重新运行 login")
			}
			// Transient network errors are retried until the QR expires.
			continue
		}
		if status != http.StatusOK {
			var gerr *gatewayError
			if errors.As(gatewayErrorFrom(status, body), &gerr) {
				switch gerr.Code {
				case "UC/INVALID_TICKET":
					return nil, ErrQRExpired
				case "UCSDK/SESSION_ERROR":
					continue
				}
			}
			return nil, gatewayErrorFrom(status, body)
		}
		var state struct {
			Status int             `json:"status"`
			Data   json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(body, &state); err != nil {
			return nil, fmt.Errorf("UC 网关返回了无效的轮询状态")
		}
		switch state.Status {
		case 0:
			continue
		case 1:
			if !informedScanned {
				fmt.Fprintln(opts.StatusWriter, "已扫码，请在官方 App 中点击确认。")
				informedScanned = true
			}
			continue
		case 2:
			token, err := decryptToken(state.Data, session.SessionKey)
			if err != nil {
				return nil, err
			}
			// The scan can take up to two minutes. Measure the clock offset
			// when the token arrives, not when the QR code was created.
			diff, err := c.computeDiff(ctx, c.clock(), token)
			if err != nil {
				return nil, err
			}
			return &Credentials{Token: token, DiffMS: diff, SavedAt: created.UTC().Format(time.RFC3339)}, nil
		case 3:
			return nil, errors.New("你已在官方 App 中拒绝授权，请重新运行 login")
		default:
			return nil, fmt.Errorf("扫码登录返回了未支持的确认状态 %d，请重新运行 login", state.Status)
		}
	}
}

func waitUntil(ctx context.Context, interval time.Duration, deadline time.Time, clock func() time.Time) error {
	remaining := time.Until(deadline)
	if clock != nil {
		// If a caller supplies a clock, use its duration relative to the real
		// timer only when it agrees with wall time; normal callers use time.Now.
		remaining = deadline.Sub(clock())
	}
	if remaining <= 0 {
		return ErrQRExpired
	}
	wait := interval
	if wait > remaining {
		wait = remaining
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(ctx.Err(), context.Canceled) {
			return fmt.Errorf("等待扫码超时，请重新运行 login")
		}
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func urlPathEscape(value string) string {
	return strings.ReplaceAll(strings.ReplaceAll(value, "/", "%2F"), " ", "%20")
}

// decryptToken mirrors the official SDK's decryptToken. The session key is an
// 8-byte ASCII DES key; encrypted fields are standard-base64 ciphertext.
func decryptToken(data json.RawMessage, sessionKey string) (map[string]any, error) {
	var token map[string]any
	if err := json.Unmarshal(data, &token); err != nil || token == nil {
		return nil, fmt.Errorf("扫码成功但登录凭据为空")
	}
	for _, field := range []string{"mac_key", "user_id", "account_id"} {
		raw, ok := token[field].(string)
		if !ok || raw == "" {
			continue
		}
		if field != "mac_key" && isPlainNumber(raw) {
			continue
		}
		plain, err := desDecryptBase64(raw, sessionKey)
		if err != nil {
			return nil, fmt.Errorf("解密登录凭据字段 %s 失败: %w", field, err)
		}
		token[field] = plain
	}
	access, _ := token["access_token"].(string)
	mac, _ := token["mac_key"].(string)
	if access == "" || mac == "" {
		return nil, fmt.Errorf("扫码成功但登录凭据缺少 access_token 或 mac_key")
	}
	return token, nil
}

func isPlainNumber(value string) bool {
	if value == "" {
		return false
	}
	_, err := strconv.ParseFloat(value, 64)
	return err == nil
}

func desDecryptBase64(ciphertext, sessionKey string) (string, error) {
	if len(sessionKey) != des.BlockSize {
		return "", fmt.Errorf("invalid session key length")
	}
	raw, err := base64.StdEncoding.DecodeString(ciphertext)
	if err != nil || len(raw) == 0 || len(raw)%des.BlockSize != 0 {
		return "", fmt.Errorf("invalid ciphertext")
	}
	block, err := des.NewCipher([]byte(sessionKey))
	if err != nil {
		return "", err
	}
	plain := make([]byte, len(raw))
	for offset := 0; offset < len(raw); offset += des.BlockSize {
		block.Decrypt(plain[offset:offset+des.BlockSize], raw[offset:offset+des.BlockSize])
	}
	pad := int(plain[len(plain)-1])
	if pad < 1 || pad > des.BlockSize || pad > len(plain) {
		return "", fmt.Errorf("invalid padding")
	}
	for _, b := range plain[len(plain)-pad:] {
		if int(b) != pad {
			return "", fmt.Errorf("invalid padding")
		}
	}
	return string(plain[:len(plain)-pad]), nil
}

func (c *Client) computeDiff(ctx context.Context, now time.Time, token map[string]any) (int64, error) {
	if value, ok := int64Value(token["diff"]); ok {
		return value, nil
	}
	if text, ok := token["server_time"].(string); ok {
		if server, ok := parseServerTime(text); ok {
			return server.UnixMilli() - now.UnixMilli(), nil
		}
	}
	status, body, err := c.doJSON(ctx, http.MethodGet, "/v1.1/time?_t="+strconv.FormatInt(now.UnixMilli(), 10), nil)
	if err != nil {
		return 0, err
	}
	if status != http.StatusOK {
		return 0, gatewayErrorFrom(status, body)
	}
	var payload struct {
		SysTime string `json:"sys_time"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return 0, fmt.Errorf("读取服务器时间失败: %w", err)
	}
	server, ok := parseServerTime(payload.SysTime)
	if !ok {
		return 0, fmt.Errorf("无法解析 UC 网关服务器时间")
	}
	return server.UnixMilli() - now.UnixMilli(), nil
}

func int64Value(value any) (int64, bool) {
	switch v := value.(type) {
	case float64:
		return int64(v), true
	case json.Number:
		n, err := v.Int64()
		return n, err == nil
	case string:
		n, err := strconv.ParseInt(v, 10, 64)
		return n, err == nil
	case int64:
		return v, true
	case int:
		return int64(v), true
	default:
		return 0, false
	}
}

func parseServerTime(text string) (time.Time, bool) {
	for _, layout := range []string{
		"2006-01-02T15:04:05.999999999-0700",
		time.RFC3339Nano,
		"2006-01-02T15:04:05.999999999Z0700",
		"2006-01-02 15:04:05",
	} {
		if parsed, err := time.Parse(layout, strings.TrimSpace(text)); err == nil {
			return parsed, true
		}
	}
	return time.Time{}, false
}
