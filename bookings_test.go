package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestParseDate(t *testing.T) {
	tests := []struct {
		in    string
		valid bool
	}{
		{"2026-12-20", true},
		{"2026-02-30", false},
		{"20-12-2026", false},
		{"", false},
		{"2026-12-20T10:00:00Z", false},
	}
	for _, tt := range tests {
		if _, ok := parseDate(tt.in); ok != tt.valid {
			t.Errorf("parseDate(%q) valid = %v, want %v", tt.in, ok, tt.valid)
		}
	}
}

func TestValidateSlot(t *testing.T) {
	now := time.Date(2026, 12, 13, 10, 30, 0, 0, wib)
	today, _ := parseDate("2026-12-13")
	tomorrow, _ := parseDate("2026-12-14")

	tests := []struct {
		name       string
		date       time.Time
		start, end int
		valid      bool
	}{
		{"besok sepanjang jam buka", tomorrow, 9, 22, true},
		{"hari ini setelah sekarang", today, 11, 13, true},
		{"hari ini jam sedang berjalan", today, 10, 12, false},
		{"tepat 90 hari lagi", today.AddDate(0, 0, 90), 9, 22, true},
		{"91 hari lagi", today.AddDate(0, 0, 91), 9, 10, false},
		{"kemarin", today.AddDate(0, 0, -1), 14, 15, false},
		{"sebelum buka", tomorrow, 8, 10, false},
		{"lewat tutup", tomorrow, 21, 23, false},
		{"selesai sama dengan mulai", tomorrow, 12, 12, false},
		{"selesai sebelum mulai", tomorrow, 14, 12, false},
		{"jam kosong dari form", tomorrow, 0, 0, false},
	}
	for _, tt := range tests {
		got := validateSlot(tt.date, tt.start, tt.end, now) == ""
		if got != tt.valid {
			t.Errorf("%s: valid = %v, want %v", tt.name, got, tt.valid)
		}
	}
}

func TestValidateSlotUsesWIB(t *testing.T) {
	// 02.30 UTC sama dengan 09.30 WIB, jadi slot 09.00 hari itu sudah lewat.
	now := time.Date(2026, 12, 14, 2, 30, 0, 0, time.UTC)
	date, _ := parseDate("2026-12-14")
	if validateSlot(date, 9, 10, now) == "" {
		t.Error("slot 09.00 WIB dianggap belum lewat padahal sekarang 09.30 WIB")
	}
	if validateSlot(date, 10, 11, now) != "" {
		t.Error("slot 10.00 WIB ditolak padahal belum lewat")
	}
}

func TestHolidayCache(t *testing.T) {
	year := time.Now().In(wib).Year()
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		fmt.Fprintf(w, `[{"date":"%s-12-25","localName":"Hari Raya Natal"}]`, r.URL.Path[1:])
	}))
	defer srv.Close()
	h := newHolidayCache(srv.URL + "/%d")
	ctx := context.Background()

	christmas, _ := parseDate(fmt.Sprintf("%d-12-25", year))
	if got := h.name(ctx, christmas); got != "Hari Raya Natal" {
		t.Errorf("name(25 Des) = %q, want Hari Raya Natal", got)
	}
	if got := h.name(ctx, christmas.AddDate(0, 0, 1)); got != "" {
		t.Errorf("name(26 Des) = %q, want kosong", got)
	}
	if calls != 1 {
		t.Errorf("API dipanggil %d kali untuk tahun yang sama, want 1", calls)
	}

	// Rentang melewati tahun baru, jadi tahun depan ikut diambil.
	list := h.between(ctx, christmas.AddDate(0, 0, -1), christmas.AddDate(1, 0, 1))
	if len(list) != 2 || list[0].Date >= list[1].Date {
		t.Errorf("between dua tahun = %v, want dua hari libur berurutan", list)
	}
	if list := h.between(ctx, christmas.AddDate(0, 0, 1), christmas.AddDate(0, 0, 3)); len(list) != 0 {
		t.Errorf("between setelah Natal = %v, want kosong", list)
	}

	h.forYear(ctx, year+5)
	if calls != 2 {
		t.Error("tahun di luar batas tetap memanggil API")
	}
}

func TestHolidayCacheFailure(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		http.Error(w, "down", http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	h := newHolidayCache(srv.URL + "/%d")
	year := time.Now().In(wib).Year()

	if days := h.forYear(context.Background(), year); days != nil {
		t.Errorf("forYear saat API gagal = %v, want nil", days)
	}
	h.forYear(context.Background(), year)
	if calls != 1 {
		t.Errorf("API dipanggil %d kali, want 1 (belum satu menit sejak gagal)", calls)
	}
	h.failedAt = time.Now().Add(-holidayRetryAfter)
	h.forYear(context.Background(), year)
	if calls != 2 {
		t.Errorf("API dipanggil %d kali, want 2 (dicoba lagi setelah satu menit)", calls)
	}
}

func TestBookingCanChange(t *testing.T) {
	now := time.Date(2026, 12, 14, 10, 30, 0, 0, wib)
	today, _ := parseDate("2026-12-14")
	tests := []struct {
		name string
		b    Booking
		want bool
	}{
		{"belum mulai", Booking{Date: today, StartHour: 11, Status: "booked"}, true},
		{"sedang berjalan", Booking{Date: today, StartHour: 10, Status: "booked"}, false},
		{"sudah dibatalkan", Booking{Date: today, StartHour: 15, Status: "cancelled"}, false},
		{"belum disetujui", Booking{Date: today, StartHour: 11, Status: "pending"}, true},
		{"ditolak", Booking{Date: today, StartHour: 11, Status: "rejected"}, false},
		{"menunggu ubah jadwal", Booking{Date: today, StartHour: 11, Status: "booked", Request: reqReschedule}, false},
		{"permintaan ditolak", Booking{Date: today, StartHour: 11, Status: "booked", Request: reqCancelRejected}, true},
	}
	for _, tt := range tests {
		if got := tt.b.canChange(now); got != tt.want {
			t.Errorf("%s: canChange = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestTotalPrice(t *testing.T) {
	if got := totalPrice(10, 13, 75000); got != 225000 {
		t.Errorf("totalPrice(10, 13, 75000) = %d, want 225000", got)
	}
}
