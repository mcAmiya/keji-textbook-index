package smartedu

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ErrObjectNotFound means an authenticated official object probe returned
// 403/404: that historical storage path does not exist for this book.
var ErrObjectNotFound = errors.New("官方历史对象不存在")

// ErrUnauthorized means the saved official login is invalid or expired.
var ErrUnauthorized = errors.New("官方登录态无效或已过期")

// ObjectInfo is metadata read from an official PDF object with a one-byte
// Range request. No PDF body is saved by a probe.
type ObjectInfo struct {
	URL           string
	Size          int64
	MD5           string
	ObjectTime    string
	LastModified  string
	Authenticated bool
}

type probeStatusError struct {
	Status int
	Body   string
}

func (e *probeStatusError) Error() string {
	body := strings.Join(strings.Fields(e.Body), " ")
	if len(body) > 160 {
		body = body[:160] + "..."
	}
	if body != "" {
		return fmt.Sprintf("探测官方对象失败: HTTP %d (%s)", e.Status, body)
	}
	return fmt.Sprintf("探测官方对象失败: HTTP %d", e.Status)
}

func (e *probeStatusError) Unwrap() error {
	switch e.Status {
	case http.StatusUnauthorized:
		return ErrUnauthorized
	case http.StatusForbidden, http.StatusNotFound:
		return ErrObjectNotFound
	default:
		return nil
	}
}

// Probe reads only response headers for one official PDF URL. Public objects
// are probed anonymously. Private objects use the saved official login with
// the MAC header first and then the legacy accessToken query fallback. The
// returned URL is always the public-looking input URL, never a tokenized one.
func Probe(ctx context.Context, rawURL, tokenPath string, client *http.Client) (ObjectInfo, error) {
	return probeWithRewrite(ctx, rawURL, tokenPath, client, defaultPrivateURL)
}

func probeWithRewrite(ctx context.Context, rawURL, tokenPath string, client *http.Client, toPrivate privateURLRewriter) (ObjectInfo, error) {
	rawURL = strings.TrimSpace(rawURL)
	parsed, err := url.Parse(rawURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return ObjectInfo{}, fmt.Errorf("无效的官方文件地址")
	}
	if client == nil {
		client = defaultDownloadHTTPClient()
	}
	if ctx == nil {
		ctx = context.Background()
	}

	if !strings.Contains(parsed.Hostname(), "-private.") {
		info, err := probeAttempt(ctx, client, rawURL, nil, false)
		if err == nil {
			info.URL = rawURL
			return info, nil
		}
		if ctx.Err() != nil {
			return ObjectInfo{}, ctx.Err()
		}
		var statusErr *probeStatusError
		if !errors.As(err, &statusErr) || statusErr.Status == http.StatusUnauthorized {
			return ObjectInfo{}, err
		}
	}

	privateURL := *parsed
	if err := toPrivate(&privateURL); err != nil {
		return ObjectInfo{}, err
	}
	if tokenPath == "" {
		tokenPath, err = DefaultTokenPath()
		if err != nil {
			return ObjectInfo{}, fmt.Errorf("无法确定官方登录凭据路径: %w: %v", ErrUnauthorized, err)
		}
	}
	creds, err := LoadCredentials(tokenPath)
	if err != nil {
		return ObjectInfo{}, fmt.Errorf("探测历史对象需要官方登录态，但读取登录凭据失败（请先运行 textbook-sync login）: %w: %v", ErrUnauthorized, err)
	}

	signedURL := privateURL.String()
	signed, signedErr := probeAttempt(ctx, client, signedURL, func(req *http.Request) error {
		req.Header.Set("Range", "bytes=0-0")
		return creds.SignRequest(req, time.Now())
	}, true)
	if signedErr == nil {
		signed.URL = rawURL
		return signed, nil
	}
	if ctx.Err() != nil {
		return ObjectInfo{}, ctx.Err()
	}

	queryURL := privateURL
	query := queryURL.Query()
	query.Set("accessToken", creds.AccessToken())
	queryURL.RawQuery = query.Encode()
	info, queryErr := probeAttempt(ctx, client, queryURL.String(), nil, true)
	if queryErr == nil {
		// Never return the token-bearing URL from this function.
		info.URL = rawURL
		return info, nil
	}
	return ObjectInfo{}, queryErr
}

func probeAttempt(ctx context.Context, client *http.Client, rawURL string, modify func(*http.Request) error, authenticated bool) (ObjectInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return ObjectInfo{}, fmt.Errorf("创建对象探测请求失败")
	}
	req.Header.Set("User-Agent", downloadUserAgent)
	req.Header.Set("Accept", "application/pdf,*/*")
	req.Header.Set("Range", "bytes=0-0")
	if modify != nil {
		if err := modify(req); err != nil {
			return ObjectInfo{}, err
		}
	}
	resp, err := client.Do(req)
	if err != nil {
		return ObjectInfo{}, fmt.Errorf("探测官方对象失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return ObjectInfo{}, &probeStatusError{Status: resp.StatusCode, Body: string(body)}
	}

	info := ObjectInfo{LastModified: strings.TrimSpace(resp.Header.Get("Last-Modified")), Authenticated: authenticated}
	if resp.StatusCode == http.StatusPartialContent {
		match := contentRangePattern.FindStringSubmatch(strings.TrimSpace(resp.Header.Get("Content-Range")))
		if len(match) != 4 {
			return ObjectInfo{}, fmt.Errorf("官方对象返回了不完整的范围响应")
		}
		start, end, total := int64(0), int64(0), int64(0)
		_, _ = fmt.Sscan(match[1], &start)
		_, _ = fmt.Sscan(match[2], &end)
		_, _ = fmt.Sscan(match[3], &total)
		if start != 0 || end < 0 || total <= 0 {
			return ObjectInfo{}, fmt.Errorf("官方对象返回了无效的范围响应")
		}
		info.Size = total
	} else {
		if resp.ContentLength <= 0 {
			return ObjectInfo{}, fmt.Errorf("官方对象没有返回可用的文件大小")
		}
		info.Size = resp.ContentLength
	}

	etag := strings.Trim(strings.TrimSpace(resp.Header.Get("ETag")), `"`)
	etag = strings.TrimPrefix(etag, "W/")
	etag = strings.Trim(etag, `"`)
	if etag != "" {
		info.MD5 = etag
	} else {
		info.MD5 = strings.Trim(strings.TrimSpace(resp.Header.Get("x-amz-meta-md5")), `"`)
	}
	if raw := strings.TrimSpace(resp.Header.Get("x-amz-meta-mtime")); raw != "" {
		if n, parseErr := strconv.ParseInt(raw, 10, 64); parseErr == nil && n > 0 {
			if n > 1_000_000_000_000 {
				n /= 1000
			}
			info.ObjectTime = time.Unix(n, 0).UTC().Format(time.RFC3339)
		}
	}
	if info.ObjectTime == "" && info.LastModified != "" {
		if parsedTime, parseErr := http.ParseTime(info.LastModified); parseErr == nil {
			info.ObjectTime = parsedTime.UTC().Format(time.RFC3339)
		}
	}
	return info, nil
}
