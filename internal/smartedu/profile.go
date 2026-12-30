package smartedu

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const profileAppID = "e5649925-441d-4a53-b525-51a2f1c4e0a8"

// Profile contains only the avatar that the user interface is allowed to
// display. Other fields returned by UC, including names and nicknames, are
// discarded while decoding and never leave this package.
type Profile struct {
	AvatarURL string `json:"avatar_url"`
}

type accountSummary struct {
	AvatarData string `json:"avatar_data"`
}

// UserID returns the stable account identifier used only to address official
// account endpoints. It is never sent to the browser.
func (c *Credentials) UserID() string {
	if c == nil {
		return ""
	}
	switch value := c.Token["user_id"].(type) {
	case string:
		return strings.TrimSpace(value)
	case json.Number:
		return value.String()
	case float64:
		return strconv.FormatInt(int64(value), 10)
	default:
		return ""
	}
}

func validAvatarURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if host != "cbern.com.cn" && !strings.HasSuffix(host, ".cbern.com.cn") && !strings.HasSuffix(host, ".ykt.eduyun.cn") {
		return ""
	}
	return u.String()
}

func (c *Client) profileRequest(ctx context.Context, creds *Credentials, path string) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.gateway()+path, nil)
	if err != nil {
		return 0, nil, fmt.Errorf("创建账号资料请求失败")
	}
	header, err := creds.AuthorizationHeader(req, c.clock())
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", header)
	req.Header.Set("SDP-APP-ID", profileAppID)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	req.Header.Set("Origin", "https://basic.smartedu.cn")
	req.Header.Set("Referer", "https://basic.smartedu.cn/")
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("无法连接官方账号服务")
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return resp.StatusCode, nil, fmt.Errorf("读取官方账号资料失败")
	}
	return resp.StatusCode, raw, nil
}

// Profile verifies the saved login against UC and returns only the official
// avatar URL. A 401/403 maps to ErrUnauthorized without exposing the gateway
// response, which can contain account details.
func (c *Client) Profile(ctx context.Context, creds *Credentials) (Profile, error) {
	if err := creds.validate(); err != nil {
		return Profile{}, ErrUnauthorized
	}
	uid := creds.UserID()
	if uid == "" || strings.ContainsAny(uid, "/?#") || strings.ContainsAny(uid, " \t\r\n") {
		return Profile{}, ErrUnauthorized
	}
	status, body, err := c.profileRequest(ctx, creds, "/v1.1/users/"+url.PathEscape(uid)+"?with_ext=false")
	if err != nil {
		return Profile{}, err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return Profile{}, ErrUnauthorized
	}
	if status != http.StatusOK {
		return Profile{}, fmt.Errorf("官方账号服务暂时不可用")
	}
	var account accountSummary
	if err := json.Unmarshal(body, &account); err != nil {
		return Profile{}, fmt.Errorf("官方账号服务返回了无效资料")
	}
	return Profile{AvatarURL: validAvatarURL(account.AvatarData)}, nil
}
