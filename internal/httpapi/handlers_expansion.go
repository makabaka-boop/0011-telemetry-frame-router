package httpapi

import (
	"encoding/json"
	"net/http"
	"strconv"

	"telemetry-frame-router/internal/alert"
	"telemetry-frame-router/internal/outbox"
	"telemetry-frame-router/internal/stats"
)

// ---- Statistics ----

func (h *Handlers) StatsSummary(w http.ResponseWriter, r *http.Request) {
	sum, err := h.stats.Summary(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL", "internal error")
		return
	}
	writeJSON(w, http.StatusOK, sum)
}

func (h *Handlers) StatsDevices(w http.ResponseWriter, r *http.Request) {
	limit, offset := paging(r)
	page, err := h.stats.ListDevices(r.Context(), stats.DeviceStatsQuery{Limit: limit, Offset: offset})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL", "internal error")
		return
	}
	writeJSON(w, http.StatusOK, page)
}

// ---- Alerts ----

func (h *Handlers) ListAlerts(w http.ResponseWriter, r *http.Request) {
	limit, offset := paging(r)
	page, err := h.alerts.List(r.Context(), alert.Query{
		Status:   r.URL.Query().Get("status"),
		DeviceNo: r.URL.Query().Get("device_no"),
		Limit:    limit,
		Offset:   offset,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL", "internal error")
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (h *Handlers) AckAlert(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION", "invalid id")
		return
	}
	var body struct {
		Operator string `json:"operator"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	a, err := h.alerts.Acknowledge(r.Context(), id, body.Operator)
	if err != nil {
		if err == alert.ErrNotFound {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "alert not found or already handled")
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL", "internal error")
		return
	}
	writeJSON(w, http.StatusOK, a)
}

// ---- Outbox ----

func (h *Handlers) ListOutbox(w http.ResponseWriter, r *http.Request) {
	limit, offset := paging(r)
	page, err := h.outbox.List(r.Context(), outbox.Query{
		Status: r.URL.Query().Get("status"),
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL", "internal error")
		return
	}
	writeJSON(w, http.StatusOK, page)
}

// ---- CSV Import ----

func (h *Handlers) ImportDevices(w http.ResponseWriter, r *http.Request) {
	res, err := h.importer.ImportDevices(r.Context(), r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION", "invalid csv: "+err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

func (h *Handlers) ImportPoints(w http.ResponseWriter, r *http.Request) {
	res, err := h.importer.ImportPoints(r.Context(), r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION", "invalid csv: "+err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

// ---- WebSocket ----

func (h *Handlers) WS(w http.ResponseWriter, r *http.Request) {
	h.hub.ServeHTTP(w, r)
}
