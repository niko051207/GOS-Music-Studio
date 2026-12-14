package main

// Test Anggota 1: validasi ruangan dan akses admin pada /api/rooms.
//
// - TestValidate*, TestCreateRoomInvalid*: tanpa database, selalu jalan.
// - TestRoomsAPIAccess: butuh database MySQL khusus test. Jalankan dengan
//     TEST_DB_DSN="root:@tcp(127.0.0.1:3306)/gos_studio_test?parseTime=true&loc=Asia%2FJakarta" go test ./...
//   Database harus sudah berisi schema.sql. Tanpa TEST_DB_DSN test ini di-skip.

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestValidateRoom(t *testing.T) {
	tests := []struct {
		name    string
		in      roomInput
		wantErr bool
	}{
		{"valid", roomInput{Name: "Studio A", Description: "x", PricePerHour: 50000}, false},
		{"deskripsi kosong boleh", roomInput{Name: "Studio A", PricePerHour: 50000}, false},
		{"nama kosong", roomInput{Name: "", PricePerHour: 50000}, true},
		{"nama spasi saja", roomInput{Name: "   ", PricePerHour: 50000}, true},
		{"nama terlalu panjang", roomInput{Name: strings.Repeat("a", 101), PricePerHour: 50000}, true},
		{"harga nol", roomInput{Name: "A", PricePerHour: 0}, true},
		{"harga negatif", roomInput{Name: "A", PricePerHour: -1}, true},
		{"harga terlalu besar", roomInput{Name: "A", PricePerHour: maxRoomPrice + 1}, true},
		{"deskripsi terlalu panjang", roomInput{Name: "A", Description: strings.Repeat("a", 2001), PricePerHour: 1}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := tt.in
			err := validateRoom(&in)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr = %v", err, tt.wantErr)
			}
		})
	}
}

func TestValidateEquipment(t *testing.T) {
	if _, err := validateEquipment("Drum", 1); err != nil {
		t.Fatalf("input valid ditolak: %v", err)
	}
	for _, c := range []struct {
		name string
		qty  int
	}{{"", 1}, {"  ", 1}, {"Drum", 0}, {"Drum", -2}, {"Drum", maxEquipQty + 1}} {
		if _, err := validateEquipment(c.name, c.qty); err == nil {
			t.Errorf("validateEquipment(%q, %d) seharusnya error", c.name, c.qty)
		}
	}
}

// Validasi terjadi sebelum query, jadi App tanpa database cukup.
func TestCreateRoomInvalidInputReturns400(t *testing.T) {
	a := &App{}
	bodies := map[string]string{
		"nama kosong":    `{"name":"","description":"x","price_per_hour":50000}`,
		"harga negatif":  `{"name":"A","description":"x","price_per_hour":-5}`,
		"harga nol":      `{"name":"A","description":"x","price_per_hour":0}`,
		"harga hilang":   `{"name":"A","description":"x"}`,
		"harga string":   `{"name":"A","description":"x","price_per_hour":"abc"}`,
		"json rusak":     `{"name":`,
		"body kosong":    ``,
		"semua kosong":   `{}`,
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/rooms", strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			a.apiCreateRoom(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400, body = %s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestUpdateRoomInvalidInputReturns400(t *testing.T) {
	a := &App{}
	req := httptest.NewRequest(http.MethodPut, "/api/rooms/1",
		strings.NewReader(`{"name":"","price_per_hour":-1}`))
	req.SetPathValue("id", "1")
	rec := httptest.NewRecorder()
	a.apiUpdateRoom(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

// ---- Test akses lewat route asli (butuh MySQL) ----

func testHandler(a *App) http.Handler {
	mux := http.NewServeMux()
	a.registerRoomAPIRoutes(mux)
	// CATATAN: kalau currentUser membaca user dari context, bungkus mux di sini
	// dengan middleware session yang dipakai main.go (mis. a.withSession(mux)).
	return mux
}

func createTestUser(t *testing.T, db *sql.DB, role string) string {
	t.Helper()
	email := fmt.Sprintf("test-%s-%d@gos.test", role, time.Now().UnixNano())
	res, err := db.Exec(`INSERT INTO users (name, email, password_hash, role) VALUES (?, ?, 'x', ?)`,
		"Test "+role, email, role)
	if err != nil {
		t.Fatal(err)
	}
	uid, _ := res.LastInsertId()
	t.Cleanup(func() { db.Exec(`DELETE FROM users WHERE id = ?`, uid) }) // sessions ikut terhapus

	token := fmt.Sprintf("token-%s-%d", role, time.Now().UnixNano())
	sum := sha256.Sum256([]byte(token))
	_, err = db.Exec(`INSERT INTO sessions (token_hash, user_id, expires_at) VALUES (?, ?, ?)`,
		hex.EncodeToString(sum[:]), uid, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func TestRoomsAPIAccess(t *testing.T) {
	dsn := os.Getenv("TEST_DB_DSN")
	if dsn == "" {
		t.Skip("TEST_DB_DSN tidak diatur")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	a := &App{db: db}
	h := testHandler(a)
	customer := createTestUser(t, db, "customer")
	admin := createTestUser(t, db, "admin")

	do := func(method, path, token, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	valid := `{"name":"Ruang Test","description":"uji","price_per_hour":60000}`

	// Tanpa token: 401
	if rec := do("GET", "/api/rooms", "", ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("GET tanpa token = %d, want 401", rec.Code)
	}
	// Customer boleh baca
	if rec := do("GET", "/api/rooms", customer, ""); rec.Code != http.StatusOK {
		t.Errorf("GET customer = %d, want 200", rec.Code)
	}
	// Customer menulis: 403
	if rec := do("POST", "/api/rooms", customer, valid); rec.Code != http.StatusForbidden {
		t.Errorf("POST customer = %d, want 403", rec.Code)
	}
	if rec := do("PUT", "/api/rooms/1", customer, valid); rec.Code != http.StatusForbidden {
		t.Errorf("PUT customer = %d, want 403", rec.Code)
	}
	if rec := do("DELETE", "/api/rooms/1", customer, ""); rec.Code != http.StatusForbidden {
		t.Errorf("DELETE customer = %d, want 403", rec.Code)
	}
	// Admin: input salah 400
	if rec := do("POST", "/api/rooms", admin, `{"name":"","price_per_hour":50000}`); rec.Code != http.StatusBadRequest {
		t.Errorf("POST nama kosong = %d, want 400", rec.Code)
	}
	if rec := do("POST", "/api/rooms", admin, `{"name":"A","price_per_hour":-100}`); rec.Code != http.StatusBadRequest {
		t.Errorf("POST harga negatif = %d, want 400", rec.Code)
	}
	// Admin: alur normal
	rec := do("POST", "/api/rooms", admin, valid)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST admin = %d, want 201, body = %s", rec.Code, rec.Body.String())
	}
	var id int
	if err := db.QueryRow(`SELECT id FROM rooms WHERE name = 'Ruang Test' ORDER BY id DESC LIMIT 1`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/api/rooms/%d", id)
	t.Cleanup(func() { db.Exec(`DELETE FROM rooms WHERE id = ?`, id) })

	if rec := do("PUT", path, admin, `{"name":"Ruang Test 2","description":"uji","price_per_hour":70000}`); rec.Code != http.StatusOK {
		t.Errorf("PUT admin = %d, want 200", rec.Code)
	}
	if rec := do("PUT", path, admin, `{"name":"A","price_per_hour":0}`); rec.Code != http.StatusBadRequest {
		t.Errorf("PUT harga 0 = %d, want 400", rec.Code)
	}
	if rec := do("GET", "/api/rooms/999999", customer, ""); rec.Code != http.StatusNotFound {
		t.Errorf("GET id tidak ada = %d, want 404", rec.Code)
	}
	if rec := do("DELETE", path, admin, ""); rec.Code != http.StatusOK {
		t.Errorf("DELETE admin = %d, want 200", rec.Code)
	}
}