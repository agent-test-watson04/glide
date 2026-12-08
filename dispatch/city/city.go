// Package city is the road map: it finds the fastest route between two points.
package city

import (
	"container/heap"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
)

//go:embed roads.json
var roads []byte

// MaxSnapMetres is how far a point may be from a road and still be served.
const MaxSnapMetres = 250

var (
	ErrOffMap  = errors.New("outside service area")
	ErrNoRoute = errors.New("no route")
)

// Point is a WGS84 coordinate.
type Point struct {
	Lat float64 `json:"lat"`
	Lon float64 `json:"lon"`
}

// Place is a named destination.
type Place struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	Point
}

// Route is the fastest way along the roads, ignoring traffic.
type Route struct {
	DistanceMeters  float64 `json:"distanceMeters"`
	DurationSeconds float64 `json:"durationSeconds"`
	Path            []Point `json:"path"`
}

type edge struct {
	to      int
	metres  float64
	seconds float64
}

// Map is an immutable road graph, safe for concurrent use.
type Map struct {
	Attribution string
	Places      []Place
	nodes       []Point
	out         [][]edge
	topSpeed    float64 // metres per second, keeps the A* estimate optimistic
}

// Load parses the embedded map.
func Load() (*Map, error) { return Parse(roads) }

// Parse reads the format written by scripts/build_map.py.
func Parse(data []byte) (*Map, error) {
	var file struct {
		Attribution string       `json:"attribution"`
		Nodes       [][2]float64 `json:"nodes"`
		Edges       [][3]float64 `json:"edges"`
		Places      []Place      `json:"places"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("parse map: %w", err)
	}
	if len(file.Nodes) == 0 {
		return nil, errors.New("parse map: no nodes")
	}
	m := &Map{Attribution: file.Attribution, Places: file.Places, out: make([][]edge, len(file.Nodes))}
	for _, n := range file.Nodes {
		m.nodes = append(m.nodes, Point{n[0], n[1]})
	}
	for _, e := range file.Edges {
		from, to, speed := int(e[0]), int(e[1]), e[2]/3.6
		if from < 0 || to < 0 || from >= len(m.nodes) || to >= len(m.nodes) || speed <= 0 {
			return nil, fmt.Errorf("parse map: bad edge %v", e)
		}
		length := Metres(m.nodes[from], m.nodes[to])
		m.out[from] = append(m.out[from], edge{to, length, length / speed})
		m.topSpeed = math.Max(m.topSpeed, speed)
	}
	return m, nil
}

// Metres is the straight-line distance, accurate enough within one city.
func Metres(a, b Point) float64 {
	const perDegree = 111_320
	x := (a.Lon - b.Lon) * perDegree * math.Cos((a.Lat+b.Lat)/2*math.Pi/180)
	y := (a.Lat - b.Lat) * perDegree
	return math.Hypot(x, y)
}

// Nodes returns the number of road points.
func (m *Map) Nodes() int { return len(m.nodes) }

// Node returns the road point with index i.
func (m *Map) Node(i int) Point { return m.nodes[i] }

// Segments returns every road segment once, for drawing.
func (m *Map) Segments() [][2]Point {
	seen := map[[2]int]bool{}
	var segments [][2]Point
	for from, edges := range m.out {
		for _, e := range edges {
			key := [2]int{min(from, e.to), max(from, e.to)}
			if !seen[key] {
				seen[key] = true
				segments = append(segments, [2]Point{m.nodes[from], m.nodes[e.to]})
			}
		}
	}
	return segments
}

func (m *Map) nearest(p Point) (int, error) {
	best, distance := -1, math.Inf(1)
	for i, node := range m.nodes {
		if d := Metres(p, node); d < distance {
			best, distance = i, d
		}
	}
	if distance > MaxSnapMetres {
		return 0, ErrOffMap
	}
	return best, nil
}

// Route runs A* on travel time between the road points nearest to from and to.
func (m *Map) Route(from, to Point) (Route, error) {
	start, err := m.nearest(from)
	if err != nil {
		return Route{}, err
	}
	goal, err := m.nearest(to)
	if err != nil {
		return Route{}, err
	}
	estimate := func(n int) float64 {
		if m.topSpeed == 0 {
			return 0
		}
		return Metres(m.nodes[n], m.nodes[goal]) / m.topSpeed
	}
	cost := map[int]float64{start: 0}
	length := map[int]float64{start: 0}
	previous := map[int]int{}
	done := map[int]bool{}
	open := &queue{{start, estimate(start)}}
	for open.Len() > 0 {
		node := heap.Pop(open).(item).node
		if node == goal {
			path := []Point{m.nodes[goal]}
			for n := goal; n != start; n = previous[n] {
				path = append(path, m.nodes[previous[n]])
			}
			slices.Reverse(path)
			return Route{DistanceMeters: length[goal], DurationSeconds: cost[goal], Path: path}, nil
		}
		if done[node] {
			continue
		}
		done[node] = true
		for _, e := range m.out[node] {
			next := cost[node] + e.seconds
			if known, ok := cost[e.to]; !ok || next < known {
				cost[e.to], length[e.to], previous[e.to] = next, length[node]+e.metres, node
				heap.Push(open, item{e.to, next + estimate(e.to)})
			}
		}
	}
	return Route{}, ErrNoRoute
}

type item struct {
	node     int
	priority float64
}

type queue []item

func (q queue) Len() int           { return len(q) }
func (q queue) Less(i, j int) bool { return q[i].priority < q[j].priority }
func (q queue) Swap(i, j int)      { q[i], q[j] = q[j], q[i] }
func (q *queue) Push(x any)        { *q = append(*q, x.(item)) }
func (q *queue) Pop() any {
	old := *q
	last := old[len(old)-1]
	*q = old[:len(old)-1]
	return last
}
