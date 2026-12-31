// SPDX-License-Identifier: Apache-2.0
// Produce a switch-specific reading list from a read-only network-specs tree.
package main

import (
	"crypto/sha256"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

type document struct{ ID, Title, Status string }
type edge struct{ From, Type, To string }
type correction struct {
	ID                int
	RFC, Status, Type string
}

// An explicit reference, a title match and a path through related RFCs
// have different meanings. Keep all three even when they overlap.
type topic struct {
	name, ids, pattern string
}

var topics = []topic{
	{"P0-framing", "894 948 1042 9542", `Ethernet|802\.1[QD]|802\.3|VLAN|spanning tree|bridged networks`},
	{"P1-multicast", "1112 2236 2710 3376 3810 4541 4604 9776 9777", `IGMP|\bMLDv?\d?\b|multicast listener|internet group management|snooping`},
	{"P1-access", "3580 4675", `802\.1X|EAPOL|port-based network access`},
	{"P2-ipv4", "791 792 6864", `\bIPv4\b|internet control message protocol|\bICMP\b`},
	{"P3-transit", "826 2464 4861 6085 8200 9673", `\bARP\b|address resolution protocol|\bIPv6\b|neighbor discovery`},
	{"P4-transport", "768 9293 9868", `\b(TCP|UDP)\b|transmission control protocol|user datagram protocol`},
	{"P5-measurement", "1242 2285 2544 2889 5180 6815 8239", `benchmarks?|benchmarking|LAN switching`},
	{"P6-management", "2863 3411 3635 4188 4363 6241 7950 8040 8343 9166", `MIB|managed objects|SNMP|NETCONF|RESTCONF|YANG|gNMI`},
	{"P7-routing", "", `routing|\b(BGP|OSPF|RIP|IS-IS)\b`},
	{"P7-overlay", "", `\b(EVPN|VXLAN|MPLS|TRILL|VPLS|VPN)\b|overlay|tunneling`},
}

type row struct {
	focus, titles, related, links, incoming, verified, other []string
	adjacent                                                 bool
}

func index(docs []document, edges []edge, errata []correction, groups []topic) map[string]*row {
	rows := make(map[string]*row, len(docs))
	for _, d := range docs {
		rows[d.ID] = &row{}
	}
	neighbors := make(map[string][]string)
	for _, e := range edges {
		r := rows[e.From]
		r.links = append(r.links, e.Type+"="+e.To)
		target := rows[e.To]
		target.incoming = append(target.incoming, e.Type+"="+e.From)
		neighbors[e.From] = append(neighbors[e.From], e.To)
		neighbors[e.To] = append(neighbors[e.To], e.From)
	}
	for _, e := range errata {
		r := rows[e.RFC]
		id := strconv.Itoa(e.ID) + "=" + e.Type
		if e.Status == "Verified" {
			r.verified = append(r.verified, id)
		} else {
			r.other = append(r.other, id+"="+e.Status)
		}
	}
	for _, t := range groups {
		re := regexp.MustCompile("(?i)" + t.pattern)
		for _, d := range docs {
			if re.MatchString(d.Title) {
				r := rows[d.ID]
				r.titles = append(r.titles, t.name)
			}
		}
		// Walk both directions from the explicit list only. An update may
		// concern a different feature, so it never confers direct scope.
		seen := make(map[string]bool)
		var queue []string
		for _, number := range strings.Fields(t.ids) {
			id := "rfc" + number
			r := rows[id]
			r.focus = append(r.focus, t.name)
			seen[id] = true
			queue = append(queue, id)
			for _, neighbor := range neighbors[id] {
				rows[neighbor].adjacent = true
			}
		}
		for len(queue) > 0 {
			id := queue[0]
			queue = queue[1:]
			for _, next := range neighbors[id] {
				if !seen[next] {
					seen[next] = true
					r := rows[next]
					r.related = append(r.related, t.name)
					queue = append(queue, next)
				}
			}
		}
	}
	return rows
}

func (r row) reason() string {
	switch {
	case len(r.focus) > 0:
		return "focus"
	case r.adjacent:
		return "adjacent"
	case len(r.related) > 0:
		return "linked"
	case len(r.titles) > 0:
		return "title"
	default:
		return "P7-unmapped"
	}
}

func read(path, digest string, target any) {
	b, err := os.ReadFile(filepath.Join(os.Args[1], path))
	if err != nil {
		log.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(b)) != digest {
		log.Fatalf("unexpected SHA-256 for %s", path)
	}
	if err := json.Unmarshal(b, target); err != nil {
		log.Fatal(err)
	}
}

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: go run ./ci/catalog PATH_TO_NETWORK_SPECS")
	}
	var docs []document
	var edges []edge
	var errata []correction
	read("catalog/documents.json", "1afd91aaa4d1b07945dae8e4c2e12c9e3a2e128977d6e80f078edc911ea64cc0", &docs)
	read("catalog/relationships.json", "10881dc170c23a710722ef096caddbc96385ee42f5f7bfbe1824051dfad76fe6", &edges)
	read("errata/index.json", "2dc50ab174bd7ec78ca498c25d418348d97dd7abfc65753a9357440508010778", &errata)
	rows := index(docs, edges, errata, topics)
	w := csv.NewWriter(os.Stdout)
	w.Comma = '\t'
	w.Write([]string{"id", "status", "reason", "focus", "title_matches", "related", "outgoing", "incoming", "verified", "other_errata"})
	for _, d := range docs {
		r := rows[d.ID]
		fields := []string{d.ID, d.Status, r.reason()}
		for _, list := range [][]string{r.focus, r.titles, r.related, r.links, r.incoming, r.verified, r.other} {
			fields = append(fields, strings.Join(list, ","))
		}
		w.Write(fields)
	}
	w.Flush()
	if err := w.Error(); err != nil {
		log.Fatal(err)
	}
}
