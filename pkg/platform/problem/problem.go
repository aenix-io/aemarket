// Package problem writes the JSON answers the products share: RFC 7807
// problems for errors and plain JSON for results.
package problem

import (
	"encoding/json"
	"net/http"
)

// body is an RFC 7807 problem with the products' code and, for
// administrators, the technical details the detail leaves out.
type body struct {
	Type   string `json:"type"`
	Title  string `json:"title"`
	Status int    `json:"status"`
	Detail string `json:"detail"`
	Code   string `json:"code"`
	Debug  string `json:"debug,omitempty"`
}

// Write answers an RFC 7807 problem: {"type":"about:blank","title":...,
// "status":...,"detail":...,"code":...}. The detail is written as given.
func Write(w http.ResponseWriter, status int, code, detail string) {
	WriteDebug(w, status, code, detail, "")
}

// WriteDebug is Write with technical details for administrators (the Go
// error, the setting to set) besides the sentence for people.
func WriteDebug(w http.ResponseWriter, status int, code, detail, debug string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body{Type: "about:blank", Title: http.StatusText(status), Status: status,
		Detail: detail, Code: code, Debug: debug})
}

// JSON answers v as JSON with Cache-Control: no-store.
func JSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
