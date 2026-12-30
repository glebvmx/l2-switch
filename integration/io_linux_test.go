// SPDX-License-Identifier: Apache-2.0
//go:build linux && amd64

package integration

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/glebvmx/rattler-switch/harness"
)

func requireGuest(t *testing.T) {
	t.Helper()
	if os.Getenv("RATTLER_DRIVER") == "" {
		t.Skip("requires the isolated VM")
	}
	cmdline, err := os.ReadFile("/proc/cmdline")
	if err != nil || os.Getppid() != 1 || !strings.Contains(string(cmdline), "rdinit=/init") ||
		os.Getenv("RATTLER_DRIVER") != "/bin/rattler" {
		t.Fatal("expected the test VM initramfs")
	}
	if _, err := os.Stat("/vm.args"); err != nil {
		t.Fatal(err)
	}
	links, err := os.ReadDir("/sys/class/net")
	if err != nil || len(links) != 1 || links[0].Name() != "lo" {
		t.Fatal("expected only loopback in a fresh guest")
	}
	// Prevent automatic link-local traffic on the new interfaces.
	err = os.WriteFile("/proc/sys/net/ipv6/conf/default/disable_ipv6", []byte("1"), 0)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func run(t *testing.T, name string, args ...string) string {
	t.Helper()
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("%s %v: %v: %s", name, args, err, out)
	}
	return string(out)
}

type wire struct {
	fd, index int
}

type endpoint struct {
	tap            int
	backend, linux wire
}

const packetAuxdata = 8 // Linux PACKET_AUXDATA in <linux/if_packet.h>.

func openWire(t *testing.T, name string) wire {
	t.Helper()
	iface, err := net.InterfaceByName(name)
	if err != nil {
		t.Fatal(err)
	}
	const all = 0x0300 // htons(ETH_P_ALL) on amd64
	fd, err := syscall.Socket(syscall.AF_PACKET, syscall.SOCK_RAW|syscall.SOCK_NONBLOCK|syscall.SOCK_CLOEXEC, all)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { syscall.Close(fd) })
	const packetIgnoreOutgoing = 23
	for _, opt := range []int{packetAuxdata, packetIgnoreOutgoing} {
		if err := syscall.SetsockoptInt(fd, syscall.SOL_PACKET, opt, 1); err != nil {
			t.Fatal(err)
		}
	}
	if err := syscall.Bind(fd, &syscall.SockaddrLinklayer{Ifindex: iface.Index, Protocol: all}); err != nil {
		t.Fatal(err)
	}
	return wire{fd, iface.Index}
}

func (w wire) inject(t *testing.T, frame []byte) {
	t.Helper()
	proto := binary.LittleEndian.Uint16(frame[12:14])
	addr := &syscall.SockaddrLinklayer{Ifindex: w.index, Protocol: proto}
	if err := syscall.Sendto(w.fd, frame, 0, addr); err != nil {
		t.Fatal(err)
	}
}

func (w wire) next(t *testing.T) []byte {
	t.Helper()
	var data [2048]byte
	var control [128]byte
	n, oob, flags, _, err := syscall.Recvmsg(w.fd, data[:], control[:], syscall.MSG_DONTWAIT)
	if errors.Is(err, syscall.EAGAIN) {
		return nil
	}
	if err != nil || flags&(syscall.MSG_TRUNC|syscall.MSG_CTRUNC) != 0 || n < 14 {
		t.Fatalf("packet capture length=%d flags=%d: %v", n, flags, err)
	}
	msgs, err := syscall.ParseSocketControlMessage(control[:oob])
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range msgs {
		if m.Header.Level != syscall.SOL_PACKET || m.Header.Type != packetAuxdata {
			continue
		}
		// Linux tpacket_auxdata reports host-endian tag metadata for stripped VLANs.
		const vlanValid, tpidValid = 1 << 4, 1 << 6
		if len(m.Data) < 20 {
			t.Fatal("short packet metadata")
		}
		status := binary.NativeEndian.Uint32(m.Data)
		if status&vlanValid != 0 {
			tpid := uint16(0x8100)
			if status&tpidValid != 0 {
				tpid = binary.NativeEndian.Uint16(m.Data[18:20])
			}
			tagged := make([]byte, n+4)
			copy(tagged, data[:12])
			binary.BigEndian.PutUint16(tagged[12:], tpid)
			binary.BigEndian.PutUint16(tagged[14:], binary.NativeEndian.Uint16(m.Data[16:18]))
			copy(tagged[16:], data[12:n])
			return tagged
		}
	}
	return data[:n]
}

func openTap(t *testing.T, name string) int {
	t.Helper()
	fd, err := syscall.Open("/dev/net/tun", syscall.O_RDWR|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { syscall.Close(fd) })
	// Linux amd64 struct ifreq. IFF_NO_PI keeps Ethernet at byte zero.
	var req struct {
		Name  [16]byte
		Flags uint16
		Pad   [22]byte
	}
	copy(req.Name[:], name)
	req.Flags = syscall.IFF_TAP | syscall.IFF_NO_PI
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), syscall.TUNSETIFF, uintptr(unsafe.Pointer(&req)))
	if errno != 0 {
		t.Fatal(errno)
	}
	run(t, "ip", "link", "set", name, "up")
	return fd
}

func (e endpoint) tapInput(t *testing.T, frame []byte) []byte {
	t.Helper()
	e.backend.inject(t, frame)
	deadline := time.Now().Add(2 * time.Second)
	var data [2048]byte
	for {
		n, err := syscall.Read(e.tap, data[:])
		if errors.Is(err, syscall.EAGAIN) && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(data[:n], frame) {
			t.Fatalf("TAP input %x, injected %x", data[:n], frame)
		}
		return data[:n]
	}
}

func setup(t *testing.T, ports []harness.Port) map[uint16]endpoint {
	t.Helper()
	run(t, "ip", "link", "add", "br0", "type", "bridge", "vlan_filtering", "1",
		"vlan_default_pvid", "0", "stp_state", "0", "mcast_snooping", "0")
	run(t, "ip", "link", "set", "br0", "up")
	ends := make(map[uint16]endpoint)
	for _, p := range ports {
		sw, peer, tap := fmt.Sprintf("sw%d", p.ID), fmt.Sprintf("peer%d", p.ID), fmt.Sprintf("tap%d", p.ID)
		run(t, "ip", "link", "add", sw, "type", "veth", "peer", "name", peer)
		run(t, "ip", "link", "set", sw, "master", "br0")
		for _, vid := range p.VLAN.Allowed {
			args := []string{"vlan", "add", "dev", sw, "vid", strconv.Itoa(int(vid))}
			if p.VLAN.PVID != nil && *p.VLAN.PVID == vid {
				args = append(args, "pvid")
			}
			if !p.VLAN.Trunk {
				args = append(args, "untagged")
			}
			run(t, "bridge", args...)
		}
		run(t, "ip", "link", "set", peer, "up")
		run(t, "ip", "link", "set", sw, "up")
		if p.ID == disabled {
			run(t, "bridge", "link", "set", "dev", sw, "state", "0")
		}
		fd := openTap(t, tap)
		ends[p.ID] = endpoint{fd, openWire(t, tap), openWire(t, peer)}
	}
	return ends
}

// Wait for the queues to drain on both paths, including drop cases. A late
// duplicate carries its original step number and cannot match a later step.
func observe(t *testing.T, ends map[uint16]endpoint) (tap, linux []harness.Output) {
	t.Helper()
	const quiet = 100 * time.Millisecond
	stop, idle := time.Now().Add(2*time.Second), time.Now().Add(quiet)
	for time.Now().Before(idle) {
		if time.Now().After(stop) {
			t.Fatal("packet queues failed to quiesce")
		}
		for id, e := range ends {
			if b := e.backend.next(t); b != nil {
				tap = append(tap, harness.Output{Port: id, Bytes: b})
				idle = time.Now().Add(quiet)
			}
			if b := e.linux.next(t); b != nil {
				linux = append(linux, harness.Output{Port: id, Bytes: b})
				idle = time.Now().Add(quiet)
			}
		}
		time.Sleep(time.Millisecond)
	}
	return tap, linux
}

func checkFrames(t *testing.T, label string, got, want []harness.Output) {
	t.Helper()
	sort.Slice(got, func(i, j int) bool { return got[i].Port < got[j].Port })
	if len(got) != len(want) {
		t.Fatalf("%s output count %d, expected %d: %+v", label, len(got), len(want), got)
	}
	for i, f := range got {
		if f.Port != want[i].Port || !bytes.Equal(f.Bytes, want[i].Bytes) {
			t.Fatalf("%s port=%d frame=%x, expected port=%d frame=%x", label, f.Port, f.Bytes, want[i].Port, want[i].Bytes)
		}
	}
}
