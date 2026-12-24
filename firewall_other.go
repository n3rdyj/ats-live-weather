//go:build !windows

package main

import "fmt"

func AllowTabletFirewallRule(port int) error {
	return fmt.Errorf("automatic firewall rule setup is only needed on Windows (port %d)", port)
}

func RemoveTabletFirewallRule(port int) error {
	return fmt.Errorf("automatic firewall rule removal is only needed on Windows (port %d)", port)
}
