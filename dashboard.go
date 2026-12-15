package main

import (
	"context"
	"net/http"
	"slices"
	"time"
)

// Anggota 3 (mdaffarg): dashboard dan ulasan. Lihat docs/DESAIN.md bagian 9.

// Di branch desain ini baru halaman bacanya. Ulasan, cuaca, dan API belum ada.

func (a *App) registerDashboardRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /dashboard", requireLogin(a.dashboardPage))
}

type dashboardItem struct {
	Booking
	CanChange bool
}

type dashboardData struct {
	Upcoming []dashboardItem // yang paling dekat di atas
	History  []dashboardItem // yang terbaru di atas
}

func (a *App) dashboardPage(w http.ResponseWriter, r *http.Request) {
	list, err := a.bookingsByUser(r.Context(), currentUser(r).ID)
	if err != nil {
		serverError(w, r, err)
		return
	}
	render(w, r, "dashboard", splitBookings(list, time.Now()))
}

// splitBookings memisahkan booking aktif yang belum selesai dari riwayat.
// list harus urut dari yang terbaru, seperti hasil bookingsByUser.
func splitBookings(list []Booking, now time.Time) dashboardData {
	var data dashboardData
	for _, b := range list {
		item := dashboardItem{b, b.canChange(now)}
		if b.Status == "booked" && startTime(b.Date, b.EndHour).After(now) {
			data.Upcoming = append(data.Upcoming, item)
		} else {
			data.History = append(data.History, item)
		}
	}
	slices.Reverse(data.Upcoming)
	return data
}

type Review struct {
	UserName string
	Rating   int
	Comment  string
}

// reviewsByRoom dipakai Anggota 1 di halaman detail ruangan. Diisi oleh Anggota 3.
func (a *App) reviewsByRoom(ctx context.Context, roomID int) ([]Review, error) {
	return nil, nil
}
