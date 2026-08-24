package httpapi

import (
	"net/http"
)

func NewRouter(h *Handlers, staticDir string) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", h.Healthz)
	mux.HandleFunc("POST /api/v1/frames", h.IngestFrame)

	mux.HandleFunc("POST /api/v1/devices", h.CreateDevice)
	mux.HandleFunc("GET /api/v1/devices", h.ListDevices)
	mux.HandleFunc("GET /api/v1/devices/{deviceNo}", h.GetDevice)
	mux.HandleFunc("PUT /api/v1/devices/{deviceNo}", h.UpdateDevice)
	mux.HandleFunc("DELETE /api/v1/devices/{deviceNo}", h.DeleteDevice)
	mux.HandleFunc("PATCH /api/v1/devices/{deviceNo}/status", h.SetDeviceStatus)

	mux.HandleFunc("POST /api/v1/points", h.CreatePoint)
	mux.HandleFunc("GET /api/v1/points", h.ListPoints)
	mux.HandleFunc("GET /api/v1/points/{deviceNo}/{pointCode}", h.GetPoint)
	mux.HandleFunc("PUT /api/v1/points/{deviceNo}/{pointCode}", h.UpdatePoint)
	mux.HandleFunc("DELETE /api/v1/points/{deviceNo}/{pointCode}", h.DeletePoint)

	mux.HandleFunc("POST /api/v1/routes", h.CreateRoute)
	mux.HandleFunc("GET /api/v1/routes", h.ListRoutes)
	mux.HandleFunc("GET /api/v1/routes/{id}", h.GetRoute)
	mux.HandleFunc("PUT /api/v1/routes/{id}", h.UpdateRoute)
	mux.HandleFunc("DELETE /api/v1/routes/{id}", h.DeleteRoute)
	mux.HandleFunc("PATCH /api/v1/routes/{id}/status", h.SetRouteStatus)

	mux.HandleFunc("GET /api/v1/records", h.ListRecords)
	mux.HandleFunc("GET /api/v1/drop-logs", h.ListDrops)
	mux.HandleFunc("GET /api/v1/change-history", h.ListHistory)

	// First expansion endpoints
	mux.HandleFunc("GET /api/v1/stats", h.StatsSummary)
	mux.HandleFunc("GET /api/v1/stats/devices", h.StatsDevices)
	mux.HandleFunc("GET /api/v1/alerts", h.ListAlerts)
	mux.HandleFunc("PATCH /api/v1/alerts/{id}/ack", h.AckAlert)
	mux.HandleFunc("GET /api/v1/outbox", h.ListOutbox)
	mux.HandleFunc("POST /api/v1/importer/devices", h.ImportDevices)
	mux.HandleFunc("POST /api/v1/importer/points", h.ImportPoints)
	mux.HandleFunc("GET /api/v1/ws", h.WS)

	// Static frontend
	mux.Handle("GET /", http.FileServer(http.Dir(staticDir)))

	return recoverer(logging(mux))
}
