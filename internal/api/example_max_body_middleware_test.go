package api_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/sorotrail/sorobeacon/internal/api"
)

// ExampleMaxBodyMiddleware wraps a write endpoint with an 8-byte body limit.
// A POST whose declared body is larger is rejected with 413 and the standard
// error envelope before the wrapped handler runs.
func ExampleMaxBodyMiddleware() {
	handler := api.MaxBodyMiddleware(8)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodPost, "/monitors", strings.NewReader(`{"name":"too-large"}`))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	var body struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}
	_ = json.NewDecoder(rec.Body).Decode(&body)

	fmt.Println("status:", rec.Code)
	fmt.Println("error:", body.Error)
	fmt.Println("code:", body.Code)
	// Output:
	// status: 413
	// error: request body too large
	// code: PAYLOAD_TOO_LARGE
}
