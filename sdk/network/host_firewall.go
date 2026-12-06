package network

import (
	"slices"

	networkv1 "github.com/AnixOps/anix-control/sdk/api/network/v1"
)

// Cloud provider ids a HostFirewall.cloud_provider may carry.
const (
	CloudAliyun     = "aliyun"
	CloudTencent    = "tencent"
	CloudHuawei     = "huawei"
	CloudBaidu      = "baidu"
	CloudVolcengine = "volcengine"
	CloudUCloud     = "ucloud"
	CloudJD         = "jd"
	CloudKsyun      = "ksyun"
)

const (
	// MaxForeignDnats caps HostFirewall.foreign_dnats.
	MaxForeignDnats = 256
	// MaxHostFirewallText caps the strings of a HostFirewall in bytes.
	MaxHostFirewallText = 255
)

// CloudProviders lists the ids of HostFirewall.cloud_provider.
func CloudProviders() []string {
	return []string{CloudAliyun, CloudTencent, CloudHuawei, CloudBaidu, CloudVolcengine, CloudUCloud, CloudJD, CloudKsyun}
}

// KnownCloudProvider reports whether id is one of CloudProviders.
func KnownCloudProvider(id string) bool {
	return slices.Contains(CloudProviders(), id)
}

// CheckHostFirewall bounds a HostFirewall: at most MaxForeignDnats rules,
// strings within MaxHostFirewallText bytes, protocol "tcp" or "udp", ports
// from 1 to MaxPort, a to_host on every rule, a known cloud_provider or
// none, and a non-negative restore time. A nil value is valid.
func CheckHostFirewall(firewall *networkv1.HostFirewall) error {
	if firewall == nil {
		return nil
	}
	if len(firewall.GetForeignDnats()) > MaxForeignDnats {
		return invalid("host_firewall: more than %d foreign_dnats", MaxForeignDnats)
	}
	for _, text := range []string{firewall.GetBootConfigPath(), firewall.GetCloudProvider()} {
		if len(text) > MaxHostFirewallText {
			return invalid("host_firewall: a text field exceeds %d bytes", MaxHostFirewallText)
		}
	}
	if provider := firewall.GetCloudProvider(); provider != "" && !KnownCloudProvider(provider) {
		return invalid("host_firewall: unknown cloud_provider")
	}
	if firewall.GetTableRestoredAtUnixMs() < 0 {
		return invalid("host_firewall: negative table_restored_at_unix_ms")
	}
	for i, rule := range firewall.GetForeignDnats() {
		for _, text := range []string{rule.GetTable(), rule.GetFamily(), rule.GetToHost()} {
			if len(text) > MaxHostFirewallText {
				return invalid("host_firewall: foreign_dnats[%d]: a text field exceeds %d bytes", i, MaxHostFirewallText)
			}
		}
		if err := checkText(rule.GetToHost()); err != nil {
			return invalid("host_firewall: foreign_dnats[%d]: %v", i, err)
		}
		if rule.GetProtocol() != "tcp" && rule.GetProtocol() != "udp" {
			return invalid("host_firewall: foreign_dnats[%d]: protocol must be tcp or udp", i)
		}
		if rule.GetPort() == 0 || rule.GetPort() > MaxPort || rule.GetToPort() == 0 || rule.GetToPort() > MaxPort {
			return invalid("host_firewall: foreign_dnats[%d]: ports must be 1 to %d", i, MaxPort)
		}
		if rule.GetToHost() == "" {
			return invalid("host_firewall: foreign_dnats[%d]: to_host is required", i)
		}
	}
	return nil
}
