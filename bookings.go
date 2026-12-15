package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Anggota 2 (niko051207): booking. Lihat docs/DESAIN.md bagian 8.

// bookingLimit membatasi pembuatan booking per IP. Dipakai juga oleh API booking,
// supaya batasnya tidak bisa digandakan lewat web dan API.
var bookingLimit = newLimiter(10, time.Minute)

func (a *App) registerBookingRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /bookings/new", requireLogin(a.newBookingPage))
	mux.HandleFunc("POST /bookings", requireLogin(bookingLimit.wrap(a.createBookingWeb)))
	mux.HandleFunc("GET /bookings/{id}/edit", requireLogin(a.editBookingPage))
	mux.HandleFunc("POST /bookings/{id}", requireLogin(a.rescheduleBookingWeb))
	mux.HandleFunc("POST /bookings/{id}/cancel", requireLogin(a.cancelBookingWeb))

	a.registerBookingAPIRoutes(mux)
}

// bookingForm adalah data halaman bookings_form, dipakai untuk buat dan ubah jadwal.
type bookingForm struct {
	BookingID int // 0 berarti booking baru
	Room      roomSummary
	Date      string
	StartHour int
	EndHour   int
	Locked    bool // booking sudah dimulai atau dibatalkan
	Error     string

	// Diisi fillSchedule.
	DateText string
	MinDate  string
	Holiday  string // nama hari libur pada tanggal yang dipilih
	Days     []dayOption
	Hours    []hourOption
	Duration int
	Total    int
}

func (a *App) newBookingPage(w http.ResponseWriter, r *http.Request) {
	room, err := a.activeRoom(r.Context(), r.URL.Query().Get("room"))
	if err != nil {
		a.bookingFailed(w, r, bookingForm{}, err)
		return
	}
	form := bookingForm{Room: room, Date: r.URL.Query().Get("date")}
	form.StartHour, form.EndHour = queryHours(r.URL.Query())
	a.showBookingForm(w, r, http.StatusOK, form)
}

func (a *App) createBookingWeb(w http.ResponseWriter, r *http.Request) {
	room, err := a.activeRoom(r.Context(), r.FormValue("room_id"))
	if err != nil {
		a.bookingFailed(w, r, bookingForm{}, err)
		return
	}
	form := formSlot(r, bookingForm{Room: room})
	date, ok := parseDate(form.Date)
	if !ok {
		form.Error = msgInvalidDate
		a.showBookingForm(w, r, http.StatusBadRequest, form)
		return
	}
	_, err = a.createBooking(r.Context(), currentUser(r).ID, room.ID, date, form.StartHour, form.EndHour)
	if err != nil {
		a.bookingFailed(w, r, form, err)
		return
	}
	http.Redirect(w, r, "/dashboard?msg=booked", http.StatusSeeOther)
}

func (a *App) editBookingPage(w http.ResponseWriter, r *http.Request) {
	form, err := a.ownedBookingForm(r)
	if err != nil {
		a.bookingFailed(w, r, form, err)
		return
	}
	if form.Locked {
		form.Error = errCannotChange.Error()
	}
	// Tanpa tanggal di link, form menampilkan jadwal booking sekarang.
	if date := r.URL.Query().Get("date"); date != "" {
		form.Date = date
		form.StartHour, form.EndHour = queryHours(r.URL.Query())
	}
	a.showBookingForm(w, r, http.StatusOK, form)
}

func (a *App) rescheduleBookingWeb(w http.ResponseWriter, r *http.Request) {
	form, err := a.ownedBookingForm(r)
	if err != nil {
		a.bookingFailed(w, r, form, err)
		return
	}
	form = formSlot(r, form)
	date, ok := parseDate(form.Date)
	if !ok {
		form.Error = msgInvalidDate
		a.showBookingForm(w, r, http.StatusBadRequest, form)
		return
	}
	err = a.rescheduleBooking(r.Context(), form.BookingID, currentUser(r).ID, date, form.StartHour, form.EndHour)
	if err != nil {
		a.bookingFailed(w, r, form, err)
		return
	}
	http.Redirect(w, r, "/dashboard?msg=changed", http.StatusSeeOther)
}

func (a *App) cancelBookingWeb(w http.ResponseWriter, r *http.Request) {
	form, err := a.ownedBookingForm(r)
	if err == nil {
		err = a.cancelBooking(r.Context(), form.BookingID, currentUser(r).ID)
	}
	if err != nil {
		a.bookingFailed(w, r, form, err)
		return
	}
	http.Redirect(w, r, "/dashboard?msg=cancelled", http.StatusSeeOther)
}

// ownedBookingForm mengisi form dari booking milik user yang login.
func (a *App) ownedBookingForm(r *http.Request) (bookingForm, error) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		return bookingForm{}, errBookingNotFound
	}
	b, err := a.bookingByOwner(r.Context(), id, currentUser(r).ID)
	if err != nil {
		return bookingForm{}, err
	}
	room, err := a.roomByID(r.Context(), b.RoomID)
	if err != nil {
		return bookingForm{}, err
	}
	return bookingForm{
		BookingID: b.ID,
		Room:      room,
		Date:      b.Date.Format(time.DateOnly),
		StartHour: b.StartHour,
		EndHour:   b.EndHour,
		Locked:    !b.canChange(time.Now()),
	}, nil
}

// formSlot mengambil tanggal dan jam dari form. Jam yang bukan angka menjadi 0
// dan nanti ditolak oleh validateSlot.
func formSlot(r *http.Request, form bookingForm) bookingForm {
	form.Date = r.FormValue("date")
	form.StartHour, _ = strconv.Atoi(r.FormValue("start_hour"))
	form.EndHour, _ = strconv.Atoi(r.FormValue("end_hour"))
	return form
}

// bookingFailed memilih jawaban untuk tiap jenis kesalahan booking.
func (a *App) bookingFailed(w http.ResponseWriter, r *http.Request, form bookingForm, err error) {
	var userErr bookingError
	switch {
	case errors.Is(err, errBookingNotFound):
		http.NotFound(w, r)
	case errors.Is(err, errRoomClosed) && form.Room.ID == 0:
		http.NotFound(w, r)
	case errors.As(err, &userErr):
		form.Error = userErr.Error()
		a.showBookingForm(w, r, userErr.status(), form)
	default:
		serverError(w, r, err)
	}
}

func (a *App) showBookingForm(w http.ResponseWriter, r *http.Request, status int, form bookingForm) {
	if !form.Locked {
		if err := a.fillSchedule(r.Context(), &form, time.Now()); err != nil {
			serverError(w, r, err)
			return
		}
	}
	renderStatus(w, r, status, "bookings_form", form)
}

// roomSummary adalah data ruangan yang tampil di form booking.
type roomSummary struct {
	ID           int
	Name         string
	PricePerHour int
	Active       bool
}

func (a *App) roomByID(ctx context.Context, id int) (roomSummary, error) {
	room := roomSummary{ID: id}
	err := a.db.QueryRowContext(ctx,
		`SELECT name, price_per_hour, is_active FROM rooms WHERE id = ?`, id).
		Scan(&room.Name, &room.PricePerHour, &room.Active)
	if errors.Is(err, sql.ErrNoRows) {
		return roomSummary{}, errRoomClosed
	}
	return room, err
}

// activeRoom membaca id ruangan dari input. Ruangan yang tidak ada atau nonaktif
// dianggap tidak tersedia.
func (a *App) activeRoom(ctx context.Context, idText string) (roomSummary, error) {
	id, err := strconv.Atoi(idText)
	if err != nil {
		return roomSummary{}, errRoomClosed
	}
	room, err := a.roomByID(ctx, id)
	if err == nil && !room.Active {
		return roomSummary{}, errRoomClosed
	}
	return room, err
}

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

type holiday struct {
	Date string // 2006-01-02
	Name string
}

// between mengembalikan hari libur dari tanggal from sampai to, urut tanggal.
func (h *holidayCache) between(ctx context.Context, from, to time.Time) []holiday {
	start, end := from.Format(time.DateOnly), to.Format(time.DateOnly)
	var list []holiday
	for year := from.Year(); year <= to.Year(); year++ {
		for date, name := range h.forYear(ctx, year) {
			if date >= start && date <= end {
				list = append(list, holiday{date, name})
			}
		}
	}
	slices.SortFunc(list, func(a, b holiday) int { return strings.Compare(a.Date, b.Date) })
	return list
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

type Booking struct {
	ID         int
	RoomID     int
	RoomName   string
	Date       time.Time
	StartHour  int
	EndHour    int
	TotalPrice int
	Status     string
}

// canChange: hanya booking aktif yang belum dimulai yang boleh diubah atau dibatalkan.
func (b Booking) canChange(now time.Time) bool {
	return b.Status == "booked" && startTime(b.Date, b.StartHour).After(now)
}

// bookingError adalah kesalahan yang pesannya aman ditampilkan ke pengguna.
type bookingError string

func (e bookingError) Error() string { return string(e) }

// status: 409 untuk jadwal yang bentrok, 400 untuk kesalahan lain.
func (e bookingError) status() int {
	if e == errSlotTaken {
		return http.StatusConflict
	}
	return http.StatusBadRequest
}

const msgInvalidDate = "Tanggal tidak valid"

var (
	errBookingNotFound = errors.New("booking not found")
	errRoomClosed      = bookingError("Ruangan tidak tersedia")
	errSlotTaken       = bookingError("Jadwal itu sudah dipesan orang lain")
	errCannotChange    = bookingError("Booking yang sudah dimulai atau dibatalkan tidak bisa diubah")
)

// createBooking menyimpan booking baru dan mengembalikan id-nya.
func (a *App) createBooking(ctx context.Context, userID, roomID int, date time.Time, startHour, endHour int) (int64, error) {
	if msg := validateSlot(date, startHour, endHour, time.Now()); msg != "" {
		return 0, bookingError(msg)
	}
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	price, err := lockRoom(ctx, tx, roomID)
	if err != nil {
		return 0, err
	}
	if err := checkSlotFree(ctx, tx, roomID, date, startHour, endHour, 0); err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, `
		INSERT INTO bookings (user_id, room_id, date, start_hour, end_hour, total_price)
		VALUES (?, ?, ?, ?, ?, ?)`,
		userID, roomID, date.Format(time.DateOnly), startHour, endHour, totalPrice(startHour, endHour, price))
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// rescheduleBooking mengganti tanggal dan jam. Ruangan tidak bisa diganti.
func (a *App) rescheduleBooking(ctx context.Context, id, userID int, date time.Time, startHour, endHour int) error {
	now := time.Now()
	if msg := validateSlot(date, startHour, endHour, now); msg != "" {
		return bookingError(msg)
	}
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	b, err := ownedBooking(ctx, tx, id, userID)
	if err != nil {
		return err
	}
	if !b.canChange(now) {
		return errCannotChange
	}
	price, err := lockRoom(ctx, tx, b.RoomID)
	if err != nil {
		return err
	}
	if err := checkSlotFree(ctx, tx, b.RoomID, date, startHour, endHour, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE bookings SET date = ?, start_hour = ?, end_hour = ?, total_price = ?
		WHERE id = ?`,
		date.Format(time.DateOnly), startHour, endHour, totalPrice(startHour, endHour, price), id); err != nil {
		return err
	}
	return tx.Commit()
}

// cancelBooking mengubah status menjadi cancelled. Baris tidak dihapus.
func (a *App) cancelBooking(ctx context.Context, id, userID int) error {
	b, err := ownedBooking(ctx, a.db, id, userID)
	if err != nil {
		return err
	}
	if !b.canChange(time.Now()) {
		return errCannotChange
	}
	_, err = a.db.ExecContext(ctx,
		`UPDATE bookings SET status = 'cancelled' WHERE id = ? AND status = 'booked'`, id)
	return err
}

// bookingByOwner mengambil satu booking milik pengguna. Booking milik orang lain
// dianggap tidak ada, supaya id booking orang lain tidak bisa ditebak.
func (a *App) bookingByOwner(ctx context.Context, id, userID int) (Booking, error) {
	return ownedBooking(ctx, a.db, id, userID)
}

// queryer dipenuhi oleh *sql.DB dan *sql.Tx.
type queryer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func ownedBooking(ctx context.Context, q queryer, id, userID int) (Booking, error) {
	var b Booking
	err := q.QueryRowContext(ctx, `
		SELECT b.id, b.room_id, r.name, b.date, b.start_hour, b.end_hour, b.total_price, b.status
		FROM bookings b JOIN rooms r ON r.id = b.room_id
		WHERE b.id = ? AND b.user_id = ?`, id, userID).
		Scan(&b.ID, &b.RoomID, &b.RoomName, &b.Date, &b.StartHour, &b.EndHour, &b.TotalPrice, &b.Status)
	if errors.Is(err, sql.ErrNoRows) {
		return Booking{}, errBookingNotFound
	}
	return b, err
}

// lockRoom mengunci baris ruangan sampai transaksi selesai. Dua booking untuk
// ruangan yang sama jadi antre, sehingga cek bentrok tidak bisa lolos bersamaan.
func lockRoom(ctx context.Context, tx *sql.Tx, roomID int) (pricePerHour int, err error) {
	var active bool
	err = tx.QueryRowContext(ctx,
		`SELECT price_per_hour, is_active FROM rooms WHERE id = ? FOR UPDATE`, roomID).
		Scan(&pricePerHour, &active)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !active) {
		return 0, errRoomClosed
	}
	return pricePerHour, err
}

// checkSlotFree menolak jadwal yang beririsan dengan booking aktif lain.
// exceptID dipakai saat ubah jadwal supaya booking itu sendiri tidak dihitung.
func checkSlotFree(ctx context.Context, tx *sql.Tx, roomID int, date time.Time, startHour, endHour, exceptID int) error {
	var taken bool
	err := tx.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM bookings
			WHERE room_id = ? AND date = ? AND status = 'booked' AND id <> ?
			  AND start_hour < ? AND end_hour > ?
		)`, roomID, date.Format(time.DateOnly), exceptID, endHour, startHour).Scan(&taken)
	if err != nil {
		return err
	}
	if taken {
		return errSlotTaken
	}
	return nil
}
