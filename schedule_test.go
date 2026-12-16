package main

import (
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// useHolidays mengganti data hari libur selama test, supaya test tidak memanggil API.
func useHolidays(t *testing.T, days map[string]string) {
	t.Helper()
	old := holidays
	t.Cleanup(func() { holidays = old })
	year := time.Now().In(wib).Year()
	holidays = newHolidayCache("http://127.0.0.1:1/%d")
	holidays.byYear = map[int]map[string]string{year: days, year + 1: days}
}

func TestToggleHour(t *testing.T) {
	selected := map[int]bool{}
	for _, step := range []struct {
		press                 int
		wantStart, wantEnd    int
		wantMissing, wantHour string
	}{
		{10, 10, 11, "[]", "10"},
		{12, 10, 13, "[11]", "10,12"},
		{11, 10, 13, "[]", "10,11,12"},
		{10, 11, 13, "[]", "11,12"},
		{11, 12, 13, "[]", "12"},
		{12, 0, 0, "[]", ""},
	} {
		selected = toggleHour(selected, step.press)
		start, end, missing := selectedSlot(selected)
		if start != step.wantStart || end != step.wantEnd || fmt.Sprint(missing) != step.wantMissing {
			t.Errorf("tekan %d: %d-%d celah %v, want %d-%d celah %s", step.press, start, end, missing, step.wantStart, step.wantEnd, step.wantMissing)
		}
		link, _ := url.Parse(bookingForm{}.scheduleURL("2026-12-17", selected))
		if got := link.Query().Get("hours"); got != step.wantHour {
			t.Errorf("tekan %d: hours = %q, want %q", step.press, got, step.wantHour)
		}
		if back := queryHours(link.Query()); len(selected) > 0 && !maps.Equal(back, selected) {
			t.Errorf("tekan %d: link dibaca sebagai %v, want %v", step.press, back, selected)
		}
	}
}

func TestSelectHours(t *testing.T) {
	taken := map[int]bool{13: true}
	for _, tt := range []struct {
		query      string
		start, end int
		gap        string
	}{
		{"start=10&end=12", 10, 12, ""},
		{"start=12&end=14", 12, 13, ""}, // jam 13 tidak tersedia
		{"hours=10,12", 0, 0, "Pilih juga 11.00"},
		{"hours=12,14", 0, 0, "13.00 tidak tersedia"},
		{"hours=8,22,abc,-1", 0, 0, ""},
		{"start=-5&end=999999999", 0, 0, "13.00 tidak tersedia"},
	} {
		q, _ := url.ParseQuery(tt.query)
		form := bookingForm{Selected: queryHours(q)}
		form.selectHours(taken)
		if form.StartHour != tt.start || form.EndHour != tt.end || !strings.Contains(form.Gap, tt.gap) || (tt.gap == "") != (form.Gap == "") {
			t.Errorf("%s: %d-%d %q, want %d-%d %q", tt.query, form.StartHour, form.EndHour, form.Gap, tt.start, tt.end, tt.gap)
		}
	}
}

func TestHolidayClosed(t *testing.T) {
	today := startTime(time.Now().In(wib), 0)
	tomorrow := today.AddDate(0, 0, 1)
	useHolidays(t, map[string]string{today.Format(time.DateOnly): "Libur Uji"})
	if err := checkHoliday(t.Context(), today); err == nil {
		t.Error("booking di hari libur harus ditolak")
	}
	if err := checkHoliday(t.Context(), tomorrow); err != nil {
		t.Errorf("hari biasa ditolak: %v", err)
	}
	if got := firstOpenDay(t.Context(), today); !got.Equal(tomorrow) {
		t.Errorf("firstOpenDay = %v, want besok", got)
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
	for path, want := range map[string]int{"/segera/lupa-password": http.StatusOK, "/segera/kontak": http.StatusNotFound, "/segera/tidak-ada": http.StatusNotFound, "/dashboard": http.StatusSeeOther} {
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
		{"dashboard", dashboardData{Upcoming: []dashboardItem{{Booking: b, CanChange: true}}, History: []dashboardItem{{Booking: b, CanReview: true}}},
			[]string{"/bookings/9/edit", "/bookings/9/cancel", "/bookings/9/review"}},
		{"dashboard", dashboardData{Notice: dashboardNotices["booked"]}, []string{"Belum ada booking", "menunggu persetujuan admin"}},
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
