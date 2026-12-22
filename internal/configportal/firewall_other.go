//go:build !linux

package configportal

func openFirewallPort(_ int)  {}
func closeFirewallPort(_ int) {}
