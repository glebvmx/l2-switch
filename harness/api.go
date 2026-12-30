// SPDX-License-Identifier: Apache-2.0

// Package harness drives one persistent Rattler bridge over stdin and stdout.
// The caller supplies a single ordered event stream and owns all input slices.
package harness

const (
	Deny uint8 = iota
	Permit
	IPv4
)

const (
	Discard uint8 = iota
	Learn
	Forward
)

// U16 makes an explicit match or PVID, including a present zero.
func U16(n uint16) *uint16 { return &n }

type Rule struct {
	Src, Dst       *[6]byte
	VID, EtherType *uint16
	Action         uint8
}

type IPRule struct {
	Src, Dst                           uint32
	SrcPrefix, DstPrefix, Protocol     uint8
	SportLo, SportHi, DportLo, DportHi uint16
	Permit                             bool
}

// A nil slice means absent. A non-nil empty slice is an attached deny-all list.
type Policy struct {
	Rules []Rule
	IPv4  []IPRule
}

type VLAN struct {
	Trunk   bool
	PVID    *uint16
	Allowed []uint16
}

type Port struct {
	ID                       uint16
	Admin, Isolated, Hairpin bool
	VLAN                     VLAN
	Ingress, Egress          Policy
}

type Config struct {
	Ports    []Port
	Capacity uint32
	TTL      uint64
}

type Link struct {
	ID      uint16
	Mode    uint8
	Blocked bool
}

type Output struct {
	Port  uint16
	Bytes []byte
}

type Entry struct {
	VID  uint16
	MAC  uint64
	Port uint16
	Seen uint64
}

type Response struct {
	Accepted                  bool
	Generation, Sequence, Now uint64
	Outputs                   []Output
	FDB                       []Entry // Snapshot only
	Frames, Checksum          uint64  // Replay only
}

const (
	reset byte = iota
	applyConfig
	advanceTime
	updateSTP
	receive
	snapshot
	replay
	flushPort
)

// Reset starts a new independent trace in the same process.
func (c *Client) Reset() (Response, error) { return c.call(reset, nil) }

func (c *Client) ApplyConfig(expected uint64, cfg Config) (Response, error) {
	var e encoder
	e.wide(expected)
	e.word(cfg.Capacity)
	e.wide(cfg.TTL)
	if e.count(len(cfg.Ports), maxPorts) {
		for _, p := range cfg.Ports {
			e.port(p)
		}
	}
	return c.call(applyConfig, &e)
}

func (c *Client) AdvanceTime(tick uint64) (Response, error) {
	var e encoder
	e.wide(tick)
	return c.call(advanceTime, &e)
}

func (c *Client) UpdateSTP(generation, sequence uint64, links []Link) (Response, error) {
	var e encoder
	e.wide(generation)
	e.wide(sequence)
	if e.count(len(links), maxPorts) {
		for _, link := range links {
			e.short(link.ID)
			e.octet(link.Mode)
			e.flag(link.Blocked)
		}
	}
	return c.call(updateSTP, &e)
}

// FlushPort removes dynamic entries learned on port in all VLANs. It shares
// the generation and strictly increasing sequence with UpdateSTP.
func (c *Client) FlushPort(generation, sequence uint64, port uint16) (Response, error) {
	var e encoder
	e.wide(generation)
	e.wide(sequence)
	e.short(port)
	return c.call(flushPort, &e)
}

func (c *Client) Receive(port uint16, frame []byte) (Response, error) {
	var e encoder
	e.frame(port, frame)
	return c.call(receive, &e)
}

func (c *Client) Snapshot() (Response, error) { return c.call(snapshot, nil) }

// Replay applies count receive events to the same evolving state, with no
// intervening ticks. It returns the total output count and a rolling checksum.
func (c *Client) Replay(port uint16, frame []byte, count uint32) (Response, error) {
	if count == 0 || count > maxReplay {
		return Response{}, errLimit
	}
	var e encoder
	e.word(count)
	e.frame(port, frame)
	return c.call(replay, &e)
}
