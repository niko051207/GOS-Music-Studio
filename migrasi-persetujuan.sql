-- Menambah persetujuan admin ke database yang sudah ada, tanpa menghapus data.
-- Jalankan sekali: mysql -u root gos_studio -e "source migrasi-persetujuan.sql"
-- Tidak perlu kalau database dibuat ulang dengan schema.sql.
-- Booking lama yang berstatus booked dianggap sudah disetujui.

ALTER TABLE bookings
  MODIFY status ENUM('pending','booked','rejected','cancelled') NOT NULL DEFAULT 'pending',
  ADD COLUMN request ENUM('','reschedule','cancel','reschedule_rejected','cancel_rejected') NOT NULL DEFAULT '',
  ADD COLUMN new_date DATE NULL,
  ADD COLUMN new_start_hour TINYINT NULL,
  ADD COLUMN new_end_hour TINYINT NULL,
  ADD COLUMN new_total_price INT NULL;
