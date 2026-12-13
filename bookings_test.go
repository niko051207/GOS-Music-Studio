package main

import (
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

func TestTotalPrice(t *testing.T) {
	if got := totalPrice(10, 13, 75000); got != 225000 {
		t.Errorf("totalPrice(10, 13, 75000) = %d, want 225000", got)
	}
}
