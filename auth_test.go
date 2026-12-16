package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func withUser(r *http.Request, u *User) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), userKey, u))
}

func ok(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }

func TestValidateRegister(t *testing.T) {
	tests := []struct {
		name, email, password string
		valid                 bool
	}{
		{"Budi", "budi@gos.test", "rahasia123", true},
		{"", "budi@gos.test", "rahasia123", false},
		{strings.Repeat("a", 101), "budi@gos.test", "rahasia123", false},
		{"Budi", "bukan-email", "rahasia123", false},
		{"Budi", "Budi <budi@gos.test>", "rahasia123", false},
		{"Budi", "budi@gos.test", "pendek", false},
		{"Budi", "budi@gos.test", strings.Repeat("a", 73), false},
	}
	for _, tt := range tests {
		got := validateRegister(tt.name, tt.email, tt.password) == ""
		if got != tt.valid {
			t.Errorf("validateRegister(%q, %q, %d karakter) valid = %v, want %v",
				tt.name, tt.email, len(tt.password), got, tt.valid)
		}
	}
}

func TestHashToken(t *testing.T) {
	h := hashToken("token-a")
	if len(h) != 64 || h == "token-a" {
		t.Fatalf("hash tidak valid: %q", h)
	}
	if h != hashToken("token-a") || h == hashToken("token-b") {
		t.Fatal("hash harus sama untuk token sama dan beda untuk token beda")
	}
}

func TestSessionToken(t *testing.T) {
	api := httptest.NewRequest("GET", "/api/rooms", nil)
	api.Header.Set("Authorization", "Bearer abc")
	api.AddCookie(&http.Cookie{Name: sessionCookie, Value: "dari-cookie"})
	if got := sessionToken(api); got != "abc" {
		t.Errorf("API harus memakai Bearer, dapat %q", got)
	}

	apiCookieOnly := httptest.NewRequest("GET", "/api/rooms", nil)
	apiCookieOnly.AddCookie(&http.Cookie{Name: sessionCookie, Value: "dari-cookie"})
	if got := sessionToken(apiCookieOnly); got != "" {
		t.Errorf("API tidak boleh menerima cookie, dapat %q", got)
	}

	web := httptest.NewRequest("GET", "/", nil)
	web.Header.Set("Authorization", "Bearer abc")
	web.AddCookie(&http.Cookie{Name: sessionCookie, Value: "dari-cookie"})
	if got := sessionToken(web); got != "dari-cookie" {
		t.Errorf("web harus memakai cookie, dapat %q", got)
	}
}

func TestRequireLoginAndAdmin(t *testing.T) {
	if err := loadTemplates(); err != nil {
		t.Fatal(err)
	}
	customer := &User{ID: 1, Role: "customer"}
	admin := &User{ID: 2, Role: "admin"}

	tests := []struct {
		name    string
		handler http.HandlerFunc
		path    string
		user    *User
		want    int
	}{
		{"web tanpa login diarahkan ke login", requireLogin(ok), "/dashboard", nil, http.StatusSeeOther},
		{"API tanpa token 401", requireLogin(ok), "/api/bookings", nil, http.StatusUnauthorized},
		{"customer yang login boleh", requireLogin(ok), "/dashboard", customer, http.StatusOK},
		{"customer ke halaman admin 403", requireAdmin(ok), "/admin/rooms", customer, http.StatusForbidden},
		{"customer ke API admin 403", requireAdmin(ok), "/api/rooms", customer, http.StatusForbidden},
		{"admin boleh", requireAdmin(ok), "/admin/rooms", admin, http.StatusOK},
		{"admin tanpa login 401", requireAdmin(ok), "/api/rooms", nil, http.StatusUnauthorized},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", tt.path, nil)
			if tt.user != nil {
				r = withUser(r, tt.user)
			}
			w := httptest.NewRecorder()
			tt.handler(w, r)
			if w.Code != tt.want {
				t.Fatalf("status %d, want %d", w.Code, tt.want)
			}
		})
	}
}

func TestLimiterAllow(t *testing.T) {
	l := newLimiter(5, time.Minute)
	start := time.Now()
	for i := 1; i <= 5; i++ {
		if !l.allow("1.2.3.4", start) {
			t.Fatalf("percobaan ke-%d harus diizinkan", i)
		}
	}
	if l.allow("1.2.3.4", start) {
		t.Fatal("percobaan ke-6 harus ditolak")
	}
	if !l.allow("5.6.7.8", start) {
		t.Fatal("IP lain tidak boleh ikut diblokir")
	}
	if !l.allow("1.2.3.4", start.Add(time.Minute)) {
		t.Fatal("setelah satu menit harus diizinkan lagi")
	}
}

func TestRateLimitResponse(t *testing.T) {
	h := rateLimit(1, time.Minute, ok)
	for i, want := range []int{http.StatusOK, http.StatusTooManyRequests} {
		w := httptest.NewRecorder()
		h(w, httptest.NewRequest("POST", "/api/login", nil))
		if w.Code != want {
			t.Fatalf("request ke-%d: status %d, want %d", i+1, w.Code, want)
		}
		if want == http.StatusTooManyRequests && w.Header().Get("Retry-After") != "60" {
			t.Fatalf("Retry-After = %q, want 60", w.Header().Get("Retry-After"))
		}
	}
}

func TestSecurityHeaders(t *testing.T) {
	w := httptest.NewRecorder()
	securityHeaders(http.HandlerFunc(ok)).ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	for _, name := range []string{"Content-Security-Policy", "X-Content-Type-Options", "X-Frame-Options", "Referrer-Policy"} {
		if w.Header().Get(name) == "" {
			t.Errorf("header %s tidak ada", name)
		}
	}
}

func TestCrossOriginPostRejected(t *testing.T) {
	h := (&App{}).routes()

	tests := []struct {
		site string
		want int
	}{
		{"cross-site", http.StatusForbidden},
		{"same-origin", http.StatusSeeOther},
	}
	for _, tt := range tests {
		r := httptest.NewRequest("POST", "/logout", nil)
		r.Header.Set("Sec-Fetch-Site", tt.site)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tt.want {
			t.Errorf("Sec-Fetch-Site %s: status %d, want %d", tt.site, w.Code, tt.want)
		}
	}
}
