package smartedu

import (
	"bytes"
	"context"
	"crypto/des"
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func encryptForTest(t *testing.T, plain, key string) string {
	t.Helper()
	block, err := des.NewCipher([]byte(key))
	if err != nil {
		t.Fatal(err)
	}
	pad := des.BlockSize - len(plain)%des.BlockSize
	data := append([]byte(plain), bytes.Repeat([]byte{byte(pad)}, pad)...)
	out := make([]byte, len(data))
	for off := 0; off < len(data); off += des.BlockSize {
		block.Encrypt(out[off:off+des.BlockSize], data[off:off+des.BlockSize])
	}
	return base64.StdEncoding.EncodeToString(out)
}

func TestGenerateDeviceIDUsesOfficialChecksum(t *testing.T) {
	random := bytes.NewReader([]byte{0x00, 0x11, 0x22, 0x33, 0x44, 0x55, 0x46, 0x77, 0x88, 0x99, 0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff})
	got, err := GenerateDeviceID(random)
	if err != nil {
		t.Fatal(err)
	}
	raw := "Mac/Chrome131/00112233-4455-4677-8899-aabbccddeeff"
	salt := []byte{0xA3, 0xAC, 0xA1, 0xA3, 0x66, 0x64, 0x6A, 0x66, 0x2C, 0x6A, 0x6B, 0x67, 0x66, 0x6B, 0x6C}
	sum := md5.Sum(append([]byte(raw), salt...))
	check := base64.StdEncoding.EncodeToString([]byte(hex.EncodeToString(sum[:])))[2]
	want := string(check) + "w" + raw
	if got != want {
		t.Fatalf("device id = %q, want %q", got, want)
	}
	if !regexp.MustCompile(`^.wMac/Chrome131/[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`).MatchString(got) {
		t.Fatalf("unexpected device id shape: %q", got)
	}
}

func TestLoginOfficialQRProtocol(t *testing.T) {
	const sessionKey = "12345678"
	polls := 0
	serverTime := time.Now().Add(5 * time.Second).Format("2006-01-02T15:04:05.000-0700")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("SDP-APP-ID") != "" {
			t.Errorf("QR flow must not send SDP-APP-ID: %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Accept") != "application/json" {
			t.Errorf("missing Accept header on %s", r.URL.Path)
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1.1/sessions":
			var body struct {
				DeviceID string `json:"device_id"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || !strings.Contains(body.DeviceID, "wMac/Chrome131/") {
				t.Errorf("bad session device id: %q", body.DeviceID)
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"session_id":"session-123","session_key":"12345678","is_normal":true}`)
		case r.Method == http.MethodPost && r.URL.Path == "/v1.1/qr_tickets":
			_, _ = io.WriteString(w, fmt.Sprintf(`{"ticket":"ticket-abc","expire_at":%d}`, time.Now().Add(120*time.Second).UnixMilli()))
		case r.Method == http.MethodGet && r.URL.Path == "/v1.1/qr_tickets/ticket-abc/sessions/session-123/status_info":
			polls++
			if polls == 1 {
				_, _ = io.WriteString(w, `{"status":0,"data":null}`)
				return
			}
			if polls == 2 {
				_, _ = io.WriteString(w, `{"status":1,"data":null}`)
				return
			}
			payload := map[string]any{
				"access_token":  "access-test",
				"mac_key":       encryptForTest(t, "mac-secret", sessionKey),
				"refresh_token": "refresh-test",
				"user_id":       encryptForTest(t, "user-xyz", sessionKey),
				"account_id":    "123456789",
				"server_time":   serverTime,
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"status": 2, "data": payload})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := NewClient()
	client.GatewayBaseURL = server.URL
	client.QRBaseURL = "https://qr.example.test/login?ticket="
	client.HTTP = server.Client()
	client.PollInterval = time.Millisecond
	var qr, status bytes.Buffer
	creds, err := client.Login(context.Background(), LoginOptions{QRWriter: &qr, StatusWriter: &status})
	if err != nil {
		t.Fatal(err)
	}
	if creds.AccessToken() != "access-test" || creds.MacKey() != "mac-secret" {
		t.Fatalf("token was not decrypted correctly: access=%q mac=%q", creds.AccessToken(), creds.MacKey())
	}
	if creds.Token["user_id"] != "user-xyz" || creds.Token["account_id"] != "123456789" || creds.Token["refresh_token"] != "refresh-test" {
		t.Fatalf("token fields incorrect: %+v", creds.Token)
	}
	if creds.DiffMS < 3500 || creds.DiffMS > 8000 {
		t.Fatalf("server time diff = %dms, want about +5s", creds.DiffMS)
	}
	if polls != 3 {
		t.Fatalf("polls = %d, want 3", polls)
	}
	if strings.TrimSpace(qr.String()) != "https://qr.example.test/login?ticket=ticket-abc" {
		t.Fatalf("QR URL = %q", qr.String())
	}
	if !strings.Contains(status.String(), "已扫码") {
		t.Fatalf("scanned prompt missing: %q", status.String())
	}
	// The decrypted token must never retain the transient session key.
	if _, ok := creds.Token["session_key"]; ok {
		t.Fatal("credentials unexpectedly contain session_key")
	}
	if creds.Token["mac_key"] == sessionKey || creds.Token["user_id"] == sessionKey {
		t.Fatal("DES layer was not decrypted")
	}
}

func TestLoginRejectionAndExpiredTicket(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{name: "rejected", status: 200, body: `{"status":3,"data":null}`, want: "拒绝授权"},
		{name: "expired", status: 400, body: `{"code":"UC/INVALID_TICKET","message":"无效的ticket"}`, want: "重新运行 login"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1.1/sessions":
					w.WriteHeader(http.StatusCreated)
					_, _ = io.WriteString(w, `{"session_id":"s","session_key":"12345678"}`)
				case "/v1.1/qr_tickets":
					_, _ = io.WriteString(w, `{"ticket":"t","expire_at":`+fmt.Sprint(time.Now().Add(time.Minute).UnixMilli())+`}`)
				default:
					w.WriteHeader(tc.status)
					_, _ = io.WriteString(w, tc.body)
				}
			}))
			defer server.Close()
			client := NewClient()
			client.GatewayBaseURL = server.URL
			client.HTTP = server.Client()
			client.PollInterval = time.Millisecond
			_, err := client.Login(context.Background(), LoginOptions{})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("login error = %v, want containing %q", err, tc.want)
			}
		})
	}
}

func TestTokenStorageAndFilePermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private", "token.json")
	original := &Credentials{Token: map[string]any{"access_token": "a", "mac_key": "m", "user_id": "u"}, DiffMS: 1234, SavedAt: time.Now().UTC().Format(time.RFC3339)}
	if err := SaveCredentials(path, original); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("token permissions = %o, want 600", info.Mode().Perm())
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "session_key") {
		t.Fatal("stored token contains session_key")
	}
	loaded, err := LoadCredentials(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.AccessToken() != "a" || loaded.MacKey() != "m" || loaded.DiffMS != 1234 {
		t.Fatalf("loaded credentials = %+v", loaded)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadCredentials(path); err == nil || !strings.Contains(err.Error(), "chmod 600") {
		t.Fatalf("expected unsafe permission error, got %v", err)
	}
}

func TestSignRequestMAC(t *testing.T) {
	creds := &Credentials{Token: map[string]any{"access_token": "access-test", "mac_key": "mac-secret"}, DiffMS: 1000}
	req, err := http.NewRequest(http.MethodGet, "http://example.test:8080/path/a%20b.pdf?x=1&name=%E4%B8%AD", nil)
	if err != nil {
		t.Fatal(err)
	}
	at := time.UnixMilli(1767000000000)
	if err := creds.SignRequest(req, at); err != nil {
		t.Fatal(err)
	}
	header := req.Header.Get("X-ND-AUTH")
	match := regexp.MustCompile(`^MAC id="access-test",nonce="(\d+):([0-9A-Z]{8})",mac="([^"]+)"$`).FindStringSubmatch(header)
	if len(match) != 4 {
		t.Fatalf("unexpected X-ND-AUTH shape: %q", header)
	}
	if match[1] != "1767000001000" {
		t.Fatalf("nonce milliseconds = %s", match[1])
	}
	nonce := match[1] + ":" + match[2]
	signingText := nonce + "\nGET\n/path/a%20b.pdf?x=1&name=%E4%B8%AD\nexample.test:8080\n"
	mac := hmac.New(sha256.New, []byte("mac-secret"))
	_, _ = io.WriteString(mac, signingText)
	want := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(match[3]), []byte(want)) {
		t.Fatalf("MAC = %s, want %s", match[3], want)
	}
}

func pdfBytes(label string) []byte {
	return []byte("%PDF-1.7\n" + label + "\n%%EOF\n")
}

func TestDownloadPublicAndAuthenticatedFallbacks(t *testing.T) {
	const accessToken = "TOPSECRET-access-token"
	payload := pdfBytes("official legacy textbook")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/public.pdf":
			_, _ = w.Write(pdfBytes("public current"))
		case "/private.pdf":
			if r.Header.Get("X-ND-AUTH") == "" || r.Header.Get("Range") != "bytes=0-" {
				w.WriteHeader(http.StatusForbidden)
				_, _ = io.WriteString(w, "AccessDenied")
				return
			}
			w.Header().Set("Content-Range", fmt.Sprintf("bytes 0-%d/%d", len(payload)-1, len(payload)))
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(payload)
		case "/private-old.pdf":
			if r.URL.Query().Get("accessToken") == accessToken && r.Header.Get("X-ND-AUTH") == "" {
				_, _ = w.Write(payload)
				return
			}
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"code":"InvalidArgument"}`)
		case "/denied.pdf":
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, "AccessDenied")
		case "/notpdf.pdf":
			_, _ = io.WriteString(w, "<html>not a pdf</html>")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	tokenPath := filepath.Join(t.TempDir(), "token.json")
	if err := SaveCredentials(tokenPath, &Credentials{Token: map[string]any{"access_token": accessToken, "mac_key": "mac-secret"}}); err != nil {
		t.Fatal(err)
	}
	t.Run("public", func(t *testing.T) {
		out := filepath.Join(t.TempDir(), "nested", "current.pdf")
		result, err := Download(context.Background(), server.URL+"/public.pdf", out, filepath.Join(t.TempDir(), "missing.json"), server.Client())
		if err != nil {
			t.Fatal(err)
		}
		if result.Authenticated || result.Bytes != int64(len(pdfBytes("public current"))) || result.Path != out {
			t.Fatalf("public result = %+v", result)
		}
		got, _ := os.ReadFile(out)
		if !bytes.Equal(got, pdfBytes("public current")) {
			t.Fatalf("saved bytes = %q", got)
		}
	})
	t.Run("signed MAC fallback and complete 206", func(t *testing.T) {
		out := filepath.Join(t.TempDir(), "old.pdf")
		result, err := downloadWithRewrite(context.Background(), server.URL+"/private.pdf", out, tokenPath, server.Client(), func(u *url.URL) error { return nil })
		if err != nil {
			t.Fatal(err)
		}
		if !result.Authenticated || result.Bytes != int64(len(payload)) {
			t.Fatalf("signed result = %+v", result)
		}
		got, _ := os.ReadFile(out)
		if !bytes.Equal(got, payload) {
			t.Fatal("signed download content mismatch")
		}
	})
	t.Run("legacy accessToken query fallback", func(t *testing.T) {
		out := filepath.Join(t.TempDir(), "legacy.pdf")
		rewrite := func(u *url.URL) error { u.Path = "/private-old.pdf"; return nil }
		result, err := downloadWithRewrite(context.Background(), server.URL+"/old.pdf", out, tokenPath, server.Client(), rewrite)
		if err != nil {
			t.Fatal(err)
		}
		if !result.Authenticated || result.Bytes != int64(len(payload)) {
			t.Fatalf("legacy result = %+v", result)
		}
		got, _ := os.ReadFile(out)
		if !bytes.Equal(got, payload) {
			t.Fatal("legacy download content mismatch")
		}
	})
	t.Run("missing login is explained without leaking", func(t *testing.T) {
		out := filepath.Join(t.TempDir(), "old.pdf")
		_, err := downloadWithRewrite(context.Background(), server.URL+"/private.pdf", out, filepath.Join(t.TempDir(), "missing.json"), server.Client(), func(u *url.URL) error { return nil })
		if err == nil || !strings.Contains(err.Error(), "textbook-sync login") {
			t.Fatalf("missing token error = %v", err)
		}
	})
	t.Run("denied never leaks access token", func(t *testing.T) {
		out := filepath.Join(t.TempDir(), "denied.pdf")
		_, err := downloadWithRewrite(context.Background(), server.URL+"/denied.pdf", out, tokenPath, server.Client(), func(u *url.URL) error { return nil })
		if err == nil || !strings.Contains(err.Error(), "HTTP 403") {
			t.Fatalf("denied error = %v", err)
		}
		if strings.Contains(err.Error(), accessToken) {
			t.Fatalf("error leaked access token: %v", err)
		}
		if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
			t.Fatalf("failed download left output file behind")
		}
	})
	t.Run("html is rejected", func(t *testing.T) {
		out := filepath.Join(t.TempDir(), "notpdf.pdf")
		_, err := Download(context.Background(), server.URL+"/notpdf.pdf", out, "", server.Client())
		if err == nil || !strings.Contains(err.Error(), "不是 PDF") {
			t.Fatalf("non-PDF error = %v", err)
		}
		if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
			t.Fatal("non-PDF response was published")
		}
	})
}

func TestDefaultPrivateURL(t *testing.T) {
	u, _ := url.Parse("https://r1-ndr.ykt.cbern.com.cn/edu_product/esp/assets/id.pkg/pdf.pdf?a=1")
	if err := defaultPrivateURL(u); err != nil {
		t.Fatal(err)
	}
	if u.Host != "r1-ndr-private.ykt.cbern.com.cn" || u.RawQuery != "a=1" || u.Path != "/edu_product/esp/assets/id.pkg/pdf.pdf" {
		t.Fatalf("private URL = %s", u)
	}
	if err := defaultPrivateURL(u); err != nil || u.Host != "r1-ndr-private.ykt.cbern.com.cn" {
		t.Fatalf("already-private URL should be idempotent: %s, %v", u, err)
	}
	other, _ := url.Parse("https://example.com/file.pdf")
	if err := defaultPrivateURL(other); err == nil {
		t.Fatal("non-official host should not be rewritten")
	}
}
