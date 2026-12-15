package main

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"time"
)

// Tampilan jadwal: pilihan tanggal dan jam di form booking, dan jam kosong di beranda.
// Semua pilihan berupa link biasa, jadi halaman jalan tanpa JavaScript.
// Aturan booking tetap di bookings.go dan dicek lagi saat form dikirim.

const scheduleDays = 14

type dayOption struct {
	Date    string // 2006-01-02
	Label   string // "Hari ini", "Besok", atau nama hari
	Short   string // "17 Des"
	Holiday string
	Picked  bool
	URL     string
}

type hourOption struct {
	Hour   int
	Taken  bool // sudah dipesan atau sudah lewat
	Picked bool
	URL    string
}

var (
	dayNames   = [...]string{"Minggu", "Senin", "Selasa", "Rabu", "Kamis", "Jumat", "Sabtu"}
	monthNames = [...]string{"Januari", "Februari", "Maret", "April", "Mei", "Juni", "Juli",
		"Agustus", "September", "Oktober", "November", "Desember"}
)

// longDate: "Kamis, 17 Desember 2026".
func longDate(d time.Time) string {
	return fmt.Sprintf("%s, %d %s %d", dayNames[d.Weekday()], d.Day(), monthNames[d.Month()-1], d.Year())
}

func shortDate(d time.Time) string {
	return fmt.Sprintf("%d %s", d.Day(), monthNames[d.Month()-1][:3])
}

// clockHour: 9 menjadi "09.00".
func clockHour(h int) string { return fmt.Sprintf("%02d.00", h) }

// firstBookableDay adalah hari ini, atau besok kalau jam mulai terakhir sudah lewat.
func firstBookableDay(now time.Time) time.Time {
	now = now.In(wib)
	if !startTime(now, closeHour-1).After(now) {
		now = now.AddDate(0, 0, 1)
	}
	return startTime(now, 0)
}

// pickHour menentukan jadwal setelah jam h diketuk. Jam setelah pilihan sekarang
// memperpanjang durasi kalau semua jam di antaranya kosong. Selain itu, pilihan
// dimulai lagi dari h.
func pickHour(h, start, end int, taken map[int]bool) (newStart, newEnd int) {
	if start == 0 || h < end {
		return h, h + 1
	}
	for i := end; i <= h; i++ {
		if taken[i] {
			return h, h + 1
		}
	}
	return start, h + 1
}

// slotIsFree: jadwal terisi, di dalam jam buka, dan tidak menyentuh jam yang tidak tersedia.
func slotIsFree(start, end int, taken map[int]bool) bool {
	if start < openHour || end > closeHour || end <= start {
		return false
	}
	for h := start; h < end; h++ {
		if taken[h] {
			return false
		}
	}
	return true
}

// takenHours mengembalikan jam yang tidak bisa dipesan per ruangan pada tanggal itu.
// exceptID dipakai saat ubah jadwal supaya booking itu sendiri tidak dihitung.
func (a *App) takenHours(ctx context.Context, date time.Time, exceptID int) (map[int]map[int]bool, error) {
	rows, err := a.db.QueryContext(ctx, `
		SELECT room_id, start_hour, end_hour FROM bookings
		WHERE date = ? AND status = 'booked' AND id <> ?`, date.Format(time.DateOnly), exceptID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	taken := map[int]map[int]bool{}
	for rows.Next() {
		var room, start, end int
		if err := rows.Scan(&room, &start, &end); err != nil {
			return nil, err
		}
		if taken[room] == nil {
			taken[room] = map[int]bool{}
		}
		for h := start; h < end; h++ {
			taken[room][h] = true
		}
	}
	return taken, rows.Err()
}

// addPastHours menandai jam yang sudah lewat sebagai tidak tersedia.
func addPastHours(taken map[int]bool, date, now time.Time) map[int]bool {
	all := map[int]bool{}
	for h := openHour; h < closeHour; h++ {
		if taken[h] || !startTime(date, h).After(now) {
			all[h] = true
		}
	}
	return all
}

// fillSchedule mengisi pilihan tanggal, pilihan jam, dan total harga di form booking.
func (a *App) fillSchedule(ctx context.Context, form *bookingForm, now time.Time) error {
	first := firstBookableDay(now)
	date, ok := parseDate(form.Date)
	if !ok || date.Before(first) {
		date = first
	}
	form.Date = date.Format(time.DateOnly)
	form.DateText = longDate(date)
	form.MinDate = first.Format(time.DateOnly)

	byRoom, err := a.takenHours(ctx, date, form.BookingID)
	if err != nil {
		return err
	}
	taken := addPastHours(byRoom[form.Room.ID], date, now)
	if !slotIsFree(form.StartHour, form.EndHour, taken) {
		form.StartHour, form.EndHour = 0, 0
	}

	form.Days = scheduleDaysFrom(first, now, form)
	last := first.AddDate(0, 0, scheduleDays-1)
	for _, h := range holidays.between(ctx, first, last) {
		for i := range form.Days {
			if form.Days[i].Date == h.Date {
				form.Days[i].Holiday = h.Name
			}
		}
	}
	form.Holiday = holidays.name(ctx, date)

	for h := openHour; h < closeHour; h++ {
		start, end := pickHour(h, form.StartHour, form.EndHour, taken)
		form.Hours = append(form.Hours, hourOption{
			Hour:   h,
			Taken:  taken[h],
			Picked: h >= form.StartHour && h < form.EndHour,
			URL:    form.scheduleURL(form.Date, start, end),
		})
	}
	form.Duration = form.EndHour - form.StartHour
	form.Total = totalPrice(form.StartHour, form.EndHour, form.Room.PricePerHour)
	return nil
}

func scheduleDaysFrom(first, now time.Time, form *bookingForm) []dayOption {
	today := now.In(wib)
	days := make([]dayOption, 0, scheduleDays)
	for i := range scheduleDays {
		d := first.AddDate(0, 0, i)
		date := d.Format(time.DateOnly)
		label := dayNames[d.Weekday()]
		switch date {
		case today.Format(time.DateOnly):
			label = "Hari ini"
		case today.AddDate(0, 0, 1).Format(time.DateOnly):
			label = "Besok"
		}
		days = append(days, dayOption{
			Date: date, Label: label, Short: shortDate(d),
			Picked: date == form.Date,
			URL:    form.scheduleURL(date, 0, 0),
		})
	}
	return days
}

// scheduleURL adalah alamat form ini dengan tanggal dan jam tertentu. start 0 berarti belum pilih jam.
func (f bookingForm) scheduleURL(date string, start, end int) string {
	q := url.Values{"date": {date}}
	if start > 0 {
		q.Set("start", strconv.Itoa(start))
		q.Set("end", strconv.Itoa(end))
	}
	path := "/bookings/new"
	if f.BookingID > 0 {
		path = fmt.Sprintf("/bookings/%d/edit", f.BookingID)
	} else {
		q.Set("room", strconv.Itoa(f.Room.ID))
	}
	return path + "?" + q.Encode() + "#jadwal"
}

// queryHours membaca pilihan jam dari link. Nilai yang salah menjadi 0 dan dianggap belum memilih.
func queryHours(q url.Values) (start, end int) {
	start, _ = strconv.Atoi(q.Get("start"))
	end, _ = strconv.Atoi(q.Get("end"))
	return start, end
}
