#!/usr/bin/env python3
"""Turn an Overpass JSON response into the compact road graph dispatch embeds.

Usage: scripts/build_map.py raw.json dispatch/city/roads.json
Only the largest strongly connected part is kept, so every pickup can reach every destination.
"""
import json
import math
import sys

SPEED_KMH = {"motorway": 50, "trunk": 40, "primary": 32, "secondary": 28, "tertiary": 24,
             "unclassified": 18, "residential": 16, "living_street": 10}


def strongly_connected(size, out):
    """Return the largest strongly connected component (iterative Tarjan)."""
    index, low, on_stack, stack, best, counter = [None] * size, [0] * size, [False] * size, [], [], 0
    for root in range(size):
        if index[root] is not None:
            continue
        work = [(root, 0)]
        while work:
            node, position = work.pop()
            if position == 0:
                index[node] = low[node] = counter
                counter += 1
                stack.append(node)
                on_stack[node] = True
            for next_position in range(position, len(out[node])):
                target = out[node][next_position]
                if index[target] is None:
                    work += [(node, next_position + 1), (target, 0)]
                    break
                if on_stack[target]:
                    low[node] = min(low[node], index[target])
            else:
                if low[node] == index[node]:
                    component = []
                    while True:
                        member = stack.pop()
                        on_stack[member] = False
                        component.append(member)
                        if member == node:
                            break
                    best = max(best, component, key=len)
                if work:
                    parent = work[-1][0]
                    low[parent] = min(low[parent], low[node])
    return set(best)


def build(raw):
    elements = raw["elements"]
    points = {e["id"]: (e["lat"], e["lon"]) for e in elements if e["type"] == "node"}
    ids, nodes, edges = {}, [], []

    def node_index(osm_id):
        if osm_id not in ids:
            ids[osm_id] = len(nodes)
            nodes.append(points[osm_id])
        return ids[osm_id]

    for way in (e for e in elements if e["type"] == "way"):
        tags = way.get("tags", {})
        speed = SPEED_KMH.get(tags.get("highway", "").removesuffix("_link"))
        if speed is None or tags.get("access") in ("private", "no"):
            continue
        oneway = tags.get("oneway")
        forward = oneway != "-1"
        backward = oneway == "-1" or (oneway not in ("yes", "1", "true") and tags.get("junction") != "roundabout")
        refs = [r for r in way["nodes"] if r in points]
        for a, b in zip(refs, refs[1:]):
            if forward:
                edges.append((node_index(a), node_index(b), speed))
            if backward:
                edges.append((node_index(b), node_index(a), speed))

    out = [[] for _ in nodes]
    for a, b, _ in edges:
        out[a].append(b)
    keep = strongly_connected(len(nodes), out)
    renumber = {old: new for new, old in enumerate(sorted(keep))}

    def metres(a, b):
        return math.hypot((a[0] - b[0]) * 111_320, (a[1] - b[1]) * 111_320 * math.cos(math.radians(a[0])))

    kept_nodes = [nodes[i] for i in sorted(keep)]
    places, seen = [], set()
    for e in elements:
        name = e.get("tags", {}).get("name:en") or e.get("tags", {}).get("name")
        if e["type"] != "node" or not name or name in seen:
            continue
        here = (e["lat"], e["lon"])
        if min(metres(here, n) for n in kept_nodes) > 200:
            continue
        seen.add(name)
        tags = e["tags"]
        kind = tags.get("amenity") or tags.get("shop") or tags.get("railway") or tags.get("leisure")
        places.append({"name": name, "kind": kind, "lat": here[0], "lon": here[1]})

    return {
        "attribution": "Map data (c) OpenStreetMap contributors, ODbL 1.0",
        "nodes": [[round(lat, 6), round(lon, 6)] for lat, lon in kept_nodes],
        "edges": [[renumber[a], renumber[b], s] for a, b, s in edges if a in keep and b in keep],
        "places": sorted(places, key=lambda p: p["name"]),
    }


if __name__ == "__main__":
    with open(sys.argv[1], encoding="utf-8") as source:
        graph = build(json.load(source))
    with open(sys.argv[2], "w", encoding="utf-8") as target:
        json.dump(graph, target, ensure_ascii=False, separators=(",", ":"))
    print(f"{len(graph['nodes'])} nodes, {len(graph['edges'])} edges, {len(graph['places'])} places")
