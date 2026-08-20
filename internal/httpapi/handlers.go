package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"telemetry-frame-router/internal/alert"
	"telemetry-frame-router/internal/device"
	"telemetry-frame-router/internal/droplog"
	"telemetry-frame-router/internal/history"
	"telemetry-frame-router/internal/importer"
	"telemetry-frame-router/internal/ingest"
	"telemetry-frame-router/internal/model"
	"telemetry-frame-router/internal/outbox"
	"telemetry-frame-router/internal/point"
	"telemetry-frame-router/internal/record"
	"telemetry-frame-router/internal/route"
	"telemetry-frame-router/internal/stats"
	"telemetry-frame-router/internal/ws"
)

type Handlers struct {
	devices  *device.Service
	points   *point.Service
	routes   *route.Service
	records  *record.Service
	drops    *droplog.Service
	history  *history.Service
	ingest   *ingest.Service
	stats    *stats.Service
	alerts   *alert.Service
	outbox   *outbox.Service
	importer *importer.Service
	hub      *ws.Hub
}

func NewHandlers(devices *device.Service, points *point.Service, routes *route.Service, records *record.Service, drops *droplog.Service, history *history.Service, ingest *ingest.Service) *Handlers {
	return &Handlers{devices: devices, points: points, routes: routes, records: records, drops: drops, history: history, ingest: ingest}
}

// WithExpansion wires the first-expansion services into the handler set.
func (h *Handlers) WithExpansion(stats *stats.Service, alerts *alert.Service, outbox *outbox.Service, importer *importer.Service, hub *ws.Hub) *Handlers {
	h.stats = stats
	h.alerts = alerts
	h.outbox = outbox
	h.importer = importer
	h.hub = hub
	return h
}

func (h *Handlers) Healthz(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "time": time.Now().UTC().Format(time.RFC3339)})
}

func (h *Handlers) IngestFrame(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 4096))
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_FRAME", "unable to read body")
		return
	}
	res, err := h.ingest.Process(r.Context(), raw)
	if err != nil {
		var ie *ingest.Error
		if errors.As(err, &ie) {
			switch ie.Kind {
			case ingest.KindCRCFail:
				writeError(w, http.StatusUnprocessableEntity, ie.Code, ie.Message)
			case ingest.KindUnregistered:
				writeError(w, http.StatusNotFound, ie.Code, ie.Message)
			case ingest.KindDisabled:
				writeError(w, http.StatusNotFound, ie.Code, ie.Message)
			default:
				writeError(w, http.StatusBadRequest, ie.Code, ie.Message)
			}
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL", "internal error")
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// ---- Devices ----

func (h *Handlers) CreateDevice(w http.ResponseWriter, r *http.Request) {
	var in model.DeviceInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION", "invalid json body")
		return
	}
	if in.DeviceNo == "" || in.Name == "" {
		writeError(w, http.StatusBadRequest, "VALIDATION", "device_no and name are required")
		return
	}
	d, err := h.devices.Create(r.Context(), in)
	if err != nil {
		if errors.Is(err, device.ErrConflict) {
			writeError(w, http.StatusConflict, "CONFLICT", "device already exists")
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL", "internal error")
		return
	}
	writeJSON(w, http.StatusCreated, d)
}

func (h *Handlers) ListDevices(w http.ResponseWriter, r *http.Request) {
	limit, offset := paging(r)
	page, err := h.devices.List(r.Context(), limit, offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL", "internal error")
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (h *Handlers) GetDevice(w http.ResponseWriter, r *http.Request) {
	deviceNo := r.PathValue("deviceNo")
	d, err := h.devices.Get(r.Context(), deviceNo)
	if err != nil {
		if errors.Is(err, device.ErrNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "device not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL", "internal error")
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (h *Handlers) UpdateDevice(w http.ResponseWriter, r *http.Request) {
	deviceNo := r.PathValue("deviceNo")
	var in model.DeviceInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION", "invalid json body")
		return
	}
	in.DeviceNo = deviceNo
	d, err := h.devices.Update(r.Context(), deviceNo, in)
	if err != nil {
		if errors.Is(err, device.ErrNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "device not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL", "internal error")
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (h *Handlers) SetDeviceStatus(w http.ResponseWriter, r *http.Request) {
	deviceNo := r.PathValue("deviceNo")
	var body struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION", "invalid json body")
		return
	}
	if body.Status != "registered" && body.Status != "disabled" {
		writeError(w, http.StatusBadRequest, "VALIDATION", "status must be registered or disabled")
		return
	}
	d, err := h.devices.SetStatus(r.Context(), deviceNo, body.Status)
	if err != nil {
		if errors.Is(err, device.ErrNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "device not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL", "internal error")
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (h *Handlers) DeleteDevice(w http.ResponseWriter, r *http.Request) {
	deviceNo := r.PathValue("deviceNo")
	if err := h.devices.Delete(r.Context(), deviceNo); err != nil {
		if errors.Is(err, device.ErrNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "device not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL", "internal error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- Points ----

func (h *Handlers) CreatePoint(w http.ResponseWriter, r *http.Request) {
	var in model.PointInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION", "invalid json body")
		return
	}
	if in.DeviceNo == "" || in.PointCode == "" || in.PointType == "" {
		writeError(w, http.StatusBadRequest, "VALIDATION", "device_no, point_code and point_type are required")
		return
	}
	p, err := h.points.Create(r.Context(), in)
	if err != nil {
		if errors.Is(err, point.ErrConflict) {
			writeError(w, http.StatusConflict, "CONFLICT", "point already exists")
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL", "internal error")
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (h *Handlers) ListPoints(w http.ResponseWriter, r *http.Request) {
	deviceNo := r.URL.Query().Get("device_no")
	limit, offset := paging(r)
	page, err := h.points.List(r.Context(), deviceNo, limit, offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL", "internal error")
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (h *Handlers) GetPoint(w http.ResponseWriter, r *http.Request) {
	deviceNo := r.PathValue("deviceNo")
	pointCode := r.PathValue("pointCode")
	p, err := h.points.Get(r.Context(), deviceNo, pointCode)
	if err != nil {
		if errors.Is(err, point.ErrNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "point not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL", "internal error")
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (h *Handlers) UpdatePoint(w http.ResponseWriter, r *http.Request) {
	deviceNo := r.PathValue("deviceNo")
	pointCode := r.PathValue("pointCode")
	var in model.PointInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION", "invalid json body")
		return
	}
	in.DeviceNo = deviceNo
	in.PointCode = pointCode
	p, err := h.points.Update(r.Context(), deviceNo, pointCode, in)
	if err != nil {
		if errors.Is(err, point.ErrNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "point not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL", "internal error")
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (h *Handlers) DeletePoint(w http.ResponseWriter, r *http.Request) {
	deviceNo := r.PathValue("deviceNo")
	pointCode := r.PathValue("pointCode")
	if err := h.points.Delete(r.Context(), deviceNo, pointCode); err != nil {
		if errors.Is(err, point.ErrNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "point not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL", "internal error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- Routes ----

func (h *Handlers) CreateRoute(w http.ResponseWriter, r *http.Request) {
	var in model.RouteInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION", "invalid json body")
		return
	}
	if in.Name == "" || in.Topic == "" || in.MatchType == "" || in.MatchValue == "" {
		writeError(w, http.StatusBadRequest, "VALIDATION", "name, topic, match_type and match_value are required")
		return
	}
	rc, err := h.routes.Create(r.Context(), in)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL", "internal error")
		return
	}
	writeJSON(w, http.StatusCreated, rc)
}

func (h *Handlers) ListRoutes(w http.ResponseWriter, r *http.Request) {
	limit, offset := paging(r)
	page, err := h.routes.List(r.Context(), limit, offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL", "internal error")
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (h *Handlers) GetRoute(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION", "invalid id")
		return
	}
	rc, err := h.routes.Get(r.Context(), id)
	if err != nil {
		if errors.Is(err, route.ErrNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "route not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL", "internal error")
		return
	}
	writeJSON(w, http.StatusOK, rc)
}

func (h *Handlers) UpdateRoute(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION", "invalid id")
		return
	}
	var in model.RouteInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION", "invalid json body")
		return
	}
	rc, err := h.routes.Update(r.Context(), id, in)
	if err != nil {
		if errors.Is(err, route.ErrNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "route not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL", "internal error")
		return
	}
	writeJSON(w, http.StatusOK, rc)
}

func (h *Handlers) SetRouteStatus(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION", "invalid id")
		return
	}
	var body struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION", "invalid json body")
		return
	}
	if body.Status != "enabled" && body.Status != "disabled" {
		writeError(w, http.StatusBadRequest, "VALIDATION", "status must be enabled or disabled")
		return
	}
	rc, err := h.routes.SetStatus(r.Context(), id, body.Status)
	if err != nil {
		if errors.Is(err, route.ErrNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "route not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL", "internal error")
		return
	}
	writeJSON(w, http.StatusOK, rc)
}

func (h *Handlers) DeleteRoute(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION", "invalid id")
		return
	}
	if err := h.routes.Delete(r.Context(), id); err != nil {
		if errors.Is(err, route.ErrNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "route not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL", "internal error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- Records / Drops / History ----

func (h *Handlers) ListRecords(w http.ResponseWriter, r *http.Request) {
	limit, offset := paging(r)
	q := record.Query{
		DeviceNo:  r.URL.Query().Get("device_no"),
		PointCode: r.URL.Query().Get("point_code"),
		Limit:     limit,
		Offset:    offset,
	}
	if s := r.URL.Query().Get("start"); s != "" {
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			q.Start = &t
		}
	}
	if e := r.URL.Query().Get("end"); e != "" {
		if t, err := time.Parse(time.RFC3339, e); err == nil {
			q.End = &t
		}
	}
	page, err := h.records.List(r.Context(), q)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL", "internal error")
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (h *Handlers) ListDrops(w http.ResponseWriter, r *http.Request) {
	limit, offset := paging(r)
	q := droplog.Query{Reason: r.URL.Query().Get("reason"), Limit: limit, Offset: offset}
	page, err := h.drops.List(r.Context(), q)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL", "internal error")
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (h *Handlers) ListHistory(w http.ResponseWriter, r *http.Request) {
	limit, offset := paging(r)
	q := history.Query{
		EntityType: r.URL.Query().Get("entity_type"),
		EntityKey:  r.URL.Query().Get("entity_key"),
		Limit:      limit,
		Offset:     offset,
	}
	page, err := h.history.List(r.Context(), q)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL", "internal error")
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func paging(r *http.Request) (int, int) {
	limit := 20
	offset := 0
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 1000 {
			limit = n
		}
	}
	if v := r.URL.Query().Get("offset"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			offset = n
		}
	}
	return limit, offset
}
