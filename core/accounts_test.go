package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"glide/internal/auth"
)

// testDB needs PostgreSQL; scripts/test.sh provides TEST_DATABASE_URL.
func testDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set; run scripts/test.sh")
	}
	db, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	return db
}

func testServer(t *testing.T) *httptest.Server {
	t.Helper()
	db := testDB(t)
	signer, _ := auth.NewSigner(strings.Repeat("t", 32))
	handler, err := newHandler(context.Background(), db, signer, dispatchAPI{fakeRoute, fakeSurge, fakeAt}, testToken, nil)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server
}

type client struct {
	t    *testing.T
	base string
	http *http.Client
}

func newClient(t *testing.T, server *httptest.Server) client {
	jar, _ := cookiejar.New(nil)
	return client{t, server.URL, &http.Client{Jar: jar}}
}

func (c client) call(method, path string, body any) (int, map[string]any) {
	data, _ := json.Marshal(body)
	request, _ := http.NewRequest(method, c.base+path, bytes.NewReader(data))
	request.Header.Set("Content-Type", "application/json")
	response, err := c.http.Do(request)
	if err != nil {
		c.t.Error(err)
		return 0, nil
	}
	defer response.Body.Close()
	var result map[string]any
	_ = json.NewDecoder(response.Body).Decode(&result)
	return response.StatusCode, result
}

func unique() string { return fmt.Sprintf("%d", rand.Uint32()) }

func rider(email string) map[string]any {
	return map[string]any{"email": email, "password": "a-long-password", "name": "Asha", "role": "rider"}
}

func TestRegisterLoginAndIsolation(t *testing.T) {
	server := testServer(t)
	a, b := newClient(t, server), newClient(t, server)
	emailA, emailB := "a"+unique()+"@example.test", "b"+unique()+"@example.test"

	if status, _ := a.call("GET", "/me", nil); status != 401 {
		t.Fatalf("signed out /me: %d", status)
	}
	status, created := a.call("POST", "/auth/register", rider("  "+strings.ToUpper(emailA)+" "))
	if status != 201 || created["email"] != emailA {
		t.Fatalf("register: %d %v", status, created)
	}
	if created["password"] != nil || created["password_hash"] != nil {
		t.Fatal("password leaked")
	}
	driver := rider(emailB)
	driver["role"], driver["vehicle"] = "driver", map[string]any{"model": "Swift", "plate": "tn " + unique()[:4]}
	if status, body := b.call("POST", "/auth/register", driver); status != 201 {
		t.Fatalf("register driver: %d %v", status, body)
	}
	if _, me := a.call("GET", "/me", nil); me["email"] != emailA {
		t.Fatalf("a sees %v", me)
	}
	if _, me := b.call("GET", "/me", nil); me["email"] != emailB || me["vehicle"] == nil {
		t.Fatalf("b sees %v", me)
	}
	if status, _ := a.call("POST", "/auth/logout", nil); status != 204 {
		t.Fatalf("logout: %d", status)
	}
	if status, _ := a.call("GET", "/me", nil); status != 401 {
		t.Fatalf("after logout: %d", status)
	}
	if status, _ := a.call("POST", "/auth/login", map[string]any{"email": strings.ToUpper(emailA), "password": "a-long-password"}); status != 200 {
		t.Fatalf("login: %d", status)
	}
}

func TestSameEmailAtOnceCreatesOneAccount(t *testing.T) {
	server := testServer(t)
	body := rider("race" + unique() + "@example.test")
	statuses := make([]int, 8)
	var group sync.WaitGroup
	for i := range statuses {
		group.Add(1)
		go func() {
			defer group.Done()
			statuses[i], _ = newClient(t, server).call("POST", "/auth/register", body)
		}()
	}
	group.Wait()
	count := map[int]int{}
	for _, s := range statuses {
		count[s]++
	}
	if count[201] != 1 || count[409] != 7 {
		t.Fatalf("want one 201 and seven 409, got %v", count)
	}
}

func TestPasswordGuessingIsBlocked(t *testing.T) {
	server := testServer(t)
	c := newClient(t, server)
	email := "guess" + unique() + "@example.test"
	c.call("POST", "/auth/register", rider(email))
	wrong := map[string]any{"email": email, "password": "wrong-password"}
	for i := range 5 {
		if status, _ := c.call("POST", "/auth/login", wrong); status != 401 {
			t.Fatalf("attempt %d: %d", i, status)
		}
	}
	if status, _ := c.call("POST", "/auth/login", wrong); status != 429 {
		t.Fatalf("sixth attempt: %d", status)
	}
}

func TestRejectsBadInput(t *testing.T) {
	server := testServer(t)
	c := newClient(t, server)
	for field, value := range map[string]any{"email": "nope", "password": "short", "name": " ", "role": "admin"} {
		body := rider("bad" + unique() + "@example.test")
		body[field] = value
		if status, result := c.call("POST", "/auth/register", body); status != 400 {
			t.Errorf("bad %s: %d %v", field, status, result)
		}
	}
	response, err := http.Post(server.URL+"/auth/login", "text/plain", strings.NewReader(`{}`))
	if err != nil || response.StatusCode != 415 {
		t.Fatalf("form-style post: %v %v", response.StatusCode, err)
	}
}
