package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// bookingTest menjalankan API booking dengan MySQL asli. Test dilewati kalau
// TEST_DB_DSN kosong. Ruangan dan user dibuat khusus untuk test, lalu dihapus.
type bookingTest struct {
	mux    *http.ServeMux
	roomID int
	owner  *User
	other  *User
	date   string
}

func newBookingTest(t *testing.T) *bookingTest {
	t.Helper()
	dsn := os.Getenv("TEST_DB_DSN")
	if dsn == "" {
		t.Skip("TEST_DB_DSN kosong")
	}
	useHolidays(t, nil)
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	insert := func(table, query string, args ...any) int {
		t.Helper()
		res, err := db.Exec(query, args...)
		if err != nil {
			t.Fatal(err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if _, err := db.Exec("DELETE FROM "+table+" WHERE id = ?", id); err != nil {
				t.Error(err)
			}
		})
		return int(id)
	}
	user := func(name string) *User {
		email := fmt.Sprintf("%s-%d@test.invalid", name, time.Now().UnixNano())
		id := insert("users", `INSERT INTO users (name, email, password_hash) VALUES (?, ?, 'x')`, name, email)
		return &User{ID: id, Name: name, Email: email, Role: "customer"}
	}

	bt := &bookingTest{
		mux:   http.NewServeMux(),
		owner: user("pemilik"),
		other: user("lain"),
		date:  time.Now().In(wib).AddDate(0, 0, 7).Format(time.DateOnly),
	}
	bt.roomID = insert("rooms", `INSERT INTO rooms (name, description, price_per_hour) VALUES ('Ruang Test', '', 50000)`)
	t.Cleanup(func() {
		if _, err := db.Exec(`DELETE FROM bookings WHERE room_id = ?`, bt.roomID); err != nil {
			t.Error(err)
		}
	})
	(&App{db: db}).registerBookingAPIRoutes(bt.mux)
	return bt
}

// send memakai IP berbeda per panggilan supaya rate limit tidak ikut diuji di sini.
func (bt *bookingTest) send(u *User, ip int, method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr = fmt.Sprintf("10.0.0.%d:1234", ip)
	w := httptest.NewRecorder()
	bt.mux.ServeHTTP(w, withUser(r, u))
	return w
}

func (bt *bookingTest) createBody(start, end int) string {
	return fmt.Sprintf(`{"room_id":%d,"date":%q,"start_hour":%d,"end_hour":%d}`, bt.roomID, bt.date, start, end)
}

func TestBookingAPIRules(t *testing.T) {
	bt := newBookingTest(t)

	w := bt.send(bt.owner, 1, "POST", "/api/bookings", bt.createBody(10, 12))
	var b bookingJSON
	if err := json.Unmarshal(w.Body.Bytes(), &b); err != nil || w.Code != http.StatusCreated {
		t.Fatalf("buat booking: %d %s", w.Code, w.Body)
	}
	if b.TotalPrice != 100000 || b.Date != bt.date || b.Status != "pending" {
		t.Errorf("booking baru = %+v, want harga 100000, tanggal %s, status pending", b, bt.date)
	}

	path := fmt.Sprintf("/api/bookings/%d", b.ID)
	slot := func(start, end int) string {
		return fmt.Sprintf(`{"date":%q,"start_hour":%d,"end_hour":%d}`, bt.date, start, end)
	}
	withPrice := strings.Replace(bt.createBody(15, 16), "{", `{"total_price":1,`, 1)

	steps := []struct {
		name               string
		user               *User
		method, path, body string
		status             int
	}{
		{"bentrok", bt.other, "POST", "/api/bookings", bt.createBody(11, 13), http.StatusConflict},
		{"bersebelahan", bt.other, "POST", "/api/bookings", bt.createBody(12, 14), http.StatusCreated},
		{"harga dari client", bt.owner, "POST", "/api/bookings", withPrice, http.StatusBadRequest},
		{"di luar jam buka", bt.owner, "POST", "/api/bookings", bt.createBody(21, 23), http.StatusBadRequest},
		{"ubah milik orang lain", bt.other, "PUT", path, slot(17, 18), http.StatusNotFound},
		{"batal milik orang lain", bt.other, "DELETE", path, "", http.StatusNotFound},
		{"id bukan angka", bt.owner, "DELETE", "/api/bookings/abc", "", http.StatusNotFound},
		{"ubah ke jam bentrok", bt.owner, "PUT", path, slot(13, 15), http.StatusConflict},
		{"ubah jadwal", bt.owner, "PUT", path, slot(17, 20), http.StatusOK},
		{"batal", bt.owner, "DELETE", path, "", http.StatusOK},
		{"batal dua kali", bt.owner, "DELETE", path, "", http.StatusBadRequest},
	}
	for _, s := range steps {
		if w := bt.send(s.user, 1, s.method, s.path, s.body); w.Code != s.status {
			t.Errorf("%s: status = %d, want %d: %s", s.name, w.Code, s.status, w.Body)
		}
	}

	useHolidays(t, map[string]string{bt.date: "Libur Uji"})
	if w := bt.send(bt.other, 2, "POST", "/api/bookings", bt.createBody(9, 10)); w.Code != http.StatusBadRequest {
		t.Errorf("booking di hari libur: status = %d, want 400", w.Code)
	}

	// Daftar hanya berisi booking sendiri, dengan harga setelah jadwal diubah.
	w = bt.send(bt.owner, 1, "GET", "/api/bookings", "")
	var list []bookingJSON
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != b.ID || list[0].TotalPrice != 150000 || list[0].Status != "cancelled" {
		t.Errorf("daftar pemilik = %+v, want satu booking cancelled seharga 150000", list)
	}
}

func TestBookingAPIConcurrent(t *testing.T) {
	bt := newBookingTest(t)
	const n = 20
	codes := make([]int, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			codes[i] = bt.send(bt.owner, i+1, "POST", "/api/bookings", bt.createBody(18, 20)).Code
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

// Banyak booking dipindah ke jam yang sama pada saat bersamaan: hanya satu yang boleh berhasil.
func TestBookingAPIConcurrentReschedule(t *testing.T) {
	bt := newBookingTest(t)
	const n = 10
	users := []*User{bt.owner, bt.other} // bergantian, karena tiap pengguna maksimal 5 pending
	paths := make([]string, n)
	for i := range n {
		w := bt.send(users[i%2], 100+i, "POST", "/api/bookings", bt.createBody(openHour+i, openHour+i+1))
		var b bookingJSON
		if err := json.Unmarshal(w.Body.Bytes(), &b); err != nil || w.Code != http.StatusCreated {
			t.Fatalf("buat booking: %d %s", w.Code, w.Body)
		}
		paths[i] = fmt.Sprintf("/api/bookings/%d", b.ID)
	}

	body := fmt.Sprintf(`{"date":%q,"start_hour":20,"end_hour":21}`, bt.date)
	codes := make([]int, n)
	var wg sync.WaitGroup
	for i, path := range paths {
		wg.Go(func() { codes[i] = bt.send(users[i%2], 100+i, "PUT", path, body).Code })
	}
	wg.Wait()

	count := map[int]int{}
	for _, c := range codes {
		count[c]++
	}
	if count[http.StatusOK] != 1 || count[http.StatusConflict] != n-1 {
		t.Errorf("status = %v, want 1 kali 200 dan %d kali 409", count, n-1)
	}
}
