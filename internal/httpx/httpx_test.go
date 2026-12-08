package httpx

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealth(t *testing.T) {
	for want, err := range map[int]error{http.StatusOK: nil, http.StatusServiceUnavailable: errors.New("down")} {
		recorder := httptest.NewRecorder()
		Health(func(context.Context) error { return err })(recorder, httptest.NewRequest(http.MethodGet, "/health", nil))
		if recorder.Code != want {
			t.Fatalf("got %d, want %d", recorder.Code, want)
		}
	}
}
