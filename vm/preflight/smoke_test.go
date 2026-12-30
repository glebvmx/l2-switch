//go:build vm_smoke

// Separate, guest-only platform smoke test. The probe is not a switch.
package preflight

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestVMPreflight(t *testing.T) {
	cmdline, err := os.ReadFile("/proc/cmdline")
	if err != nil || os.Getppid() != 1 || !strings.Contains(string(cmdline), "rdinit=/init") ||
		os.Getenv("RATTLER_DRIVER") != "/bin/rattler" {
		t.Fatal("requires the guest initramfs")
	}
	if _, err := os.Stat("/vm.args"); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat("/dev/net/tun"); err != nil || info.Mode()&os.ModeCharDevice == 0 {
		t.Fatal("missing TUN device")
	}
	run := func(name string, args ...string) string {
		t.Helper()
		output, err := exec.Command(name, args...).CombinedOutput()
		if err != nil {
			t.Fatalf("%s %v: %v (%s)", name, args, err, output)
		}
		return string(output)
	}
	links, err := os.ReadDir("/sys/class/net")
	if err != nil || len(links) != 1 || links[0].Name() != "lo" {
		t.Fatal("expected only loopback at boot")
	}
	run("ip", "link", "add", "br0", "type", "bridge")
	run("ip", "tuntap", "add", "dev", "tap0", "mode", "tap")
	run("ip", "link", "add", "veth0", "type", "veth", "peer", "name", "veth1")
	for _, iface := range []string{"tap0", "veth0"} {
		run("ip", "link", "set", iface, "master", "br0")
	}
	for _, iface := range []string{"br0", "tap0", "veth0", "veth1"} {
		run("ip", "link", "set", iface, "up")
	}
	state := run("bridge", "link", "show")
	for _, iface := range []string{"tap0", "veth0"} {
		if !strings.Contains(state, iface) {
			t.Fatalf("bridge port %s absent: %s", iface, state)
		}
	}
	t.Logf("guest ports: %s", state)
	if out := run(os.Getenv("RATTLER_DRIVER")); out != "" {
		t.Fatalf("unexpected probe output %q", out)
	}
	t.Log("unpublished probe exited zero")
}
