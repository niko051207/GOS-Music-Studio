package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"sync"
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

// holidays membaca hari libur nasional dari Nager.Date. Hasilnya disimpan per
// tahun, jadi API hanya dipanggil sekali per tahun selama server hidup.
// Kalau API gagal, booking tetap jalan, hanya label libur yang tidak tampil.
type holidayCache struct {
	url    string // berisi %d untuk tahun
	client *http.Client
	mu     sync.Mutex
	byYear map[int]map[string]string // tahun -> tanggal -> nama libur
}

var holidays = newHolidayCache("https://date.nager.at/api/v3/PublicHolidays/%d/ID")

func newHolidayCache(url string) *holidayCache {
	return &holidayCache{
		url:    url,
		client: &http.Client{Timeout: 5 * time.Second},
		byYear: map[int]map[string]string{},
	}
}

// name mengembalikan nama hari libur pada tanggal itu, atau "" kalau bukan libur.
func (h *holidayCache) name(ctx context.Context, date time.Time) string {
	return h.forYear(ctx, date.Year())[date.Format(time.DateOnly)]
}

// forYear hanya mengambil tahun ini dan tahun depan, supaya tanggal asal dari
// pengguna tidak bisa memicu banyak panggilan keluar.
func (h *holidayCache) forYear(ctx context.Context, year int) map[string]string {
	thisYear := time.Now().In(wib).Year()
	if year < thisYear || year > thisYear+1 {
		return nil
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	if days, ok := h.byYear[year]; ok {
		return days
	}
	days, err := h.fetch(ctx, year)
	if err != nil {
		log.Printf("hari libur %d: %v", year, err)
		return nil
	}
	h.byYear[year] = days
	return days
}

func (h *holidayCache) fetch(ctx context.Context, year int) (map[string]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf(h.url, year), nil)
	if err != nil {
		return nil, err
	}
	resp, err := h.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}

	var list []struct {
		Date      string `json:"date"`
		LocalName string `json:"localName"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBodySize)).Decode(&list); err != nil {
		return nil, err
	}
	days := make(map[string]string, len(list))
	for _, d := range list {
		days[d.Date] = d.LocalName
	}
	return days, nil
}
