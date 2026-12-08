package city

import (
	"errors"
	"math/rand/v2"
	"testing"
)

// A square: a fast long way round (0-1-2-3) and a slow direct road 0-3. Road 3->4 is one-way.
const square = `{"nodes":[[13.0,80.0],[13.001,80.0],[13.001,80.001],[13.0,80.001],[13.0,80.002]],
"edges":[[0,1,60],[1,0,60],[1,2,60],[2,1,60],[2,3,60],[3,2,60],[0,3,10],[3,0,10],[3,4,30]]}`

func testMap(t *testing.T) *Map {
	t.Helper()
	m, err := Parse([]byte(square))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestRoutePrefersFastestNotShortest(t *testing.T) {
	m := testMap(t)
	route, err := m.Route(m.Node(0), m.Node(3))
	if err != nil {
		t.Fatal(err)
	}
	if len(route.Path) != 4 {
		t.Fatalf("expected the fast way round, got %v", route.Path)
	}
}

func TestRouteRespectsOneWay(t *testing.T) {
	m := testMap(t)
	if _, err := m.Route(m.Node(4), m.Node(0)); !errors.Is(err, ErrNoRoute) {
		t.Fatalf("got %v, want ErrNoRoute", err)
	}
}

func TestRouteRejectsPointsOffTheMap(t *testing.T) {
	m := testMap(t)
	if _, err := m.Route(Point{0, 0}, m.Node(0)); !errors.Is(err, ErrOffMap) {
		t.Fatalf("got %v, want ErrOffMap", err)
	}
}

func TestRouteToSamePoint(t *testing.T) {
	m := testMap(t)
	route, err := m.Route(m.Node(1), m.Node(1))
	if err != nil || route.DistanceMeters != 0 || len(route.Path) != 1 {
		t.Fatalf("got %+v, %v", route, err)
	}
}

func TestRealMapIsFullyConnected(t *testing.T) {
	m, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if m.Nodes() < 100 || len(m.Places) == 0 {
		t.Fatalf("map looks empty: %d nodes, %d places", m.Nodes(), len(m.Places))
	}
	road := map[[2]Point]bool{}
	for _, s := range m.Segments() {
		road[s], road[[2]Point{s[1], s[0]}] = true, true
	}
	random := rand.New(rand.NewPCG(1, 2))
	for range 100 {
		a, b := m.Node(random.IntN(m.Nodes())), m.Node(random.IntN(m.Nodes()))
		route, err := m.Route(a, b)
		if err != nil {
			t.Fatalf("no route %v -> %v: %v", a, b, err)
		}
		if route.DistanceMeters < Metres(a, b)-1 {
			t.Fatalf("route shorter than a straight line: %v -> %v", a, b)
		}
		for i := 1; i < len(route.Path); i++ {
			if !road[[2]Point{route.Path[i-1], route.Path[i]}] {
				t.Fatalf("route leaves the road between %v and %v", route.Path[i-1], route.Path[i])
			}
		}
	}
}
