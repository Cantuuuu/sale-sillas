package sillas

import (
	"embed"
	"html/template"
	"net/http"

	"modulo/kit/sale"
)

//go:embed screens
var screenFiles embed.FS

var pages = template.Must(template.ParseFS(screenFiles, "screens/*.html"))

func (s *Service) registerScreens(mux *http.ServeMux) {
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		sale.Render(w, s.log, pages, "customer.html", s.origins.Customer, nil)
	})
	mux.HandleFunc("GET /team", s.teamScreen)
	mux.HandleFunc("GET /settings", func(w http.ResponseWriter, _ *http.Request) {
		sale.Render(w, s.log, pages, "settings.html", s.origins.Merchant, nil)
	})
	mux.HandleFunc("GET /{script}", func(w http.ResponseWriter, r *http.Request) {
		switch r.PathValue("script") {
		case "customer.js", "team.js", "settings.js", "settings.css":
			http.ServeFileFS(w, r, screenFiles, "screens/"+r.PathValue("script"))
		default:
			http.NotFound(w, r)
		}
	})
}

func (s *Service) teamScreen(w http.ResponseWriter, r *http.Request) {
	if _, err := sale.InstallID(r); err != nil {
		http.NotFound(w, r)
		return
	}
	sale.Render(w, s.log, pages, "team.html", s.origins.Team, nil)
}
