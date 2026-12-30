package smartedu

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func redirectToServer(t *testing.T, server *httptest.Server) *http.Client {
	t.Helper()
	return &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		clone := req.Clone(req.Context())
		clone.URL.Scheme = "http"
		clone.URL.Host = strings.TrimPrefix(server.URL, "http://")
		return http.DefaultTransport.RoundTrip(clone)
	})}
}

func TestProbePublicObjectUsesOnlyRangeHeaders(t *testing.T) {
	const digest = "0123456789abcdef0123456789abcdef"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "bytes=0-0" {
			t.Errorf("Range = %q, want bytes=0-0", r.Header.Get("Range"))
		}
		if r.Header.Get("X-ND-AUTH") != "" || r.URL.Query().Get("accessToken") != "" {
			t.Errorf("public probe unexpectedly sent credentials")
		}
		w.Header().Set("Content-Range", "bytes 0-0/17675820")
		w.Header().Set("ETag", `"`+digest+`"`)
		w.Header().Set("Last-Modified", "Tue, 18 Aug 2026 04:25:30 GMT")
		w.Header().Set("x-amz-meta-mtime", "1787036730")
		w.WriteHeader(http.StatusPartialContent)
	}))
	defer server.Close()
	rawURL := "https://r1-ndr.ykt.cbern.com.cn/edu_product/esp/assets/example.pkg/current.pdf"
	info, err := Probe(context.Background(), rawURL, "", redirectToServer(t, server))
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	if info.URL != rawURL || info.Size != 17675820 || info.MD5 != digest || info.Authenticated {
		t.Fatalf("unexpected info: %+v", info)
	}
	if info.ObjectTime != time.Unix(1787036730, 0).UTC().Format(time.RFC3339) {
		t.Fatalf("ObjectTime = %q", info.ObjectTime)
	}
	if info.LastModified != "Tue, 18 Aug 2026 04:25:30 GMT" {
		t.Fatalf("LastModified = %q", info.LastModified)
	}
}

func TestProbePrivateObjectFallsBackToTokenQueryWithoutLeakingIt(t *testing.T) {
	const digest = "abcdef0123456789abcdef0123456789"
	const accessToken = "test-access-token-not-real"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Query().Get("accessToken") == accessToken:
			if r.Header.Get("X-ND-AUTH") != "" {
				t.Errorf("legacy query fallback must not mix MAC and accessToken")
			}
			if r.Header.Get("Range") != "bytes=0-0" {
				t.Errorf("fallback Range = %q", r.Header.Get("Range"))
			}
			w.Header().Set("Content-Range", "bytes 0-0/6402313")
			w.Header().Set("ETag", `"`+digest+`"`)
			w.Header().Set("x-amz-meta-mtime", "1667298728")
			w.WriteHeader(http.StatusPartialContent)
		case r.Header.Get("X-ND-AUTH") != "":
			// Exercise the real-world MAC rejection and the query fallback.
			http.Error(w, "<Error><Code>InvalidArgument</Code></Error>", http.StatusBadRequest)
		default:
			http.Error(w, "<Error><Code>AccessDenied</Code></Error>", http.StatusForbidden)
		}
	}))
	defer server.Close()
	tokenPath := filepath.Join(t.TempDir(), "token.json")
	if err := SaveCredentials(tokenPath, &Credentials{
		Token: map[string]any{"access_token": accessToken, "mac_key": "test-mac-key", "user_id": "1"},
	}); err != nil {
		t.Fatalf("SaveCredentials: %v", err)
	}
	rawURL := "https://r1-ndr.ykt.cbern.com.cn/edu_product/esp/assets_document/example.pkg/pdf.pdf"
	info, err := probeWithRewrite(context.Background(), rawURL, tokenPath, redirectToServer(t, server), defaultPrivateURL)
	if err != nil {
		t.Fatalf("probeWithRewrite: %v", err)
	}
	if !info.Authenticated || info.Size != 6402313 || info.MD5 != digest || info.URL != rawURL {
		t.Fatalf("unexpected info: %+v", info)
	}
	if strings.Contains(info.URL, accessToken) || strings.Contains(info.URL, "accessToken") {
		t.Fatalf("probe leaked a tokenized URL: %q", info.URL)
	}
}

func TestProbeMapsMissingAndExpiredCredentials(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Query().Get("accessToken") == "expired":
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
		case r.Header.Get("X-ND-AUTH") != "":
			http.Error(w, "Bad MAC", http.StatusBadRequest)
		default:
			http.Error(w, "AccessDenied", http.StatusForbidden)
		}
	}))
	defer server.Close()
	client := redirectToServer(t, server)
	rawURL := "https://r1-ndr.ykt.cbern.com.cn/edu_product/esp/assets_document/example.pkg/pdf.pdf"

	if _, err := Probe(context.Background(), rawURL, filepath.Join(t.TempDir(), "missing.json"), client); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("missing credentials error = %v, want ErrUnauthorized", err)
	}

	tokenPath := filepath.Join(t.TempDir(), "token.json")
	if err := SaveCredentials(tokenPath, &Credentials{
		Token: map[string]any{"access_token": "expired", "mac_key": "test-mac-key", "user_id": "1"},
	}); err != nil {
		t.Fatalf("SaveCredentials: %v", err)
	}
	_, err := Probe(context.Background(), rawURL, tokenPath, client)
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expired credentials error = %v, want ErrUnauthorized", err)
	}
	if strings.Contains(err.Error(), "expired") {
		t.Fatalf("expired token leaked in error: %v", err)
	}

	presentPath := filepath.Join(t.TempDir(), "token.json")
	if err := SaveCredentials(presentPath, &Credentials{
		Token: map[string]any{"access_token": "valid-unknown-object", "mac_key": "test-mac-key", "user_id": "1"},
	}); err != nil {
		t.Fatalf("SaveCredentials: %v", err)
	}
	server403 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Query().Get("accessToken") != "":
			http.Error(w, "NoSuchKey", http.StatusForbidden)
		case r.Header.Get("X-ND-AUTH") != "":
			http.Error(w, "Bad MAC", http.StatusBadRequest)
		default:
			http.Error(w, "AccessDenied", http.StatusForbidden)
		}
	}))
	defer server403.Close()
	_, err = Probe(context.Background(), rawURL, presentPath, redirectToServer(t, server403))
	if !errors.Is(err, ErrObjectNotFound) {
		t.Fatalf("missing official object error = %v, want ErrObjectNotFound", err)
	}
}
