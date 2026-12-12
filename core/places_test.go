package main

import (
	"fmt"
	"testing"
)

func savedPlaceBody(label, address string, lat, lng float64) map[string]any {
	return map[string]any{"label": label, "address": address, "lat": lat, "lng": lng}
}

func createSavedPlace(t *testing.T, c client, body map[string]any) map[string]any {
	t.Helper()
	status, place := c.call("POST", "/saved-places", body)
	if status != 201 {
		t.Fatalf("create saved place: %d %v", status, place)
	}
	return place
}

func TestSavedPlaceCRUDAndRiderIsolation(t *testing.T) {
	server := testServer(t)
	rider, _ := signUp(t, server, "rider")
	other, _ := signUp(t, server, "rider")

	created := createSavedPlace(t, rider, savedPlaceBody("Home", "1 Main Street", 13.04, 80.23))
	if created["label"] != "Home" || created["address"] != "1 Main Street" || created["lat"] != float64(13.04) || created["lng"] != float64(80.23) {
		t.Fatalf("created place: %v", created)
	}
	id := created["id"].(string)
	if status, body := rider.call("GET", "/saved-places", nil); status != 200 || len(body["places"].([]any)) != 1 {
		t.Fatalf("list: %d %v", status, body)
	}
	if status, body := other.call("GET", "/saved-places", nil); status != 200 || len(body["places"].([]any)) != 0 {
		t.Fatalf("other rider list: %d %v", status, body)
	}

	updatedBody := savedPlaceBody("Work", "2 New Street", 13.05, 80.24)
	if status, updated := rider.call("PATCH", "/saved-places/"+id, updatedBody); status != 200 || updated["label"] != "Work" || updated["address"] != "2 New Street" {
		t.Fatalf("update: %d %v", status, updated)
	}
	if status, body := other.call("PATCH", "/saved-places/"+id, updatedBody); status != 404 || body["error"] != "saved_place_not_found" {
		t.Fatalf("other rider update: %d %v", status, body)
	}
	if status, body := other.call("DELETE", "/saved-places/"+id, nil); status != 404 || body["error"] != "saved_place_not_found" {
		t.Fatalf("other rider delete: %d %v", status, body)
	}
	if status, _ := rider.call("DELETE", "/saved-places/"+id, nil); status != 204 {
		t.Fatalf("delete: %d", status)
	}
	if status, body := rider.call("PATCH", "/saved-places/"+id, updatedBody); status != 404 || body["error"] != "saved_place_not_found" {
		t.Fatalf("update deleted place: %d %v", status, body)
	}
}

func TestSavedPlaceHomeUniquenessAndLimit(t *testing.T) {
	server := testServer(t)
	rider, _ := signUp(t, server, "rider")
	createSavedPlace(t, rider, savedPlaceBody("Home", "1 Main Street", 13.04, 80.23))
	if status, body := rider.call("POST", "/saved-places", savedPlaceBody(" home ", "2 New Street", 13.05, 80.24)); status != 409 || body["error"] != "home_already_exists" {
		t.Fatalf("second Home: %d %v", status, body)
	}

	for i := 0; i < maxSavedPlaces-1; i++ {
		label := fmt.Sprintf("Custom %d", i)
		createSavedPlace(t, rider, savedPlaceBody(label, label+" address", 13.04, 80.23))
	}
	if status, body := rider.call("POST", "/saved-places", savedPlaceBody("Eleventh", "11 Main Street", 13.06, 80.25)); status != 409 || body["error"] != "saved_places_limit" {
		t.Fatalf("11th place: %d %v", status, body)
	}
}

func TestSavedPlaceRejectsInvalidFields(t *testing.T) {
	server := testServer(t)
	rider, _ := signUp(t, server, "rider")
	for name, body := range map[string]map[string]any{
		"latitude below range":  savedPlaceBody("Home", "Somewhere", -90.01, 80),
		"latitude above range":  savedPlaceBody("Home", "Somewhere", 90.01, 80),
		"longitude below range": savedPlaceBody("Home", "Somewhere", 13, -180.01),
		"longitude above range": savedPlaceBody("Home", "Somewhere", 13, 180.01),
		"empty label":           savedPlaceBody("  ", "Somewhere", 13, 80),
		"long label":            savedPlaceBody("A label longer than thirty characters", "Somewhere", 13, 80),
	} {
		t.Run(name, func(t *testing.T) {
			if status, result := rider.call("POST", "/saved-places", body); status != 400 {
				t.Fatalf("invalid place accepted: %d %v", status, result)
			}
		})
	}
}
