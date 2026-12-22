//go:build linux

package configportal

import (
	"log"
	"os/exec"
	"strconv"
)

func findIptables() string {
	for _, p := range []string{"iptables", "/usr/sbin/iptables", "/sbin/iptables"} {
		if resolved, err := exec.LookPath(p); err == nil {
			return resolved
		}
	}
	return "iptables"
}

// openFirewallPort inserts an explicit ACCEPT rule at the top of KPW3's INPUT chain.
// Kindle 5.x ships with INPUT policy DROP on wlan0, which otherwise silently drops all
// incoming phone connections to the built-in Wi-Fi Web Config Portal.
func openFirewallPort(port int) {
	ipt := findIptables()
	ps := strconv.Itoa(port)

	// Remove any stale rule first so repeated toggles never duplicate entries
	_ = exec.Command(ipt, "-D", "INPUT", "-p", "tcp", "--dport", ps, "-j", "ACCEPT").Run()
	_ = exec.Command(ipt, "-D", "INPUT", "-i", "wlan0", "-p", "tcp", "--dport", ps, "-j", "ACCEPT").Run()

	// Insert at position 1 (compatible with Kindle's legacy iptables 1.4.x without -w)
	if out, err := exec.Command(ipt, "-I", "INPUT", "1", "-p", "tcp", "--dport", ps, "-j", "ACCEPT").CombinedOutput(); err != nil {
		log.Printf("[Portal] iptables open port %s failed: %v (%s)", ps, err, string(out))
		// Fallback with -A in case chain rules differ
		_ = exec.Command(ipt, "-A", "INPUT", "-i", "wlan0", "-p", "tcp", "--dport", ps, "-j", "ACCEPT").Run()
		return
	}
	log.Printf("[Portal] Opened Kindle iptables INPUT tcp/%s for LAN web config", ps)
}

func closeFirewallPort(port int) {
	ipt := findIptables()
	ps := strconv.Itoa(port)
	_ = exec.Command(ipt, "-D", "INPUT", "-p", "tcp", "--dport", ps, "-j", "ACCEPT").Run()
	_ = exec.Command(ipt, "-D", "INPUT", "-i", "wlan0", "-p", "tcp", "--dport", ps, "-j", "ACCEPT").Run()
	log.Printf("[Portal] Closed Kindle iptables INPUT tcp/%s", ps)
}
