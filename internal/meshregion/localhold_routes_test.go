package meshregion

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestHeldHistoricalBoundaryPreservesOrdinaryRoutes(t *testing.T) {
	const raw = `{
		"region":{"current":"cn","responder":{"listen":["0.0.0.0:11013"]}},
		"legacy_forwarding":{"version":1,"pairs":[]},
		"networks":[
			{"kind":"managed","id":"cn","address":"10.150.0.4/16",
			 "subnets":{"advertise":["10.126.0.0/16","10.152.0.0/16","192.168.50.0/24"],"accept":["172.20.0.0/24"]},
			 "external_bridge":{"routes":["192.168.60.0/24"]},"secret":"protected-reference"},
			{"kind":"legacy","id":"old","subnets":{"advertise":["10.127.0.0/16","10.150.0.0/16","10.152.0.0/16"]}},
			{"kind":"legacy","id":"member","subnets":{"advertise":[]}},
			{"kind":"managed","id":"eu","address":"10.152.0.6/16","subnets":{"advertise":["10.150.0.0/16"]}}
		],
		"other":{"arbitrary":[1,2,3]}
	}`
	got, err := heldStoredMesh(json.RawMessage(raw))
	require.NoError(t, err)
	expected := strings.Replace(raw, `"legacy_forwarding":{"version":1,"pairs":[]},`, "", 1)
	expected = strings.Replace(expected, `["10.126.0.0/16","10.152.0.0/16","192.168.50.0/24"]`, `["10.152.0.0/16"]`, 1)
	expected = strings.Replace(expected, `["10.127.0.0/16","10.150.0.0/16","10.152.0.0/16"]`, `[]`, 1)
	require.JSONEq(t, expected, string(got))

	again, err := heldStoredMesh(got)
	require.NoError(t, err)
	require.Equal(t, got, again)

	for name, broken := range map[string]string{
		"missing home":    strings.Replace(raw, `"current":"cn"`, `"current":null`, 1),
		"unknown kind":    strings.Replace(raw, `"kind":"legacy","id":"old"`, `"id":"old"`, 1),
		"missing sibling": strings.Replace(raw, `"advertise":["10.150.0.0/16"]`, `"advertise":[]`, 1),
		"conflicting old": strings.Replace(raw, `"kind":"legacy","id":"member","subnets":{"advertise":[]}`, `"kind":"legacy","id":"member","subnets":{"advertise":["10.127.0.0/16"]}`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			out, err := heldStoredMesh(json.RawMessage(broken))
			require.ErrorIs(t, err, ErrInvalid)
			require.Nil(t, out)
		})
	}
}

func TestHeldHistoricalBoundarySingleRegion(t *testing.T) {
	const raw = `{"region":{"current":"cn","responder":{"listen":["0.0.0.0:11013"]}},
	"networks":[{"kind":"managed","id":"cn","address":"10.150.0.4/16","subnets":{"advertise":["10.126.0.0/16"]}},
	{"kind":"legacy","id":"old","subnets":{"advertise":["10.127.0.0/16","10.150.0.0/16"]}}]}`
	got, err := heldStoredMesh(json.RawMessage(raw))
	require.NoError(t, err)
	expected := strings.Replace(raw, `["10.126.0.0/16"]`, `[]`, 1)
	expected = strings.Replace(expected, `["10.127.0.0/16","10.150.0.0/16"]`, `[]`, 1)
	require.JSONEq(t, expected, string(got))

	out, err := heldStoredMesh(json.RawMessage(strings.Replace(raw, `"10.150.0.0/16"]`, `"10.150.0.0/16","10.152.0.0/16"]`, 1)))
	require.ErrorIs(t, err, ErrInvalid)
	require.Nil(t, out)
}
