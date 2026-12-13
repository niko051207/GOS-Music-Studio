package main

import (
	"net/http"
	"time"
)

// Anggota 2 (niko051207): booking. Lihat docs/DESAIN.md bagian 8.

func (a *App) registerBookingRoutes(mux *http.ServeMux) {}

const (
	openHour  = 9
	closeHour = 22
)

// wib adalah zona waktu studio. Indonesia tidak memakai jam musim panas,
// jadi zona tetap UTC+7 cukup dan tidak bergantung pada data zona di server.
var wib = time.FixedZone("WIB", 7*60*60)

// parseDate membaca tanggal dari form atau JSON dengan format 2006-01-02.
func parseDate(s string) (time.Time, bool) {
	d, err := time.ParseInLocation(time.DateOnly, s, wib)
	return d, err == nil
}

// startTime adalah tanggal dan jam mulai booking dalam WIB.
func startTime(date time.Time, startHour int) time.Time {
	return time.Date(date.Year(), date.Month(), date.Day(), startHour, 0, 0, 0, wib)
}

// validateSlot mengembalikan pesan kesalahan, atau "" kalau jadwal boleh dipesan.
// Cek bentrok dilakukan terpisah di database.
func validateSlot(date time.Time, startHour, endHour int, now time.Time) string {
	switch {
	case startHour < openHour || endHour > closeHour:
		return "Jam booking antara 09.00 dan 22.00"
	case endHour <= startHour:
		return "Jam selesai harus setelah jam mulai"
	case !startTime(date, startHour).After(now):
		return "Waktu booking sudah lewat"
	}
	return ""
}

// totalPrice dihitung di server, tidak pernah diambil dari input pengguna.
func totalPrice(startHour, endHour, pricePerHour int) int {
	return (endHour - startHour) * pricePerHour
}
