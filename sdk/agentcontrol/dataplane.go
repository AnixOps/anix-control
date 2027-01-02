package agentcontrol

import agentv1pb "github.com/AnixOps/anix-control/sdk/api/agent/v1"

// Data-plane capabilities of the control stream (PROTOCOL.md, "Data plane").
// Each is advertised at CapabilityVersionV1, so the protocol writes them
// config.v1, users.v1 and reports.v1. An Agent lists the ones it implements in
// Hello.capabilities; Control lists the ones it serves in
// HelloAck.server_capabilities. A feature is in use on a session only when
// both list it (Negotiated), and neither side sends its payloads otherwise.
const (
	// CapabilityConfig: Control sends ConfigSnapshot and the Agent answers
	// ConfigStatus; Hello.config_revision is read.
	CapabilityConfig = "config"
	// CapabilityUsers: Control sends UserDelta; Hello.users_cursor is read.
	CapabilityUsers = "users"
	// CapabilityReports: the Agent sends TrafficReport, LogBatch and
	// NodeStatus, and Control answers reports with ReportAck.
	CapabilityReports = "reports"
	// CapabilityDiag: the Agent runs node-side diagnostics, the forward
	// checks of the agent.diagnostic operation (PROTOCOL.md, "Diagnostic
	// operation"), so Control may choose the node as a vantage. It adds no
	// payload; Control records it on the session and sends the checks only
	// with agent.diagnostic listed too.
	CapabilityDiag = "diag"
	// CapabilityPackageReports: the Agent sends PackageReport, the latest
	// observation of a plugin package; Control does not acknowledge it.
	CapabilityPackageReports = "package-reports"
	// CapabilityForward: the node forwards (forward-sdk.md section 8).
	// Control carries the node's NodeForwardState in an
	// anixops.nodeconfig/v2 ConfigSnapshot (so it needs config.v1 too) and
	// accepts the node's NodeForwardReport as a PackageReport (with
	// package-reports.v1). The Agent's Hello lists it with the node's
	// NodeCapabilities in an attribute (sdk/forward/wire).
	CapabilityForward = "forward"
	// CapabilityMaintenance: the Agent sends its maintenance outbox as
	// MaintenanceEvents, and Control answers each batch with
	// MaintenanceAck (maintenance.go; PROTOCOL.md, "Maintenance events").
	CapabilityMaintenance = "maintenance"
	// CapabilityAlive: Control sends AliveList, every user's online device
	// count across all nodes, so the Agent enforces
	// device limits against every node's connections.
	CapabilityAlive = "alive"
	// CapabilityArtifacts: Control serves the AgentArtifacts service
	// (artifacts.proto) to the session's client certificate, so the Agent
	// downloads its node's plugin releases without the node API key. It
	// adds no stream payload.
	CapabilityArtifacts = "artifacts"
	// CapabilityReleases: Control serves AgentArtifacts.DownloadRelease
	// (artifacts.proto) to the session's client certificate, so the Agent
	// downloads the Agent and kernel files of an agent.upgrade operation
	// over the mTLS connection instead of their https URL, which stays the
	// fallback. It adds no stream payload.
	CapabilityReleases = "releases"
	// CapabilityDestinations: the Agent sends DestinationReport, each
	// user's traffic by destination domain, and Control answers it with
	// ReportAck as it answers reports.v1 batches.
	CapabilityDestinations = "destinations"
	// CapabilityNetwork: the device runs the network model
	// (docs/design/network-model, sdk/network). Control carries the
	// device's NetworkPlan as the member "network" of the nodeconfig
	// document (so it needs config.v1 too) and accepts the device's
	// NetworkStatus as a PackageReport (with package-reports.v1). The
	// Agent's Hello lists it with the device's DeviceCapabilities in an
	// attribute.
	CapabilityNetwork = "network"
	// CapabilityMesh: the node runs the intranet mesh
	// (docs/design/mesh-regions/agent-contract.md). Control carries the
	// node's mesh networks as the member "mesh" of the nodeconfig document
	// whether or not it is negotiated (an Agent without it ignores the
	// member), and accepts the node's mesh status as a PackageReport of
	// kind "mesh.status" (with package-reports.v1) only when it is.
	CapabilityMesh = "mesh"
	// CapabilityMeshNative: Control serves the AgentMeshNative service
	// (mesh_native.proto) to the session's client certificate: the native
	// mesh protocol's enrollment and network graph.
	CapabilityMeshNative = "mesh-native"
	// CapabilityMeshLegacyForwarding is the per-stream offer from an Agent
	// whose selected local kernel supports mesh migration forwarding.
	CapabilityMeshLegacyForwarding = "mesh_legacy_forwarding_v1"
)

// DataPlaneCapabilities are the capabilities of the data plane, the ones
// Control lists in HelloAck.server_capabilities when it serves them and the
// Agent's Hello lists them. upgrade.v1 (CapabilityUpgrade, upgrade.go)
// adds no payload but is offered by the same rule.
var DataPlaneCapabilities = []string{
	CapabilityConfig, CapabilityUsers, CapabilityReports, CapabilityPackageReports, CapabilityForward, CapabilityMaintenance,
	CapabilityAlive, CapabilityArtifacts, CapabilityReleases, CapabilityUpgrade, CapabilityDestinations, CapabilityNetwork, CapabilityMesh, CapabilityMeshLegacyForwarding,
	CapabilityMeshNative,
}

// Negotiated reports whether a data-plane capability is in use on a session:
// both the Agent's Hello.capabilities and Control's
// HelloAck.server_capabilities list it at CapabilityVersionV1.
func Negotiated(agent, server []*agentv1pb.Capability, name string) bool {
	return HasCapabilityVersion(agent, name, CapabilityVersionV1) &&
		HasCapabilityVersion(server, name, CapabilityVersionV1)
}

// NegotiatedCapabilities lists the data-plane capabilities in use on a
// session (Negotiated), as name.version (config.v1), in the order of
// DataPlaneCapabilities.
func NegotiatedCapabilities(agent, server []*agentv1pb.Capability) []string {
	negotiated := []string{}
	for _, name := range DataPlaneCapabilities {
		if Negotiated(agent, server, name) {
			negotiated = append(negotiated, name+"."+CapabilityVersionV1)
		}
	}
	return negotiated
}

// UserExtraSS2022Key is the member of a users.v1 NodeUser's extra_json that
// carries the user's stored Shadowsocks 2022 key (std base64 of 32 bytes).
// An Agent of ProtocolRevisionUserKeys or later serves it as a second
// Shadowsocks 2022 user next to the legacy key derived from the UUID; an
// older Agent ignores it.
const UserExtraSS2022Key = "ss2022_key"
