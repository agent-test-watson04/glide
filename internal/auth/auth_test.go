package auth

import (
	"strings"
	"testing"
	"time"
)

func TestSignAndVerify(t *testing.T) {
	signer, err := NewSigner(strings.Repeat("a", 32))
	if err != nil {
		t.Fatal(err)
	}
	other, _ := NewSigner(strings.Repeat("b", 32))
	now := time.Now()
	token, err := signer.Sign(Session{UserID: "u1", Role: Rider, Expires: now.Add(time.Hour).Unix()})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := signer.Verify(token, now); err != nil || got.UserID != "u1" || got.Role != Rider {
		t.Fatalf("got %+v, %v", got, err)
	}
	forged, _ := other.Sign(Session{UserID: "u1", Role: Driver, Expires: now.Add(time.Hour).Unix()})
	payload, _, _ := strings.Cut(forged, ".")
	_, signature, _ := strings.Cut(token, ".")
	for name, bad := range map[string]string{
		"other secret": forged, "swapped payload": payload + "." + signature, "garbage": "abc", "empty": "",
	} {
		if _, err := signer.Verify(bad, now); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if _, err := signer.Verify(token, now.Add(2*time.Hour)); err == nil {
		t.Error("expired token accepted")
	}
	if _, err := NewSigner("short"); err == nil {
		t.Error("short secret accepted")
	}
}
