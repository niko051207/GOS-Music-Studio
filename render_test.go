package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTemplatesParse(t *testing.T) {
	if err := loadTemplates(); err != nil {
		t.Fatal(err)
	}
	if _, ok := pages["home"]; !ok {
		t.Fatal("halaman home tidak ditemukan")
	}
}

func TestRenderHome(t *testing.T) {
	if err := loadTemplates(); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	render(w, httptest.NewRequest("GET", "/", nil), "home", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "GOS Music Studio") {
		t.Fatalf("status %d, body %q", w.Code, w.Body.String())
	}
}

func TestStaticFiles(t *testing.T) {
	for path, want := range map[string]int{"/static/style.css": 200, "/static/fonts/bevan.woff2": 200, "/static/": 404, "/static/tidak-ada.css": 404,
		"/static/%2e%2e/templates/layout.html": 404, "/static/..%2ftemplates%2flayout.html": 404} {
		w := httptest.NewRecorder()
		staticFiles().ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != want {
			t.Errorf("%s: status %d, want %d", path, w.Code, want)
		}
	}
}

// Menu berbeda untuk tiap role: admin mengelola ruangan, customer melihat booking sendiri.
func TestMenuByRole(t *testing.T) {
	if err := loadTemplates(); err != nil {
		t.Fatal(err)
	}
	const dashboard, myBookings = `href="/admin/rooms">Dashboard</a>`, `href="/dashboard">Booking saya</a>`
	for _, tt := range []struct{ role, want, not string }{
		{"admin", dashboard, myBookings},
		{"customer", myBookings, dashboard},
	} {
		w := httptest.NewRecorder()
		render(w, withUser(httptest.NewRequest("GET", "/", nil), &User{ID: 1, Role: tt.role}), "home", nil)
		body := w.Body.String()
		if !strings.Contains(body, tt.want) || strings.Contains(body, tt.not) || strings.Contains(body, "Galeri") {
			t.Errorf("menu %s salah", tt.role)
		}
	}
}

func TestBookingButtonsHiddenForAdmin(t *testing.T) {
	if err := loadTemplates(); err != nil {
		t.Fatal(err)
	}
	room := roomJSON{ID: 1, Name: "Ruang A", IsActive: true}
	pagesData := map[string]any{
		"home":         homeData{Rooms: []roomJSON{room}, Free: map[int][]int{1: {9, 10}}},
		"rooms_detail": roomDetailData{Room: &room},
	}
	for page, data := range pagesData {
		for _, tt := range []struct {
			user *User
			want bool
		}{{nil, true}, {&User{Role: "customer"}, true}, {&User{Role: "admin"}, false}} {
			w := httptest.NewRecorder()
			render(w, withUser(httptest.NewRequest("GET", "/", nil), tt.user), page, data)
			if got := strings.Contains(w.Body.String(), "/bookings/new"); w.Code != 200 || got != tt.want {
				t.Errorf("%s untuk %+v: status %d, tombol booking %v, want %v", page, tt.user, w.Code, got, tt.want)
			}
		}
	}
}

func TestNotFoundPage(t *testing.T) {
	if err := loadTemplates(); err != nil {
		t.Fatal(err)
	}
	h := (&App{}).routes()
	for path, want := range map[string]string{"/tidak-ada": "Halaman tidak ditemukan", "/api/tidak-ada": `{"error":`} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 404 || !strings.Contains(w.Body.String(), want) {
			t.Errorf("%s: status %d, body tidak memuat %q", path, w.Code, want)
		}
	}
}

func TestReadJSON(t *testing.T) {
	type input struct {
		Name string `json:"name"`
	}
	tests := []struct {
		name    string
		body    string
		wantErr bool
	}{
		{"valid", `{"name":"Ruang A"}`, false},
		{"field tak dikenal", `{"name":"A","role":"admin"}`, true},
		{"dua objek", `{"name":"A"}{"name":"B"}`, true},
		{"bukan JSON", `name=A`, true},
		{"lebih dari 1 MB", `{"name":"` + strings.Repeat("a", maxBodySize) + `"}`, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var v input
			r := httptest.NewRequest("POST", "/", strings.NewReader(tt.body))
			err := readJSON(httptest.NewRecorder(), r, &v)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestWriteError(t *testing.T) {
	w := httptest.NewRecorder()
	writeError(w, 404, "tidak ditemukan")
	if w.Code != 404 || strings.TrimSpace(w.Body.String()) != `{"error":"tidak ditemukan"}` {
		t.Fatalf("status %d, body %q", w.Code, w.Body.String())
	}
}

func TestRupiah(t *testing.T) {
	rupiah := templateFuncs["rupiah"].(func(int) string)
	for in, want := range map[int]string{0: "Rp0", 500: "Rp500", 75000: "Rp75.000", 1500000: "Rp1.500.000"} {
		if got := rupiah(in); got != want {
			t.Errorf("rupiah(%d) = %q, want %q", in, got, want)
		}
	}
}
