package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPickHour(t *testing.T) {
	taken := map[int]bool{13: true}
	tests := []struct {
		name               string
		h, start, end      int
		wantStart, wantEnd int
	}{
		{"pilihan pertama", 10, 0, 0, 10, 11},
		{"memperpanjang", 12, 10, 11, 10, 13},
		{"terhalang jam terisi", 14, 10, 11, 14, 15},
		{"ketuk sebelum pilihan", 9, 10, 12, 9, 10},
		{"ketuk di dalam pilihan", 11, 10, 13, 11, 12},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			start, end := pickHour(tt.h, tt.start, tt.end, taken)
			if start != tt.wantStart || end != tt.wantEnd {
				t.Errorf("= %d-%d, want %d-%d", start, end, tt.wantStart, tt.wantEnd)
			}
		})
	}
}

func TestSlotIsFree(t *testing.T) {
	taken := map[int]bool{13: true}
	for _, tt := range []struct {
		start, end int
		want       bool
	}{{10, 12, true}, {12, 14, false}, {0, 0, false}, {12, 10, false}, {8, 10, false}, {21, 23, false}} {
		if got := slotIsFree(tt.start, tt.end, taken); got != tt.want {
			t.Errorf("slotIsFree(%d, %d) = %v", tt.start, tt.end, got)
		}
	}
}

func TestFirstBookableDay(t *testing.T) {
	for hour, want := range map[int]string{8: "2026-12-16", 20: "2026-12-16", 21: "2026-12-17", 23: "2026-12-17"} {
		now := time.Date(2026, 12, 16, hour, 0, 0, 0, wib)
		if got := firstBookableDay(now).Format(time.DateOnly); got != want {
			t.Errorf("jam %d: %s, want %s", hour, got, want)
		}
	}
}

func TestAddPastHours(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 30, 0, 0, wib)
	taken := addPastHours(map[int]bool{15: true}, startTime(now, 0), now)
	for h, want := range map[int]bool{12: true, 13: false, 15: true, 16: false} {
		if taken[h] != want {
			t.Errorf("jam %d: %v, want %v", h, taken[h], want)
		}
	}
}

func TestLongDate(t *testing.T) {
	if got := longDate(time.Date(2026, 12, 17, 0, 0, 0, 0, wib)); got != "Kamis, 17 Desember 2026" {
		t.Errorf("longDate = %q", got)
	}
}

func TestStagePlot(t *testing.T) {
	items := stagePlot([]equipmentJSON{
		{Name: "Ampli gitar", Quantity: 2}, {Name: "Drum set", Quantity: 5}, {Name: "Kabel", Quantity: 3}, {Name: "Lampu", Quantity: 1},
	})
	count := map[string]int{}
	for _, it := range items {
		count[it.Kind]++
	}
	if count["ampli"] != 2 || count["drum"] != 1 || len(items) != 3 {
		t.Errorf("stagePlot = %+v", items)
	}
}

func TestSplitBookings(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 30, 0, 0, wib)
	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, wib) }
	// Urutan sama dengan bookingsByUser: terbaru di atas.
	data := splitBookings([]Booking{
		{ID: 1, Date: day(20), StartHour: 10, EndHour: 11, Status: "cancelled"},
		{ID: 2, Date: day(18), StartHour: 10, EndHour: 11, Status: "booked"},
		{ID: 3, Date: day(16), StartHour: 12, EndHour: 14, Status: "booked"},
		{ID: 4, Date: day(15), StartHour: 10, EndHour: 11, Status: "booked"},
	}, now)
	if len(data.Upcoming) != 2 || data.Upcoming[0].ID != 3 || data.Upcoming[1].ID != 2 {
		t.Fatalf("mendatang = %+v", data.Upcoming)
	}
	if data.Upcoming[0].CanChange || !data.Upcoming[1].CanChange {
		t.Error("booking yang sedang berlangsung tidak boleh diubah")
	}
	if len(data.History) != 2 || data.History[0].ID != 1 {
		t.Errorf("riwayat = %+v", data.History)
	}
}

func TestRoomPhoto(t *testing.T) {
	if got := roomPhoto(1); got != "/static/img/ruang-1.jpg" {
		t.Errorf("roomPhoto(1) = %q", got)
	}
	if got := roomPhoto(999); got != "" {
		t.Errorf("ruangan tanpa foto = %q, want kosong", got)
	}
}

func TestPlaceholder(t *testing.T) {
	if err := loadTemplates(); err != nil {
		t.Fatal(err)
	}
	h := (&App{}).routes()
	for path, want := range map[string]int{"/segera/galeri": http.StatusOK, "/segera/tidak-ada": http.StatusNotFound, "/dashboard": http.StatusSeeOther} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != want {
			t.Errorf("%s: status %d, want %d", path, w.Code, want)
		}
	}
}

func TestRenderBookingAndDashboard(t *testing.T) {
	if err := loadTemplates(); err != nil {
		t.Fatal(err)
	}
	user := &User{ID: 1, Name: "Budi Santoso", Role: "customer"}
	b := Booking{ID: 9, RoomName: "Ruang A", Date: time.Date(2026, 12, 17, 0, 0, 0, 0, wib), StartHour: 10, EndHour: 12, TotalPrice: 150000, Status: "booked"}
	tests := []struct {
		page string
		data any
		want []string
	}{
		{"bookings_form", bookingForm{Room: roomSummary{ID: 7, Name: "Ruang A", PricePerHour: 75000}, Date: "2026-12-17",
			StartHour: 10, EndHour: 12, Duration: 2, Total: 150000, Hours: []hourOption{{Hour: 13, Taken: true}}},
			[]string{`name="start_hour" value="10"`, `name="room_id" value="7"`, "Rp150.000", "13.00"}},
		{"bookings_form", bookingForm{BookingID: 9, Locked: true, Error: "Tidak bisa diubah"}, []string{"Tidak bisa diubah"}},
		{"dashboard", dashboardData{Upcoming: []dashboardItem{{b, true}}, History: []dashboardItem{{b, false}}},
			[]string{"/bookings/9/edit", "/bookings/9/cancel", "/segera/ulasan"}},
		{"dashboard", dashboardData{Notice: bookingNotices["booked"]}, []string{"Belum ada booking", "Booking berhasil"}},
	}
	for _, tt := range tests {
		w := httptest.NewRecorder()
		render(w, withUser(httptest.NewRequest("GET", "/", nil), user), tt.page, tt.data)
		for _, want := range tt.want {
			if !strings.Contains(w.Body.String(), want) {
				t.Errorf("%s tidak memuat %q", tt.page, want)
			}
		}
	}
}
