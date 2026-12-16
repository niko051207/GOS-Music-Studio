package main

// Test dashboard dan ulasan yang berjalan tanpa database.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestValidateReview(t *testing.T) {
	tests := []struct {
		name    string
		rating  int
		comment string
		want    string
		valid   bool
	}{
		{"valid", 5, "  Bagus  ", "Bagus", true},
		{"komentar kosong boleh", 1, "", "", true},
		{"rating 0", 0, "x", "", false},
		{"rating 6", 6, "x", "", false},
		{"tepat 500 karakter", 3, strings.Repeat("é", 500), strings.Repeat("é", 500), true},
		{"501 karakter", 3, strings.Repeat("a", 501), "", false},
		// 499 huruf + 1 baris baru = 500 menurut browser, walau dikirim sebagai \r\n.
		{"baris baru dihitung satu", 3, "a\r\n" + strings.Repeat("b", 498), "a\n" + strings.Repeat("b", 498), true},
	}
	for _, tt := range tests {
		got, err := validateReview(tt.rating, tt.comment)
		if (err == nil) != tt.valid || got != tt.want {
			t.Errorf("%s: komentar %d byte, err = %v, want valid %v", tt.name, len(got), err, tt.valid)
		}
	}
}

func TestBookingFinished(t *testing.T) {
	today, _ := parseDate("2026-12-14")
	b := Booking{Date: today, StartHour: 10, EndHour: 12, Status: "booked"}
	at := func(hour, minute int) time.Time { return time.Date(2026, 12, 14, hour, minute, 0, 0, wib) }

	if b.finished(at(11, 59)) {
		t.Error("booking yang masih berjalan dianggap selesai")
	}
	if !b.finished(at(12, 0)) {
		t.Error("booking yang sudah lewat jam selesai dianggap belum selesai")
	}
	b.Status = "cancelled"
	if b.finished(at(20, 0)) {
		t.Error("booking yang dibatalkan dianggap selesai")
	}
}

func TestSplitBookings(t *testing.T) {
	now := time.Date(2026, 12, 14, 10, 30, 0, 0, wib)
	day := func(s string) time.Time { d, _ := parseDate(s); return d }
	// Urut dari yang terbaru, sama seperti bookingsByUser.
	bookings := []Booking{
		{ID: 6, Date: day("2026-12-20"), StartHour: 9, EndHour: 10, Status: "booked"},
		{ID: 5, Date: day("2026-12-18"), StartHour: 9, EndHour: 10, Status: "cancelled"},
		{ID: 4, Date: day("2026-12-15"), StartHour: 9, EndHour: 10, Status: "booked"},
		{ID: 3, Date: day("2026-12-14"), StartHour: 10, EndHour: 12, Status: "booked"}, // sedang berjalan
		{ID: 2, Date: day("2026-12-10"), StartHour: 9, EndHour: 10, Status: "booked"},
		{ID: 1, Date: day("2026-12-09"), StartHour: 9, EndHour: 10, Status: "booked"},
	}
	upcoming, history := splitBookings(bookings, []userReview{{ID: 9, BookingID: 1, Rating: 4}}, now)

	describe := func(items []dashboardItem) string {
		var s []string
		for _, it := range items {
			s = append(s, fmt.Sprintf("%d ubah=%v ulas=%v", it.ID, it.CanChange, it.CanReview))
		}
		return strings.Join(s, ", ")
	}
	if got, want := describe(upcoming), "3 ubah=false ulas=false, 4 ubah=true ulas=false, 6 ubah=true ulas=false"; got != want {
		t.Errorf("mendatang = %s\nwant %s", got, want)
	}
	if got, want := describe(history), "5 ubah=false ulas=false, 2 ubah=false ulas=true, 1 ubah=false ulas=false"; got != want {
		t.Errorf("riwayat = %s\nwant %s", got, want)
	}
	if history[2].Review == nil || history[2].Review.ID != 9 {
		t.Error("ulasan tidak dipasangkan dengan bookingnya")
	}
}

func TestWhen(t *testing.T) {
	d, _ := parseDate("2026-12-18")
	it := dashboardItem{Booking: Booking{Date: d, StartHour: 9, EndHour: 11}}
	if got, want := it.When(), "Jumat, 18 Des 2026, 09.00–11.00 WIB"; got != want {
		t.Errorf("When = %q, want %q", got, want)
	}
}

// forecastServer meniru Open-Meteo: 16 hari mulai dari today. Nilai hari terakhir null.
func forecastServer(t *testing.T, today time.Time, calls *int) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*calls++
		if q := r.URL.Query(); q.Get("latitude") != "-6.1754" || q.Get("longitude") != "106.8272" ||
			q.Get("timezone") != "Asia/Jakarta" || q.Get("forecast_days") != "16" {
			t.Errorf("query = %s", r.URL.RawQuery)
		}
		var days []string
		var codes, temps, rain []any
		for i := range 16 {
			days = append(days, today.AddDate(0, 0, i).Format(time.DateOnly))
			codes, temps, rain = append(codes, 61), append(temps, 31.6), append(rain, 80)
		}
		rain[15] = nil
		json.NewEncoder(w).Encode(map[string]any{"daily": map[string]any{
			"time": days, "weather_code": codes, "temperature_2m_max": temps, "precipitation_probability_max": rain,
		}})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestForecast(t *testing.T) {
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, wib)
	today, _ := parseDate("2026-12-14")
	calls := 0
	f := newForecastCache(forecastServer(t, today, &calls).URL, "-6.1754", "106.8272")
	ctx := context.Background()

	for _, offset := range []int{-1, 16, 400} {
		if w := f.on(ctx, today.AddDate(0, 0, offset), now); w != nil || calls != 0 {
			t.Errorf("hari ke-%d: cuaca = %v, panggilan = %d, want kosong tanpa panggilan", offset, w, calls)
		}
	}
	want := weather{Description: "Hujan ringan", TempMax: 32, RainChance: 80}
	for _, offset := range []int{0, 14} {
		if w := f.on(ctx, today.AddDate(0, 0, offset), now); w == nil || *w != want {
			t.Errorf("hari ke-%d: cuaca = %+v, want %+v", offset, w, want)
		}
	}
	if w := f.on(ctx, today.AddDate(0, 0, 15), now); w != nil {
		t.Errorf("nilai null harus dianggap tidak tersedia, dapat %+v", w)
	}
	if calls != 1 {
		t.Errorf("API dipanggil %d kali, want 1", calls)
	}
	f.on(ctx, today, now.Add(time.Hour))
	if calls != 2 {
		t.Errorf("setelah satu jam API dipanggil %d kali, want 2", calls)
	}
}

func TestForecastFailure(t *testing.T) {
	now := time.Now()
	today := now.In(wib)
	for name, h := range map[string]http.HandlerFunc{
		"status 429":     func(w http.ResponseWriter, r *http.Request) { http.Error(w, "limit", http.StatusTooManyRequests) },
		"bukan JSON":     func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "<html>") },
		"tanpa daily":    func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{}`) },
		"panjang beda":   func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"daily":{"time":["2026-12-14"]}}`) },
		"koneksi putus":  func(w http.ResponseWriter, r *http.Request) { panic(http.ErrAbortHandler) },
		"tipe data beda": func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"daily":{"time":5}}`) },
	} {
		t.Run(name, func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); h(w, r) }))
			defer srv.Close()
			f := newForecastCache(srv.URL, "-6.1754", "106.8272")
			for range 3 {
				if w := f.on(context.Background(), today, now); w != nil {
					t.Fatalf("cuaca saat gagal = %+v, want nil", w)
				}
			}
			if calls.Load() != 1 {
				t.Errorf("API dipanggil %d kali, want 1 (ada jeda sebelum mencoba lagi)", calls.Load())
			}
			f.on(context.Background(), today, now.Add(time.Minute))
			if calls.Load() != 2 {
				t.Errorf("setelah satu menit API dipanggil %d kali, want 2", calls.Load())
			}
		})
	}
}

func TestForecastInvalidCoordinates(t *testing.T) {
	for _, c := range [][2]string{{"", ""}, {"abc", "106.8"}, {"91", "106.8"}, {"-6.1", "NaN"}} {
		f := newForecastCache("http://127.0.0.1:1", c[0], c[1])
		if f.url != "" || f.on(context.Background(), time.Now(), time.Now()) != nil {
			t.Errorf("koordinat %q harus mematikan cuaca", c)
		}
	}
}

func TestRenderDashboard(t *testing.T) {
	if err := loadTemplates(); err != nil {
		t.Fatal(err)
	}
	d, _ := parseDate("2026-12-18")
	b := Booking{ID: 7, RoomName: "Ruang A", Date: d, StartHour: 10, EndHour: 12, TotalPrice: 150000, Status: "booked"}
	const script = "<script>alert(1)</script>"

	tests := []struct {
		name string
		data dashboardData
		want []string
		not  []string
	}{
		{"kosong", dashboardData{}, []string{"Belum ada booking mendatang", "Belum ada riwayat"}, nil},
		{"mendatang dengan cuaca",
			dashboardData{Upcoming: []dashboardItem{{Booking: b, CanChange: true, Weather: &weather{"Cerah", 33, 10}}}},
			[]string{"Ruang A", "Rp150.000", "/bookings/7/edit", "/bookings/7/cancel", "Cerah", "peluang hujan 10%"},
			[]string{"/bookings/7/review"}},
		{"mendatang tanpa cuaca",
			dashboardData{Upcoming: []dashboardItem{{Booking: b, CanChange: true}}},
			[]string{"Ruang A"}, []string{"Perkiraan cuaca"}},
		{"sedang berlangsung",
			dashboardData{Upcoming: []dashboardItem{{Booking: b}}},
			[]string{"Sedang berlangsung"}, []string{"/bookings/7/edit", "/bookings/7/cancel"}},
		{"selesai belum diulas",
			dashboardData{History: []dashboardItem{{Booking: b, CanReview: true}}},
			[]string{"Selesai", `action="/bookings/7/review"`}, []string{"/bookings/7/edit"}},
		{"sudah diulas",
			dashboardData{History: []dashboardItem{{Booking: b, Review: &userReview{ID: 3, Rating: 4, Comment: script}}}},
			[]string{"4/5", `action="/reviews/3"`, `action="/reviews/3/delete"`, `value="4" selected`, "&lt;script&gt;"},
			[]string{"/bookings/7/review"}},
		{"isian ditolak tetap tampil",
			dashboardData{Error: "Rating harus 1 sampai 5",
				History: []dashboardItem{{Booking: b, CanReview: true, Draft: &reviewDraft{7, 0, script}}}},
			[]string{"Rating harus 1 sampai 5", "<details open>", "&lt;script&gt;"}, nil},
		{"dibatalkan",
			dashboardData{History: []dashboardItem{{Booking: Booking{ID: 7, Date: d, Status: "cancelled"}}}},
			[]string{"Dibatalkan"}, []string{"/bookings/7/review"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			render(w, httptest.NewRequest("GET", "/dashboard", nil), "dashboard", tt.data)
			body := w.Body.String()
			if w.Code != http.StatusOK {
				t.Fatalf("status %d: %s", w.Code, body)
			}
			for _, s := range tt.want {
				if !strings.Contains(body, s) {
					t.Errorf("halaman tidak memuat %q", s)
				}
			}
			for _, s := range append(tt.not, script) {
				if strings.Contains(body, s) {
					t.Errorf("halaman tidak boleh memuat %q", s)
				}
			}
		})
	}
}

// Warna status: hijau berhasil, kuning menunggu, merah gagal, abu-abu dibatalkan.
func TestDashboardStatusColor(t *testing.T) {
	if err := loadTemplates(); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		status, request string
		history         bool
		want            string
	}{
		{"pending", reqNone, false, "warning"},
		{"booked", reqReschedule, false, "warning"},
		{"booked", reqCancel, false, "warning"},
		{"booked", reqRescheduleRejected, false, "danger"},
		{"booked", reqCancelRejected, false, "danger"},
		{"booked", reqNone, false, "success"},
		{"booked", reqNone, true, "success"},
		{"pending", reqNone, true, "danger"},
		{"rejected", reqNone, true, "danger"},
		{"cancelled", reqNone, true, "secondary"},
	} {
		items := []dashboardItem{{Booking: Booking{ID: 7, Status: tt.status, Request: tt.request}}}
		data := dashboardData{Upcoming: items}
		if tt.history {
			data = dashboardData{History: items}
		}
		w := httptest.NewRecorder()
		render(w, httptest.NewRequest("GET", "/dashboard", nil), "dashboard", data)
		if !strings.Contains(w.Body.String(), "text-bg-"+tt.want) {
			t.Errorf("status %q, permintaan %q, riwayat %v: bukan %s", tt.status, tt.request, tt.history, tt.want)
		}
	}
}

func TestDashboardRoutesNeedLogin(t *testing.T) {
	h := (&App{}).routes()
	for _, tt := range []struct {
		method, path string
		want         int
	}{
		{"GET", "/dashboard", http.StatusSeeOther},
		{"POST", "/bookings/1/review", http.StatusSeeOther},
		{"POST", "/reviews/1", http.StatusSeeOther},
		{"POST", "/reviews/1/delete", http.StatusSeeOther},
		{"GET", "/api/dashboard", http.StatusUnauthorized},
		{"GET", "/api/reviews", http.StatusUnauthorized},
		{"POST", "/api/reviews", http.StatusUnauthorized},
		{"PUT", "/api/reviews/1", http.StatusUnauthorized},
		{"DELETE", "/api/reviews/1", http.StatusUnauthorized},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(tt.method, tt.path, nil))
		if w.Code != tt.want {
			t.Errorf("%s %s: status %d, want %d", tt.method, tt.path, w.Code, tt.want)
		}
	}
}
