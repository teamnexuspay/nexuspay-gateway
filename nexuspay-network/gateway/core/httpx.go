// SPDX-License-Identifier: Apache-2.0

package core

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
)

// MaxMessage is the largest ISO 20022 message accepted (bytes).
const MaxMessage = 1 << 20

// ErrorAPIResponse is the spec's error body (11.7): statusCode is always RJCT; no personal data.
type ErrorAPIResponse struct {
	StatusCode  string `json:"statusCode"`
	ReasonCode  string `json:"reasonCode"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// APIError writes an ErrorApiResponse.
func APIError(w http.ResponseWriter, status int, code, name, desc string) {
	JSON(w, status, ErrorAPIResponse{StatusCode: "RJCT", ReasonCode: code, Name: name, Description: desc})
}

// JSON writes v as JSON.
func JSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// ReadXML reads an ISO 20022 request body (application/xml, at most MaxMessage bytes).
func ReadXML(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if !strings.HasPrefix(ct, "application/xml") && !strings.HasPrefix(ct, "text/xml") {
		APIError(w, http.StatusUnsupportedMediaType, "TE001", "INVALID_REQUEST", "Content-Type must be application/xml")
		return nil, false
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxMessage))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			APIError(w, http.StatusRequestEntityTooLarge, "TE001", "INVALID_REQUEST", "message too large")
		} else {
			APIError(w, http.StatusBadRequest, "TE001", "INVALID_REQUEST", "cannot read body")
		}
		return nil, false
	}
	return b, true
}

// Accepted answers 202: "received for processing", never "payment succeeded" (spec 11.7).
func Accepted(w http.ResponseWriter, ref string) {
	JSON(w, http.StatusAccepted, map[string]string{"status": "ACCEPTED_FOR_PROCESSING", "reference": ref})
}

// LedgerError maps a chaincode error to an HTTP answer.
func LedgerError(w http.ResponseWriter, err error) {
	switch {
	case IsInvalid(err):
		APIError(w, http.StatusBadRequest, "TE001", "INVALID_REQUEST", trimErr(err))
	case IsForbidden(err):
		APIError(w, http.StatusForbidden, "AE003", "FORBIDDEN", trimErr(err))
	case IsNotFound(err):
		APIError(w, http.StatusNotFound, "TE001", "NOT_FOUND", trimErr(err))
	default:
		APIError(w, http.StatusInternalServerError, "TE099", "INTERNAL_ERROR", "the ledger could not process the request")
	}
}

func trimErr(err error) string {
	s := err.Error()
	if i := strings.LastIndex(s, "desc = "); i >= 0 { // gRPC status text from the Fabric gateway
		s = s[i+7:]
	}
	if len(s) > 300 {
		s = s[:300]
	}
	return s
}
