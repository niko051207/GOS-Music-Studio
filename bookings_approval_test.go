package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

type approvalTest struct {
	*bookingTest
	admin *User
}

func newApprovalTest(t *testing.T) *approvalTest {
	t.Helper()
	bt := newBookingTest(t)
	db, err := sql.Open("mysql", os.Getenv("TEST_DB_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := loadTemplates(); err != nil {
		t.Fatal(err)
	}
	app := &App{db: db}
	bt.mux.HandleFunc("POST /admin/bookings/{id}/approve", requireAdmin(app.approveBookingWeb))
	bt.mux.HandleFunc("POST /admin/bookings/{id}/reject", requireAdmin(app.rejectBookingWeb))
	bt.mux.HandleFunc("GET /admin/rooms", requireAdmin(app.adminRoomList))
	return &approvalTest{bt, &User{ID: 1, Name: "Admin", Role: "admin"}}
}

func (at *approvalTest) create(t *testing.T, ip, start, end int) int {
	t.Helper()
	w := at.send(at.owner, ip, "POST", "/api/bookings", at.createBody(start, end))
	var b bookingJSON
	if err := json.Unmarshal(w.Body.Bytes(), &b); err != nil || w.Code != http.StatusCreated {
		t.Fatalf("buat booking: %d %s", w.Code, w.Body)
	}
	return b.ID
}

func (at *approvalTest) get(t *testing.T, id int) bookingJSON {
	t.Helper()
	var list []bookingJSON
	if err := json.Unmarshal(at.send(at.owner, 1, "GET", "/api/bookings", "").Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	for _, b := range list {
		if b.ID == id {
			return b
		}
	}
	t.Fatalf("booking %d tidak ada", id)
	return bookingJSON{}
}

// answer mengirim form Setujui atau Tolak, lalu mengembalikan kunci pesan atau status HTTP.
func (at *approvalTest) answer(u *User, id int, action, kind string, start, end int) string {
	form := url.Values{"kind": {kind}, "date": {at.date},
		"start_hour": {fmt.Sprint(start)}, "end_hour": {fmt.Sprint(end)}}
	w := at.send(u, 1, "POST", fmt.Sprintf("/admin/bookings/%d/%s?%s", id, action, form.Encode()), "")
	if _, msg, ok := strings.Cut(w.Header().Get("Location"), "msg="); ok {
		return msg
	}
	return fmt.Sprint(w.Code)
}

func (at *approvalTest) slotBody(start, end int) string {
	return fmt.Sprintf(`{"date":%q,"start_hour":%d,"end_hour":%d}`, at.date, start, end)
}

func TestApprovalNewBooking(t *testing.T) {
	at := newApprovalTest(t)
	id := at.create(t, 150, 10, 12)

	if got := at.answer(at.owner, id, "approve", kindNew, 10, 12); got != "403" {
		t.Errorf("customer menyetujui sendiri = %s, want 403", got)
	}
	if w := at.send(at.other, 150, "POST", "/api/bookings", at.createBody(11, 13)); w.Code != http.StatusConflict {
		t.Errorf("jam booking pending dipesan orang lain: status = %d, want 409", w.Code)
	}
	if body := at.send(at.admin, 1, "GET", "/admin/rooms", "").Body.String(); !strings.Contains(body, fmt.Sprintf("/admin/bookings/%d/approve", id)) {
		t.Error("booking pending tidak tampil di dashboard admin")
	}

	// Customer mengubah jadwal setelah admin membuka halaman.
	path := fmt.Sprintf("/api/bookings/%d", id)
	if w := at.send(at.owner, 1, "PUT", path, at.slotBody(14, 15)); w.Code != http.StatusOK {
		t.Fatalf("ubah booking pending: %d %s", w.Code, w.Body)
	}
	if got := at.answer(at.admin, id, "approve", kindNew, 10, 12); got != "stale" {
		t.Errorf("setujui jadwal lama = %s, want stale", got)
	}
	if b := at.get(t, id); b.Status != "pending" || b.StartHour != 14 {
		t.Errorf("setelah diubah = %+v, want pending jam 14", b)
	}
	if got := at.answer(at.admin, id, "approve", kindNew, 14, 15); got != "approved" {
		t.Errorf("setujui = %s, want approved", got)
	}
	if got := at.answer(at.admin, id, "reject", kindNew, 14, 15); got != "stale" {
		t.Errorf("tolak setelah disetujui = %s, want stale", got)
	}
	if b := at.get(t, id); b.Status != "booked" {
		t.Errorf("setelah disetujui = %+v, want booked", b)
	}

	rejected := at.create(t, 151, 18, 19)
	if got := at.answer(at.admin, rejected, "reject", kindNew, 18, 19); got != "rejected" {
		t.Errorf("tolak = %s, want rejected", got)
	}
	if b := at.get(t, rejected); b.Status != "rejected" {
		t.Errorf("setelah ditolak = %+v", b)
	}
	at.create(t, 151, 18, 19) // jam yang ditolak kosong lagi
}

func TestApprovalChangeAndCancel(t *testing.T) {
	at := newApprovalTest(t)
	id := at.create(t, 160, 10, 12)
	if got := at.answer(at.admin, id, "approve", kindNew, 10, 12); got != "approved" {
		t.Fatalf("setujui = %s", got)
	}
	path := fmt.Sprintf("/api/bookings/%d", id)
	change := func(start, end, want int) {
		t.Helper()
		if w := at.send(at.owner, 1, "PUT", path, at.slotBody(start, end)); w.Code != want {
			t.Errorf("ubah ke %d-%d: status = %d, want %d: %s", start, end, w.Code, want, w.Body)
		}
	}
	taken := func(start, end int) {
		t.Helper()
		if w := at.send(at.other, 160, "POST", "/api/bookings", at.createBody(start, end)); w.Code != http.StatusConflict {
			t.Errorf("jam %d-%d: status = %d, want 409", start, end, w.Code)
		}
	}

	change(10, 12, http.StatusBadRequest) // sama dengan jadwal sekarang
	change(15, 18, http.StatusOK)
	b := at.get(t, id)
	if b.StartHour != 10 || b.TotalPrice != 100000 || b.Request == nil || b.Request.StartHour != 15 || b.Request.TotalPrice != 150000 {
		t.Fatalf("permintaan ubah jadwal = %+v %+v, want jadwal lama tetap dan jadwal baru tercatat", b, b.Request)
	}
	taken(10, 11)
	taken(16, 17)
	change(20, 21, http.StatusBadRequest) // masih ada permintaan

	if got := at.answer(at.admin, id, "reject", reqReschedule, 15, 18); got != "rejected" {
		t.Errorf("tolak ubah jadwal = %s", got)
	}
	if b := at.get(t, id); b.Status != "booked" || b.StartHour != 10 || b.Request == nil || b.Request.Type != reqRescheduleRejected {
		t.Errorf("setelah ditolak = %+v", b)
	}

	change(15, 18, http.StatusOK)
	if got := at.answer(at.admin, id, "approve", reqReschedule, 15, 18); got != "approved" {
		t.Errorf("setujui ubah jadwal = %s", got)
	}
	if b := at.get(t, id); b.StartHour != 15 || b.EndHour != 18 || b.TotalPrice != 150000 || b.Request != nil {
		t.Errorf("setelah ubah jadwal disetujui = %+v", b)
	}

	if w := at.send(at.owner, 1, "DELETE", path, ""); w.Code != http.StatusOK {
		t.Errorf("minta batal: %d %s", w.Code, w.Body)
	}
	if b := at.get(t, id); b.Status != "booked" {
		t.Errorf("booking langsung batal tanpa persetujuan: %+v", b)
	}
	if got := at.answer(at.admin, id, "approve", reqCancel, 15, 18); got != "approved" {
		t.Errorf("setujui batal = %s", got)
	}
	if b := at.get(t, id); b.Status != "cancelled" {
		t.Errorf("setelah batal disetujui = %+v", b)
	}
}

// Admin menekan Setujui dan Tolak pada saat bersamaan: hanya satu jawaban yang diterima.
func TestApprovalConcurrentAnswers(t *testing.T) {
	at := newApprovalTest(t)
	id := at.create(t, 170, 10, 12)
	answers := make([]string, 10)
	var wg sync.WaitGroup
	for i := range answers {
		wg.Go(func() {
			action := []string{"approve", "reject"}[i%2]
			answers[i] = at.answer(at.admin, id, action, kindNew, 10, 12)
		})
	}
	wg.Wait()
	count := map[string]int{}
	for _, a := range answers {
		count[a]++
	}
	if count["approved"]+count["rejected"] != 1 || count["stale"] != 9 {
		t.Errorf("jawaban = %v, want satu berhasil dan 9 stale", count)
	}
}

// Booking pending yang sudah lewat jam mulainya tidak boleh menahan sisa jam hari itu.
func TestHeldSlotsExpiredPending(t *testing.T) {
	at := newApprovalTest(t)
	db, err := sql.Open("mysql", os.Getenv("TEST_DB_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	id := at.create(t, 180, 10, 14)
	day, _ := parseDate(at.date)

	for _, tt := range []struct {
		status string
		hour   int
		want   bool
	}{{"pending", 9, true}, {"pending", 10, false}, {"booked", 10, true}} {
		if _, err := db.Exec(`UPDATE bookings SET status = ? WHERE id = ?`, tt.status, id); err != nil {
			t.Fatal(err)
		}
		var held bool
		args := append(heldSlotsArgs(startTime(day, tt.hour)), id)
		if err := db.QueryRow(`SELECT EXISTS (SELECT 1 FROM `+heldSlots+` WHERE id = ?)`, args...).Scan(&held); err != nil {
			t.Fatal(err)
		}
		if held != tt.want {
			t.Errorf("%s pada jam %d: menahan = %v, want %v", tt.status, tt.hour, held, tt.want)
		}
	}
}

// Satu pengguna tidak bisa menahan jam tanpa batas, juga kalau dikirim bersamaan.
func TestPendingLimit(t *testing.T) {
	at := newApprovalTest(t)
	codes := make([]int, 10)
	var wg sync.WaitGroup
	for i := range codes {
		wg.Go(func() {
			codes[i] = at.send(at.owner, 190+i, "POST", "/api/bookings", at.createBody(9+i, 10+i)).Code
		})
	}
	wg.Wait()
	count := map[int]int{}
	for _, c := range codes {
		count[c]++
	}
	if count[http.StatusCreated] != maxPending || count[http.StatusBadRequest] != 10-maxPending {
		t.Errorf("status = %v, want %d berhasil dan sisanya 400", count, maxPending)
	}
	if w := at.send(at.other, 200, "POST", "/api/bookings", at.createBody(20, 21)); w.Code != http.StatusCreated {
		t.Errorf("pengguna lain ikut terkena batas: %d", w.Code)
	}
}

func TestApprovalText(t *testing.T) {
	d, _ := parseDate("2026-12-18")
	now := time.Date(2026, 12, 18, 9, 30, 0, 0, wib)
	upcoming, history := splitBookings([]Booking{
		{ID: 4, Date: d, StartHour: 12, EndHour: 13, Status: "booked", Request: reqReschedule, NewDate: d, NewStartHour: 15, NewEndHour: 16},
		{ID: 3, Date: d, StartHour: 10, EndHour: 11, Status: "pending"},
		{ID: 2, Date: d, StartHour: 9, EndHour: 10, Status: "pending"},
		{ID: 1, Date: d, StartHour: 9, EndHour: 10, Status: "booked", Request: reqCancel},
	}, nil, now)
	var got []string
	for _, it := range upcoming {
		got = append(got, fmt.Sprintf("%d %s", it.ID, it.Approval()))
	}
	want := "1 Disetujui | 3 Menunggu persetujuan admin | 4 Menunggu persetujuan pindah ke Jumat, 18 Des 2026, 15.00–16.00 WIB"
	if strings.Join(got, " | ") != want {
		t.Errorf("mendatang = %s\nwant %s", strings.Join(got, " | "), want)
	}
	if len(history) != 1 || history[0].StatusText() != "Tidak sempat disetujui" {
		t.Errorf("riwayat = %+v", history)
	}
}
