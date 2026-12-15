package main

import "strings"

// Denah panggung (stage plot) digambar dari daftar alat ruangan, jadi ruangan baru
// yang ditambah admin otomatis punya gambar. Bentuk tiap alat ada di layout.html.

type plotItem struct {
	Kind string // id gambar di layout.html tanpa awalan "alat-"
	X, Y int
}

// plotSpots: titik tengah tiap alat pada bidang 320 x 200. Alat yang jumlahnya
// melebihi tempat tidak digambar, tapi tetap ada di daftar alat.
var plotSpots = map[string][][2]int{
	"drum":     {{160, 60}},
	"ampli":    {{88, 42}, {232, 42}, {40, 62}, {280, 62}},
	"keyboard": {{66, 112}, {254, 112}},
	"mixer":    {{160, 112}},
	"gitar":    {{118, 102}, {202, 102}},
	"mikrofon": {{160, 158}, {106, 158}, {214, 158}},
	"pengeras": {{28, 28}, {292, 28}},
}

// plotKeywords dicek berurutan: "Ampli gitar" adalah ampli, bukan gitar.
var plotKeywords = []struct{ word, kind string }{
	{"ampli", "ampli"},
	{"drum", "drum"},
	{"mik", "mikrofon"},
	{"mic", "mikrofon"},
	{"keyboard", "keyboard"},
	{"piano", "keyboard"},
	{"interface", "mixer"},
	{"mixer", "mixer"},
	{"speaker", "pengeras"},
	{"monitor", "pengeras"},
	{"gitar", "gitar"},
	{"bass", "gitar"},
}

func stagePlot(equipment []equipmentJSON) []plotItem {
	used := map[string]int{}
	var items []plotItem
	for _, e := range equipment {
		kind := plotKind(e.Name)
		spots := plotSpots[kind]
		for range e.Quantity {
			if used[kind] >= len(spots) {
				break
			}
			spot := spots[used[kind]]
			used[kind]++
			items = append(items, plotItem{kind, spot[0], spot[1]})
		}
	}
	return items
}

func plotKind(name string) string {
	name = strings.ToLower(name)
	for _, k := range plotKeywords {
		if strings.Contains(name, k.word) {
			return k.kind
		}
	}
	return ""
}
