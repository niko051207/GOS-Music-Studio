package main

import "net/http"

// Tombol untuk fitur di luar cakupan (docs/DESAIN.md bagian 1) mengarah ke halaman kosong ini.
var placeholders = map[string]string{
	"galeri":        "Galeri",
	"kontak":        "Kontak",
	"bantuan":       "Bantuan",
	"lupa-password": "Lupa password",
	"ulasan":        "Tulis ulasan",
}

func registerPlaceholderRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /segera/{fitur}", func(w http.ResponseWriter, r *http.Request) {
		title, ok := placeholders[r.PathValue("fitur")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		render(w, r, "placeholder", title)
	})
}
