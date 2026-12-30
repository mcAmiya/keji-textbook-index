package smartedu

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestProfileReturnsOnlyOfficialAvatar(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), `MAC id="profile-test-token",nonce="`) {
			t.Errorf("missing MAC Authorization header: %q", r.Header.Get("Authorization"))
		}
		if r.Header.Get("SDP-APP-ID") != profileAppID || r.Header.Get("Origin") != "https://basic.smartedu.cn" {
			t.Errorf("missing official account headers")
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1.1/users/user-123":
			if r.URL.RawQuery != "with_ext=false" {
				t.Errorf("unexpected account query: %q", r.URL.RawQuery)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"nick_name":   "  官方账号昵称  ",
				"avatar_data": "https://bdcs-file-1.ykt.cbern.com.cn/edu_product/avatar.png",
				"real_name":   "不得展示的真实姓名",
				"mobile":      "13800000000",
				"email":       "private@example.invalid",
				"user_id":     "user-123",
			})
		case "/v1.1/users/user-123/person_account":
			t.Error("profile lookup must not request extra account data")
			http.Error(w, "unexpected request", http.StatusInternalServerError)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := NewClient()
	client.GatewayBaseURL = server.URL
	client.HTTP = server.Client()
	client.Now = func() time.Time { return time.Unix(1700000000, 0) }
	creds := &Credentials{Token: map[string]any{
		"access_token": "profile-test-token", "mac_key": "profile-test-key", "user_id": "user-123",
		"real_name": "credentials must not be returned either",
	}}
	profile, err := client.Profile(context.Background(), creds)
	if err != nil {
		t.Fatalf("Profile: %v", err)
	}
	if profile.AvatarURL != "https://bdcs-file-1.ykt.cbern.com.cn/edu_product/avatar.png" {
		t.Fatalf("unexpected whitelisted profile: %+v", profile)
	}
	encoded, _ := json.Marshal(profile)
	if strings.Contains(string(encoded), "nickname") || strings.Contains(string(encoded), "官方账号昵称") {
		t.Fatalf("profile response must not contain a nickname: %s", encoded)
	}
	for _, prohibited := range []string{"真实姓名", "不得展示", "13800000000", "13900000000", "000000000000000000", "private@example.invalid", "profile-test-token", "profile-test-key", "user-123"} {
		if strings.Contains(string(encoded), prohibited) {
			t.Fatalf("profile response leaked %q: %s", prohibited, encoded)
		}
	}
}

func TestProfileKeepsNonOfficialAvatarEmptyAndRejectsExpiredLogin(t *testing.T) {
	var mode atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if mode.Load() == 1 {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"UC/AUTH_INVALID_TOKEN","real_name":"private"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1.1/users/user-123" {
			_, _ = w.Write([]byte(`{"avatar_data":"https://evil.example/avatar.png","real_name":"private"}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	client := NewClient()
	client.GatewayBaseURL = server.URL
	client.HTTP = server.Client()
	creds := &Credentials{Token: map[string]any{"access_token": "token", "mac_key": "key", "user_id": "user-123"}}
	profile, err := client.Profile(context.Background(), creds)
	if err != nil || profile.AvatarURL != "" {
		t.Fatalf("unexpected profile / unsafe avatar: %+v, %v", profile, err)
	}
	mode.Store(1)
	if _, err := client.Profile(context.Background(), creds); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("401 error = %v, want ErrUnauthorized", err)
	}
	if _, err := client.Profile(context.Background(), &Credentials{Token: map[string]any{"access_token": "token", "mac_key": "key"}}); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("missing user id error = %v, want ErrUnauthorized", err)
	}
}
