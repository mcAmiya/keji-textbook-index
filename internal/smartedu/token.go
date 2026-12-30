package smartedu

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Credentials is the decrypted UC login token. It is stored only at the
// user's token path with mode 0600; neither state nor site data contains it.
type Credentials struct {
	Token   map[string]any `json:"token"`
	DiffMS  int64          `json:"diff_ms"`
	SavedAt string         `json:"saved_at,omitempty"`
}

// AccessToken returns the OAuth bearer-like identifier used in X-ND-AUTH.
func (c *Credentials) AccessToken() string {
	if c == nil {
		return ""
	}
	value, _ := c.Token["access_token"].(string)
	return value
}

// MacKey returns the decrypted HMAC key for X-ND-AUTH.
func (c *Credentials) MacKey() string {
	if c == nil {
		return ""
	}
	value, _ := c.Token["mac_key"].(string)
	return value
}

func (c *Credentials) validate() error {
	if c == nil || c.AccessToken() == "" || c.MacKey() == "" {
		return fmt.Errorf("登录凭据缺少 access_token 或 mac_key")
	}
	return nil
}

// DefaultTokenPath puts credentials in the user's config directory, never in
// the repository. macOS: ~/Library/Application Support/textbook-sync/token.json.
func DefaultTokenPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("无法确定用户配置目录: %w", err)
	}
	return filepath.Join(dir, "textbook-sync", "token.json"), nil
}

// SaveCredentials writes the token atomically with owner-only permissions.
func SaveCredentials(path string, creds *Credentials) error {
	if err := creds.validate(); err != nil {
		return err
	}
	if path == "" {
		return fmt.Errorf("登录凭据路径为空")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("创建登录凭据目录失败: %w", err)
	}
	data, err := json.MarshalIndent(creds, "", "  ")
	if err != nil {
		return fmt.Errorf("编码登录凭据失败: %w", err)
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(dir, ".token-*.tmp")
	if err != nil {
		return fmt.Errorf("创建登录凭据临时文件失败: %w", err)
	}
	tmpPath := tmp.Name()
	keep := false
	defer func() {
		if !keep {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("设置登录凭据权限失败: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("写入登录凭据失败: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("同步登录凭据失败: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("关闭登录凭据失败: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("保存登录凭据失败: %w", err)
	}
	keep = true
	return nil
}

// LoadCredentials reads and validates a token created by login.
func LoadCredentials(path string) (*Credentials, error) {
	if path == "" {
		return nil, fmt.Errorf("登录凭据路径为空")
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("读取登录凭据失败: %w", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("登录凭据文件权限过于宽松，请执行 chmod 600 %s", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取登录凭据失败: %w", err)
	}
	var creds Credentials
	if err := json.Unmarshal(data, &creds); err != nil {
		return nil, fmt.Errorf("登录凭据文件格式无效")
	}
	if err := creds.validate(); err != nil {
		return nil, err
	}
	return &creds, nil
}

// SignRequest adds the official X-ND-AUTH MAC header. The access token and
// mac_key are never logged here.
func (c *Credentials) SignRequest(req *http.Request, now time.Time) error {
	header, err := c.AuthorizationHeader(req, now)
	if err != nil {
		return err
	}
	req.Header.Set("X-ND-AUTH", header)
	return nil
}

// AuthorizationHeader creates the standard UC MAC authorization value. It is
// used by the UC account API; download hosts use the equivalent X-ND-AUTH
// header set by SignRequest.
func (c *Credentials) AuthorizationHeader(req *http.Request, now time.Time) (string, error) {
	if err := c.validate(); err != nil {
		return "", err
	}
	if req == nil || req.URL == nil {
		return "", fmt.Errorf("无法为空的请求签名")
	}
	const alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	randomPart := make([]byte, 8)
	for i := range randomPart {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		if err != nil {
			return "", fmt.Errorf("生成签名随机数失败: %w", err)
		}
		randomPart[i] = alphabet[n.Int64()]
	}
	nonce := strconv.FormatInt(now.UnixMilli()+c.DiffMS, 10) + ":" + string(randomPart)
	authority := req.URL.Hostname()
	port := req.URL.Port()
	if port != "" && !((req.URL.Scheme == "http" && port == "80") || (req.URL.Scheme == "https" && port == "443")) {
		authority += ":" + port
	}
	relative := req.URL.EscapedPath()
	if relative == "" {
		relative = "/"
	}
	if req.URL.RawQuery != "" {
		relative += "?" + req.URL.RawQuery
	}
	signingText := nonce + "\n" + strings.ToUpper(req.Method) + "\n" + relative + "\n" + authority + "\n"
	mac := hmac.New(sha256.New, []byte(c.MacKey()))
	_, _ = io.WriteString(mac, signingText)
	signature := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	return fmt.Sprintf(`MAC id="%s",nonce="%s",mac="%s"`, c.AccessToken(), nonce, signature), nil
}

// redactURL removes query values, used only in error messages.
func redactURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "官方文件地址"
	}
	u.RawQuery = ""
	u.Fragment = ""
	u.User = nil
	return u.String()
}
