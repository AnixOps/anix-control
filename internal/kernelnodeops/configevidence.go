package kernelnodeops

import (
	"bytes"
	"encoding/json"
	"math"

	"github.com/AnixOps/anix-control/sdk/agentcontrol"
	agentv1pb "github.com/AnixOps/anix-control/sdk/api/agent/v1"
	"github.com/AnixOps/anix-control/v5/internal/meshregion"
	"google.golang.org/protobuf/proto"
)

// agentConfigMessageLimit is the Agent's gRPC receive limit and its on-disk
// ConfigSnapshot size limit. The envelope is larger than its snapshot.
const agentConfigMessageLimit = 8 << 20

// limitAgentAddressEvidence removes optional evidence before Control computes
// the stored hash and revision. Secret references have to be resolved to know
// the final wire size, since plaintext may require JSON escaping.
func limitAgentAddressEvidence(node agentcontrol.AgentNode, format string, document map[string]any, encoded []byte) ([]byte, error) {
	// Opening a sealed reference yields fewer bytes than the reference. JSON
	// can expand a byte into a six-byte escape. Formats plus 512 bytes cover
	// the other fields and protobuf length prefixes of a config envelope.
	if len(encoded) <= (agentConfigMessageLimit-len(format)-512)/6 ||
		!bytes.Contains(encoded, []byte(`"`+meshregion.AddressAllocationsField+`":`)) {
		return encoded, nil
	}
	meshJSON, err := json.Marshal(document[meshregion.Member])
	if err != nil {
		return nil, err
	}
	var mesh map[string]json.RawMessage
	if json.Unmarshal(meshJSON, &mesh) != nil {
		return encoded, nil
	}
	var networks []map[string]json.RawMessage
	if json.Unmarshal(mesh["networks"], &networks) != nil {
		return encoded, nil
	}
	var withEvidence []map[string]json.RawMessage
	for _, network := range networks {
		if _, ok := network[meshregion.AddressAllocationsField]; ok {
			withEvidence = append(withEvidence, network)
		}
	}
	if len(withEvidence) == 0 {
		return encoded, nil
	}
	wire, err := DeliveredDocument(string(encoded))
	if err == nil && agentConfigEnvelopeSize(node.ID, format, []byte(wire)) <= agentConfigMessageLimit {
		return encoded, nil
	}
	for _, network := range withEvidence {
		delete(network, meshregion.AddressAllocationsField)
	}
	mesh["networks"], err = json.Marshal(networks)
	if err != nil {
		return nil, err
	}
	document[meshregion.Member] = mesh
	return json.Marshal(document)
}

func agentConfigEnvelopeSize(nodeID uint32, format string, document []byte) int {
	return proto.Size(&agentv1pb.ControlToAgent{
		// The request ID uses the config prefix and 16 bytes of hex. Reserve
		// the largest varint widths because delivery assigns these later.
		RequestId:    "config-00000000000000000000000000000000",
		NodeId:       nodeID,
		SentAtUnixMs: math.MinInt64,
		Payload: &agentv1pb.ControlToAgent_Config{Config: &agentv1pb.ConfigSnapshot{
			ConfigRevision: math.MaxUint64,
			ConfigHash:     "0000000000000000000000000000000000000000000000000000000000000000",
			Format:         format,
			ConfigJson:     document,
		}},
	})
}
