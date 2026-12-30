// SPDX-License-Identifier: Apache-2.0

// Command bench measures a verified driver on Linux. See driver/PROTOCOL.md.
package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glebvmx/rattler-switch/harness"
)

type scenario struct {
	ingress uint16
	ports   []uint16
}

var scenarios = map[string]scenario{
	"unicast":  {1, []uint16{2}},
	"flood":    {1, []uint16{2, 3}},
	"acl":      {3, []uint16{2}},
	"learning": {4, nil},
}

func packet(size, src, dst, step int) []byte {
	frame := make([]byte, size)
	frame[0], frame[6] = 2, 2
	// IDs 1..65535 remain distinct even at a step of 257.
	binary.BigEndian.PutUint32(frame[2:], uint32(dst*step))
	binary.BigEndian.PutUint32(frame[8:], uint32(src*step))
	copy(frame[12:], []byte{0x81, 0, 0, 20, 8, 0})
	ip := frame[18:]
	ip[0], ip[8], ip[9] = 0x45, 64, 17
	binary.BigEndian.PutUint16(ip[2:], uint16(len(ip)))
	copy(ip[12:], []byte{192, 0, 2, 1, 198, 51, 100, 1})
	var sum uint32
	for i := 0; i < 20; i += 2 {
		sum += uint32(binary.BigEndian.Uint16(ip[i:]))
	}
	for sum > 65535 {
		sum = (sum >> 16) + (sum & 65535)
	}
	binary.BigEndian.PutUint16(ip[10:], ^uint16(sum))
	udp := ip[20:]
	binary.BigEndian.PutUint16(udp, 1234)
	binary.BigEndian.PutUint16(udp[2:], 53)
	binary.BigEndian.PutUint16(udp[4:], uint16(len(udp)))
	for i := 8; i < len(udp); i++ {
		udp[i] = byte(i)
	}
	return frame
}

func require(r harness.Response, err error) error {
	if err != nil {
		return err
	}
	if !r.Accepted {
		return fmt.Errorf("driver rejected benchmark event")
	}
	return nil
}

func checkTable(c *harness.Client, size, step int) error {
	r, err := c.Snapshot()
	if err := require(r, err); err != nil {
		return err
	}
	if len(r.FDB) != size {
		return fmt.Errorf("FDB has %d entries, expected %d", len(r.FDB), size)
	}
	for _, e := range r.FDB {
		if e.VID == 20 && e.MAC == 0x020000000000+uint64(size*step) && e.Port == 2 {
			return nil
		}
	}
	return fmt.Errorf("destination missing from learned table")
}

func prepare(c *harness.Client, size, step int) error {
	cfg := harness.Config{Capacity: uint32(size), TTL: 300}
	var links []harness.Link
	for id := uint16(1); id <= 4; id++ {
		port := harness.Port{ID: id, Admin: true, VLAN: harness.VLAN{Trunk: true, Allowed: []uint16{20}}}
		if id == 3 {
			port.Ingress = harness.Policy{
				Rules: []harness.Rule{{VID: harness.U16(20), EtherType: harness.U16(2048), Action: harness.IPv4}},
				IPv4: []harness.IPRule{{
					Src: 0xc0000200, SrcPrefix: 24, Dst: 0xc6336401, DstPrefix: 32, Protocol: 17,
					SportHi: 65535, DportLo: 53, DportHi: 53, Permit: true,
				}},
			}
		}
		cfg.Ports = append(cfg.Ports, port)
		links = append(links, harness.Link{ID: id, Mode: harness.Learn})
	}
	if err := require(c.ApplyConfig(0, cfg)); err != nil {
		return err
	}
	if err := require(c.UpdateSTP(1, 1, links)); err != nil {
		return err
	}
	for src := 1; src <= size; src++ {
		if err := require(c.Receive(2, packet(64, src, size+1, step))); err != nil {
			return err
		}
	}
	for i := 0; i < 3; i++ {
		links[i].Mode = harness.Forward
	}
	if err := require(c.UpdateSTP(1, 2, links)); err != nil {
		return err
	}
	return checkTable(c, size, step)
}

func checkReply(r harness.Response, ports []uint16, frame []byte) error {
	if !r.Accepted || len(r.Outputs) != len(ports) {
		return fmt.Errorf("accepted=%v, got %d outputs, expected %d", r.Accepted, len(r.Outputs), len(ports))
	}
	for i, p := range ports {
		if r.Outputs[i].Port != p || !bytes.Equal(r.Outputs[i].Bytes, frame) {
			return fmt.Errorf("incorrect port or bytes at output %d", i)
		}
	}
	return nil
}

func checksum(count int, ports []uint16, frame []byte) uint64 {
	var sum uint64
	for range count {
		for _, p := range ports {
			sum = (sum*31+uint64(p))*31 + uint64(len(frame))
			for _, x := range frame {
				sum = sum*31 + uint64(x)
			}
		}
	}
	return sum
}

func memory(pid int) (uint64, uint64, error) {
	buf, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return 0, 0, err
	}
	metrics := make(map[string]uint64)
	for _, line := range strings.Split(string(buf), "\n") {
		f := strings.Fields(line)
		if len(f) != 3 || (f[0] != "VmRSS:" && f[0] != "VmHWM:") || f[2] != "kB" {
			continue
		}
		n, err := strconv.ParseUint(f[1], 10, 64)
		if err != nil {
			return 0, 0, err
		}
		metrics[f[0]] = n
	}
	if len(metrics) != 2 {
		return 0, 0, fmt.Errorf("missing process RSS or high-water mark")
	}
	return metrics["VmRSS:"], metrics["VmHWM:"], nil
}

func measure(c *harness.Client, fdb, size, count, samples, step int, mode string) error {
	job := scenarios[mode]
	dst := fdb
	if mode == "flood" {
		dst++
	}
	frame := packet(size, 1, dst, step)
	r, err := c.Receive(job.ingress, frame)
	if err != nil {
		return err
	}
	if err := checkReply(r, job.ports, frame); err != nil {
		return err
	}
	start := time.Now()
	batch, err := c.Replay(job.ingress, frame, uint32(count))
	elapsed := time.Since(start)
	if err := require(batch, err); err != nil {
		return err
	}
	if batch.Frames != uint64(count*len(job.ports)) || batch.Checksum != checksum(count, job.ports, frame) {
		return fmt.Errorf("unexpected batch count or checksum")
	}
	times := make([]int64, samples)
	for i := range times {
		start = time.Now()
		r, err = c.Receive(job.ingress, frame)
		times[i] = time.Since(start).Nanoseconds()
		if err != nil {
			return err
		}
		if err := checkReply(r, job.ports, frame); err != nil {
			return err
		}
	}
	slices.Sort(times)
	q := func(p int) int64 { return times[(p*samples-1)/100] }
	rss, hwm, err := memory(c.PID())
	if err != nil {
		return err
	}
	_, err = fmt.Printf("%d,%d,%s,%d,%d,%.2f,%d,%d,%d,%d,%d,%d,%d,%d\n",
		fdb, size, mode, count, elapsed.Nanoseconds(), float64(count)/elapsed.Seconds(),
		batch.Frames, batch.Checksum, samples, q(50), q(95), q(99), rss, hwm)
	return err
}

func run(driver string, fdb, count, samples, step int, sizes []int, modes []string) (err error) {
	c, err := harness.Start(driver)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := c.Close(); err == nil {
			err = closeErr
		}
	}()
	if err := prepare(c, fdb, step); err != nil {
		return err
	}
	for _, size := range sizes {
		for _, mode := range modes {
			if err := measure(c, fdb, size, count, samples, step, mode); err != nil {
				return fmt.Errorf("%d bytes, %s: %w", size, mode, err)
			}
		}
	}
	return checkTable(c, fdb, step)
}

func numbers(raw string, lo, hi int) ([]int, error) {
	var result []int
	for _, s := range strings.Split(raw, ",") {
		n, err := strconv.Atoi(s)
		if err != nil || n < lo || n > hi {
			return nil, fmt.Errorf("expected integers from %d to %d, got %q", lo, hi, raw)
		}
		result = append(result, n)
	}
	return result, nil
}

func benchmark() error {
	driver := flag.String("driver", os.Getenv("RATTLER_DRIVER"), "verified executable")
	fdb := flag.String("fdb", "64,1024,16384", "learned entry counts")
	wire := flag.String("sizes", "64,512,1518", "tagged frame lengths without FCS")
	names := flag.String("modes", "unicast,flood,acl,learning", "comma-separated scenarios")
	count := flag.Int("count", 1000, "events per timed replay")
	samples := flag.Int("samples", 100, "individual receive latency samples per row")
	collisions := flag.Bool("collisions", false, "space MACs 257 apart to force a single chain")
	flag.Parse()
	if *driver == "" || flag.NArg() != 0 || *count < 1 || *count > 1000000 || *samples < 1 || *samples > 1000000 {
		return fmt.Errorf("supply -driver or RATTLER_DRIVER, count and samples must be 1..1000000")
	}
	tables, err := numbers(*fdb, 2, 65534)
	if err != nil {
		return err
	}
	sizes, err := numbers(*wire, 46, 1518)
	if err != nil {
		return err
	}
	modes := strings.Split(*names, ",")
	for _, mode := range modes {
		if _, ok := scenarios[mode]; !ok {
			return fmt.Errorf("unknown scenario %q", mode)
		}
	}
	step := 1
	if *collisions {
		step = 257
	}
	fmt.Println("fdb,wire_bytes,mode,count,elapsed_ns,input_pps,outputs,checksum,samples,p50_ns,p95_ns,p99_ns,rss_kib,hwm_kib")
	for _, n := range tables {
		if err := run(*driver, n, *count, *samples, step, sizes, modes); err != nil {
			return fmt.Errorf("FDB size %d: %w", n, err)
		}
	}
	return nil
}

func main() {
	if err := benchmark(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
