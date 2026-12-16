package main

import "net/http"

// Tombol untuk fitur di luar cakupan (docs/DESAIN.md bagian 1) mengarah ke halaman kosong ini.
var placeholders = map[string]string{
	"lupa-password": "Lupa password",
}

func registerPlaceholderRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /segera/{fitur}", func(w http.ResponseWriter, r *http.Request) {
		title, ok := placeholders[r.PathValue("fitur")]
		if !ok {
			notFoundPage(w, r)
			return
		}
		render(w, r, "placeholder", title)
	})
}
