package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// 在内存中验证局域网默认行为，不依赖运行测试电脑的实际网卡。
func TestLocalNetworkOnly(t *testing.T) {
	handler := localNetworkOnly(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	for _, tc := range []struct {
		peer string
		want int
	}{
		{"127.0.0.1:8022", 204},
		{"[::1]:8022", 204},
		{"10.3.14.9:8022", 204},
		{"172.24.2.3:8022", 204},
		{"192.168.0.28:8022", 204},
		{"169.254.14.1:8022", 204},
		{"[::ffff:192.168.0.211]:8022", 204},
		{"[fd2d::192]:8022", 204},
		{"[fe80::42%en0]:8022", 204},
		{"192.0.2.1:8022", 403},
		{"[2001:db8::1]:8022", 403},
		{"missing", 403},
	} {
		t.Run(tc.peer, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/books", nil)
			req.RemoteAddr = tc.peer
			req.Header.Set("X-Forwarded-For", "127.0.0.1")
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("status = %d, want %d", w.Code, tc.want)
			}
		})
	}
}
