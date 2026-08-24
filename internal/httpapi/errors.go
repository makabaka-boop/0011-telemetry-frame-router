package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"telemetry-frame-router/internal/frame"
	"telemetry-frame-router/internal/ingest"
)

type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Details any    `json:"details,omitempty"`
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeErrorDetail(w, status, code, message, nil)
}

func writeErrorDetail(w http.ResponseWriter, status int, code, message string, details any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(errorBody{Error: errorDetail{Code: code, Message: message, Details: details}})
}

func writeIngestError(w http.ResponseWriter, err error) {
	status, code, message := classifyIngestError(err)
	writeError(w, status, code, message)
}

func classifyIngestError(err error) (status int, code, message string) {
	var ie *ingest.Error
	if !errors.As(err, &ie) {
		return http.StatusInternalServerError, "INTERNAL", "internal error"
	}

	switch {
	case errors.Is(err, frame.ErrCRC):
		return http.StatusUnprocessableEntity, "FRAME_CRC_FAIL", "crc16 mismatch"
	case errors.Is(err, frame.ErrBadDeviceNo):
		return http.StatusBadRequest, "INVALID_FRAME", "invalid device number format"
	case errors.Is(err, frame.ErrBadHeader),
		errors.Is(err, frame.ErrBadLength),
		errors.Is(err, frame.ErrTooShort):
		return http.StatusBadRequest, "INVALID_FRAME", "invalid frame"
	}

	switch ie.Kind {
	case ingest.KindUnregistered, ingest.KindDisabled:
		return http.StatusNotFound, ie.Code, ie.Message
	case ingest.KindInternal:
		return http.StatusInternalServerError, "INTERNAL", "internal error"
	default:
		return http.StatusBadRequest, "INVALID_FRAME", "invalid frame"
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
