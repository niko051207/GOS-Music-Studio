package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// reviewTest memakai ruangan dan user dari newBookingTest, ditambah booking yang
// dimasukkan langsung ke database karena API menolak booking di masa lalu.
// Test dilewati kalau TEST_DB_DSN kosong. Semua data dihapus bersama ruangannya.
type reviewTest struct {
	*bookingTest
	app                         *App
	finished, future, cancelled int // id booking milik owner
}

func newReviewTest(t *testing.T) *reviewTest {
	t.Helper()
	bt := newBookingTest(t)
	db, err := sql.Open("mysql", os.Getenv("TEST_DB_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	booking := func(days int, status string) int {
		t.Helper()
		res, err := db.Exec(`
			INSERT INTO bookings (user_id, room_id, date, start_hour, end_hour, total_price, status)
			VALUES (?, ?, ?, 10, 12, 100000, ?)`,
			bt.owner.ID, bt.roomID, time.Now().In(wib).AddDate(0, 0, days).Format(time.DateOnly), status)
		if err != nil {
			t.Fatal(err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		return int(id)
	}
	rt := &reviewTest{
		bookingTest: bt,
		app:         &App{db: db},
		finished:    booking(-3, "booked"),
		future:      booking(5, "booked"),
		cancelled:   booking(-2, "cancelled"),
	}
	rt.app.registerDashboardRoutes(bt.mux)
	return rt
}

func reviewBody(bookingID, rating int, comment string) string {
	return fmt.Sprintf(`{"booking_id":%d,"rating":%d,"comment":%q}`, bookingID, rating, comment)
}

func TestReviewAPIRules(t *testing.T) {
	rt := newReviewTest(t)

	w := rt.send(rt.owner, 1, "POST", "/api/reviews", reviewBody(rt.finished, 4, "Bagus"))
	var rv userReview
	if err := json.Unmarshal(w.Body.Bytes(), &rv); err != nil || w.Code != http.StatusCreated {
		t.Fatalf("buat ulasan: %d %s", w.Code, w.Body)
	}
	if rv.BookingID != rt.finished || rv.Rating != 4 || rv.Comment != "Bagus" || rv.RoomName != "Ruang Test" {
		t.Errorf("ulasan baru = %+v", rv)
	}

	path := fmt.Sprintf("/api/reviews/%d", rv.ID)
	const edit = `{"rating":5,"comment":"Lebih bagus"}`
	for _, s := range []struct {
		name               string
		user               *User
		method, path, body string
		status             int
	}{
		{"booking sudah diulas", rt.owner, "POST", "/api/reviews", reviewBody(rt.finished, 5, ""), http.StatusConflict},
		{"booking belum selesai", rt.owner, "POST", "/api/reviews", reviewBody(rt.future, 5, ""), http.StatusBadRequest},
		{"booking dibatalkan", rt.owner, "POST", "/api/reviews", reviewBody(rt.cancelled, 5, ""), http.StatusBadRequest},
		{"booking orang lain", rt.other, "POST", "/api/reviews", reviewBody(rt.finished, 1, ""), http.StatusNotFound},
		{"booking tidak ada", rt.owner, "POST", "/api/reviews", reviewBody(0, 5, ""), http.StatusNotFound},
		{"field user_id", rt.owner, "POST", "/api/reviews", `{"booking_id":1,"rating":5,"user_id":1}`, http.StatusBadRequest},
		{"rating 6", rt.owner, "PUT", path, `{"rating":6,"comment":""}`, http.StatusBadRequest},
		{"komentar 501 karakter", rt.owner, "PUT", path, fmt.Sprintf(`{"rating":5,"comment":%q}`, strings.Repeat("a", 501)), http.StatusBadRequest},
		{"pindah booking", rt.owner, "PUT", path, reviewBody(rt.future, 5, ""), http.StatusBadRequest},
		{"ubah milik orang lain", rt.other, "PUT", path, edit, http.StatusNotFound},
		{"hapus milik orang lain", rt.other, "DELETE", path, "", http.StatusNotFound},
		{"id bukan angka", rt.owner, "DELETE", "/api/reviews/abc", "", http.StatusNotFound},
		{"ubah", rt.owner, "PUT", path, edit, http.StatusOK},
		{"ubah dengan isi yang sama", rt.owner, "PUT", path, edit, http.StatusOK},
	} {
		if w := rt.send(s.user, 1, s.method, s.path, s.body); w.Code != s.status {
			t.Errorf("%s: status = %d, want %d: %s", s.name, w.Code, s.status, w.Body)
		}
	}

	// Setiap user hanya melihat ulasan dan booking miliknya sendiri.
	list := func(u *User) (got []userReview) {
		t.Helper()
		if err := json.Unmarshal(rt.send(u, 1, "GET", "/api/reviews", "").Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := list(rt.owner); len(got) != 1 || got[0].Rating != 5 || got[0].Comment != "Lebih bagus" {
		t.Errorf("ulasan pemilik = %+v", got)
	}
	if got := rt.send(rt.other, 1, "GET", "/api/reviews", "").Body.String(); strings.TrimSpace(got) != "[]" {
		t.Errorf("ulasan user lain = %s, want []", got)
	}
	var dash struct{ Upcoming, History []dashboardItemJSON }
	if err := json.Unmarshal(rt.send(rt.owner, 1, "GET", "/api/dashboard", "").Body.Bytes(), &dash); err != nil {
		t.Fatal(err)
	}
	if len(dash.Upcoming) != 1 || dash.Upcoming[0].ID != rt.future || len(dash.History) != 2 ||
		dash.History[1].ID != rt.finished || dash.History[1].Review == nil {
		t.Errorf("dashboard pemilik = %+v", dash)
	}

	if w := rt.send(rt.owner, 1, "DELETE", path, ""); w.Code != http.StatusOK {
		t.Errorf("hapus: status = %d: %s", w.Code, w.Body)
	}
	if w := rt.send(rt.owner, 1, "DELETE", path, ""); w.Code != http.StatusNotFound {
		t.Errorf("hapus dua kali: status = %d, want 404", w.Code)
	}
}

func TestReviewAPIConcurrent(t *testing.T) {
	rt := newReviewTest(t)
	const n = 10
	codes := make([]int, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			codes[i] = rt.send(rt.owner, 1, "POST", "/api/reviews", reviewBody(rt.finished, 5, "")).Code
		})
	}
	wg.Wait()
	count := map[int]int{}
	for _, c := range codes {
		count[c]++
	}
	if count[http.StatusCreated] != 1 || count[http.StatusConflict] != n-1 {
		t.Errorf("status = %v, want 1 kali 201 dan %d kali 409", count, n-1)
	}
}

// Alur web lengkap saat Open-Meteo mati, sampai ulasan tampil di detail ruangan.
func TestReviewWeb(t *testing.T) {
	rt := newReviewTest(t)
	if err := loadTemplates(); err != nil {
		t.Fatal(err)
	}
	rt.app.registerRoomRoutes(rt.mux)

	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		http.Error(w, "down", http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	original := studioForecast
	defer func() { studioForecast = original }()
	down := newForecastCache(srv.URL, "-6.1754", "106.8272")
	studioForecast = func() *forecastCache { return down }

	post := func(u *User, path, rating, comment string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", path, strings.NewReader(url.Values{"rating": {rating}, "comment": {comment}}.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		rt.mux.ServeHTTP(w, withUser(r, u))
		return w
	}
	create := fmt.Sprintf("/bookings/%d/review", rt.finished)

	if w := rt.send(rt.owner, 1, "GET", "/dashboard", ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Ruang Test") || calls != 1 {
		t.Errorf("dashboard saat cuaca gagal: status = %d, panggilan cuaca = %d", w.Code, calls)
	}
	if w := post(rt.owner, create, "", "jangan hilang"); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "jangan hilang") {
		t.Errorf("tanpa rating: status = %d, isian harus tetap tampil", w.Code)
	}
	if w := post(rt.other, create, "5", ""); w.Code != http.StatusNotFound {
		t.Errorf("ulas booking orang lain: status = %d, want 404", w.Code)
	}
	if w := post(rt.owner, create, "5", "<script>alert(1)</script>"); w.Code != http.StatusSeeOther {
		t.Fatalf("buat ulasan: status = %d: %s", w.Code, w.Body)
	}

	detail := rt.send(rt.other, 1, "GET", fmt.Sprintf("/rooms/%d", rt.roomID), "").Body.String()
	if !strings.Contains(detail, "&lt;script&gt;alert(1)") || strings.Contains(detail, "<script>") || !strings.Contains(detail, "5/5") {
		t.Error("ulasan di detail ruangan harus tampil sebagai teks biasa")
	}

	var id int
	if err := rt.app.db.QueryRow(`SELECT id FROM reviews WHERE booking_id = ?`, rt.finished).Scan(&id); err != nil {
		t.Fatal(err)
	}
	edit := fmt.Sprintf("/reviews/%d", id)
	for _, s := range []struct {
		name   string
		user   *User
		path   string
		status int
	}{
		{"ubah milik orang lain", rt.other, edit, http.StatusNotFound},
		{"hapus milik orang lain", rt.other, edit + "/delete", http.StatusNotFound},
		{"ubah", rt.owner, edit, http.StatusSeeOther},
		{"hapus", rt.owner, edit + "/delete", http.StatusSeeOther},
		{"hapus dua kali", rt.owner, edit + "/delete", http.StatusNotFound},
	} {
		if w := post(s.user, s.path, "3", "ganti"); w.Code != s.status {
			t.Errorf("%s: status = %d, want %d", s.name, w.Code, s.status)
		}
	}
}
