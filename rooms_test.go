package main

// Test halaman web ruangan. Semua berjalan tanpa database.

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestOSMEmbedURL(t *testing.T) {
	got := osmEmbedURL(-6.1754, 106.8272)
	for _, want := range []string{
		"https://www.openstreetmap.org/export/embed.html?bbox=",
		"layer=mapnik",
		"marker=-6.175400%2C106.827200",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("osmEmbedURL = %q, tidak memuat %q", got, want)
		}
	}
}

func TestMapCache(t *testing.T) {
	calls := 0
	var userAgent, query string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		userAgent = r.UserAgent()
		query = r.URL.Query().Get("q")
		fmt.Fprint(w, `[{"lat":"-6.1754","lon":"106.8272"}]`)
	}))
	defer srv.Close()

	m := newMapCache(srv.URL, "Jl. Contoh 1")
	ctx := context.Background()
	first := m.embedURL(ctx)
	if !strings.HasPrefix(first, "https://www.openstreetmap.org/export/embed.html") {
		t.Fatalf("embedURL = %q", first)
	}
	if m.embedURL(ctx) != first || calls != 1 {
		t.Errorf("hasil harus disimpan: API dipanggil %d kali, want 1", calls)
	}
	if userAgent == "" {
		t.Error("Nominatim mewajibkan User-Agent")
	}
	if query != "Jl. Contoh 1" {
		t.Errorf("q = %q", query)
	}
}

func TestMapCacheFailure(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		http.Error(w, "down", http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	m := newMapCache(srv.URL, "Jl. Contoh 1")
	for i := 0; i < 3; i++ {
		if got := m.embedURL(context.Background()); got != "" {
			t.Fatalf("embedURL saat gagal = %q, want kosong", got)
		}
	}
	if calls != 1 {
		t.Errorf("API dipanggil %d kali, want 1 (ada jeda sebelum mencoba lagi)", calls)
	}
}

func TestMapCacheBadResponse(t *testing.T) {
	for name, body := range map[string]string{
		"hasil kosong":    `[]`,
		"bukan JSON":      `<html>`,
		"koordinat rusak": `[{"lat":"abc","lon":"1"}]`,
		"di luar rentang": `[{"lat":"91","lon":"1"}]`,
		"NaN":             `[{"lat":"NaN","lon":"1"}]`,
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprint(w, body)
			}))
			defer srv.Close()
			if got := newMapCache(srv.URL, "x").embedURL(context.Background()); got != "" {
				t.Errorf("embedURL = %q, want kosong", got)
			}
		})
	}
}

func TestMapCacheNoAddress(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++ }))
	defer srv.Close()
	if got := newMapCache(srv.URL, "  ").embedURL(context.Background()); got != "" || calls != 0 {
		t.Errorf("tanpa alamat: embedURL = %q, panggilan = %d", got, calls)
	}
}

func formRequest(values url.Values) *http.Request {
	r := httptest.NewRequest("POST", "/", strings.NewReader(values.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return r
}

func TestParseRoomForm(t *testing.T) {
	tests := []struct {
		name   string
		values url.Values
		valid  bool
		active bool
	}{
		{"valid aktif", url.Values{"name": {" Ruang C "}, "price_per_hour": {"60000"}, "is_active": {"on"}}, true, true},
		{"valid nonaktif", url.Values{"name": {"Ruang C"}, "price_per_hour": {"60000"}}, true, false},
		{"harga bukan angka", url.Values{"name": {"A"}, "price_per_hour": {"abc"}}, false, false},
		{"harga kosong", url.Values{"name": {"A"}}, false, false},
		{"harga nol", url.Values{"name": {"A"}, "price_per_hour": {"0"}}, false, false},
		{"nama kosong", url.Values{"name": {"  "}, "price_per_hour": {"1000"}}, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in, err := parseRoomForm(formRequest(tt.values))
			if (err == nil) != tt.valid {
				t.Fatalf("err = %v, valid = %v", err, tt.valid)
			}
			if tt.valid && (*in.IsActive != tt.active || in.Name != strings.TrimSpace(tt.values.Get("name"))) {
				t.Errorf("hasil parse salah: %+v", in)
			}
		})
	}
}

func TestParseEquipment(t *testing.T) {
	if name, qty, err := parseEquipment(" Drum ", "2"); err != nil || name != "Drum" || qty != 2 {
		t.Errorf("parseEquipment valid = %q, %d, %v", name, qty, err)
	}
	for _, c := range [][2]string{{"Drum", "abc"}, {"Drum", ""}, {"Drum", "0"}, {"", "1"}, {"Drum", "1001"}} {
		if _, _, err := parseEquipment(c[0], c[1]); err == nil {
			t.Errorf("parseEquipment(%q, %q) seharusnya error", c[0], c[1])
		}
	}
}

func TestFormMessage(t *testing.T) {
	if got := formMessage(fmt.Errorf("nama ruangan wajib diisi")); got != "Nama ruangan wajib diisi." {
		t.Errorf("formMessage = %q", got)
	}
}

func TestRenderRoomPages(t *testing.T) {
	if err := loadTemplates(); err != nil {
		t.Fatal(err)
	}
	room := &roomJSON{
		ID: 7, Name: "Ruang A", Description: "<b>tebal</b>", PricePerHour: 75000, IsActive: true,
		Equipment: []equipmentJSON{{ID: 3, Name: "Drum set", Quantity: 1}},
	}
	render := func(page string, data any) string {
		w := httptest.NewRecorder()
		renderStatus(w, httptest.NewRequest("GET", "/", nil), 200, page, data)
		if w.Code != 200 {
			t.Fatalf("%s: status %d, body %q", page, w.Code, w.Body.String())
		}
		return w.Body.String()
	}

	tests := []struct {
		name string
		page string
		data any
		want []string
	}{
		{"beranda", "home",
			homeData{Rooms: []roomJSON{*room}, MapURL: "https://www.openstreetmap.org/export/embed.html?bbox=1", Address: "Jl. Contoh"},
			[]string{"Ruang A", "Rp75.000", `href="/rooms/7"`, "<iframe", "Jl. Contoh"}},
		{"beranda tanpa peta", "home", homeData{Rooms: []roomJSON{*room}}, []string{"Ruang A"}},
		{"beranda kosong", "home", homeData{}, []string{"Belum ada ruangan"}},
		{"detail", "rooms_detail",
			roomDetailData{Room: room, Reviews: []Review{{UserName: "Budi", Rating: 5, Comment: "<script>x</script>"}}},
			[]string{"Drum set", "/bookings/new?room=7", "Budi", "5/5"}},
		{"detail tanpa ulasan", "rooms_detail", roomDetailData{Room: room}, []string{"Belum ada ulasan"}},
		{"admin daftar", "rooms_admin",
			adminListData{Rooms: []roomJSON{*room}, Notice: roomNotices["deactivated"]},
			[]string{"/admin/rooms/7/edit", "/admin/rooms/7/delete", "dinonaktifkan"}},
		{"form baru", "rooms_form", roomFormData{Action: "/admin/rooms", IsActive: true},
			[]string{"Tambah ruangan", `action="/admin/rooms"`, "checked"}},
		{"form ubah", "rooms_form", formFromRoom(room),
			[]string{"Ubah ruangan", "/admin/rooms/7/equipment/3", "/admin/rooms/7/equipment/3/delete", "Tambah alat"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := render(tt.page, tt.data)
			for _, want := range tt.want {
				if !strings.Contains(body, want) {
					t.Errorf("halaman tidak memuat %q", want)
				}
			}
			// Teks dari pengguna harus di-escape.
			for _, raw := range []string{"<b>tebal</b>", "<script>x</script>"} {
				if strings.Contains(body, raw) {
					t.Errorf("teks %q tidak di-escape", raw)
				}
			}
		})
	}
}

func TestRoomRoutesWithoutDatabase(t *testing.T) {
	h := (&App{}).routes()
	tests := []struct {
		method, path string
		want         int
	}{
		{"GET", "/admin/rooms", http.StatusSeeOther},
		{"GET", "/admin/rooms/new", http.StatusSeeOther},
		{"POST", "/admin/rooms", http.StatusSeeOther},
		{"POST", "/admin/rooms/1/delete", http.StatusSeeOther},
		{"POST", "/admin/rooms/1/equipment/2/delete", http.StatusSeeOther},
		{"GET", "/rooms/abc", http.StatusNotFound},
		{"GET", "/rooms/0", http.StatusNotFound},
		{"GET", "/api/rooms", http.StatusUnauthorized},
	}
	for _, tt := range tests {
		r := httptest.NewRequest(tt.method, tt.path, nil)
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tt.want {
			t.Errorf("%s %s: status %d, want %d", tt.method, tt.path, w.Code, tt.want)
		}
	}
}

func TestAdminRoutesRejectCustomer(t *testing.T) {
	customer := &User{ID: 1, Role: "customer"}
	for _, path := range []string{"/admin/rooms", "/admin/rooms/new"} {
		w := httptest.NewRecorder()
		requireAdmin(ok)(w, withUser(httptest.NewRequest("GET", path, nil), customer))
		if w.Code != http.StatusForbidden {
			t.Errorf("customer ke %s: status %d, want 403", path, w.Code)
		}
	}
}