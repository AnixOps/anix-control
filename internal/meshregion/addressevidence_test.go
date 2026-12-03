package meshregion

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestNodeAddressAllocationsFollowReporterAndCurrentRows(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	cn := region(t, db, "cn", "10.150.0.0/24")
	eu := region(t, db, "eu", "10.152.0.0/24")
	_, err := AddNode(ctx, db, cn.ID, proxy(1), true, now)
	require.NoError(t, err)
	_, err = AddNode(ctx, db, cn.ID, proxy(2), false, now)
	require.NoError(t, err)
	_, err = AddNode(ctx, db, cn.ID, proxy(3), false, now)
	require.NoError(t, err)
	_, err = AddNode(ctx, db, eu.ID, proxy(4), false, now)
	require.NoError(t, err)
	pool, err := CreateDevice(ctx, db, cn.ID, DeviceInput{Hostname: "laptop"}, now)
	require.NoError(t, err)
	require.Equal(t, "10.150.0.128", *pool.Address)

	networks := `"networks":[{"id":"cn","running":true,"address":"10.150.0.1/24","peers":[
		{"address":"10.150.0.128"},
		{"address":"10.150.0.10"},
		{"address":"10.150.0.10/24"},
		{"address":"10.150.0.2"},
		{"address":"10.152.0.2"},
		{"address":"10.150.0.1"}
	]},{"id":"eu","running":true,"address":"10.152.0.91","peers":[{"address":"10.152.0.10"}]},
	{"id":"legacy-local","running":true,"peers":[{"address":"10.150.0.8"}]}]`
	remember := func(prefix, body string, at time.Time) {
		t.Helper()
		require.NoError(t, RecordStatus(ctx, db, proxy(1), []byte("{"+prefix+body+"}"), at, at))
	}
	config := func(at time.Time) map[string]any {
		t.Helper()
		nodeDB := db.Session(&gorm.Session{NowFunc: func() time.Time { return at }})
		member, err := NodeMember(nodeDB, proxy(1))
		require.NoError(t, err)
		for _, network := range member["networks"].([]map[string]any) {
			if network["id"] == "cn" {
				continue
			}
			require.NotContains(t, network, AddressAllocationsField)
		}
		return member
	}
	evidence := func(member map[string]any) *addressAllocations {
		t.Helper()
		for _, network := range member["networks"].([]map[string]any) {
			if network["id"] == "cn" {
				section, _ := network[AddressAllocationsField].(*addressAllocations)
				return section
			}
		}
		t.Fatal("missing regional item")
		return nil
	}
	const capability = `"kernel_features":["mesh_address_allocations"],`
	remember(`"features":["mesh_address_allocations"],`, networks, now)
	require.Nil(t, evidence(config(now)), "an Agent-only feature does not enable the field")

	remember(capability, networks, now)
	member := config(now)
	first := evidence(member)
	require.NotNil(t, first)
	require.Equal(t, &addressAllocations{Subnet: cn.CIDR, ValidUntil: now.Add(statusFresh).Unix(), Entries: []addressAllocationEntry{
		{Address: "10.150.0.1", Allocated: true},
		{Address: "10.150.0.10", Allocated: false},
		{Address: "10.150.0.128", Allocated: true},
		{Address: "10.150.0.2", Allocated: true},
	}}, first)
	storeMesh(t, db, 1, member)
	remember(capability, networks, now.Add(time.Minute))
	require.Equal(t, first, evidence(config(now.Add(time.Minute))), "an identical report does not force a revision")
	require.Equal(t, now.Add(statusFresh+time.Minute).Unix(), evidence(config(now.Add(2*time.Minute))).ValidUntil, "an active report renews the expiring deadline")

	require.NoError(t, DeleteDevice(ctx, db, pool.ID, now.Add(time.Minute)))
	changed := evidence(config(now.Add(time.Minute)))
	require.False(t, changed.Entries[2].Allocated, "the current pool assignment is checked again")
	require.Nil(t, evidence(config(now.Add(5*time.Minute))), "expired reports supply no evidence")
	remember(capability+`"held":true,`, networks, now.Add(6*time.Minute))
	require.Nil(t, evidence(config(now.Add(6*time.Minute))), "a new held report drops the evidence")
	remember(capability, strings.Replace(networks, "10.150.0.1/24", "10.150.0.30/24", 1), now.Add(7*time.Minute))
	require.Nil(t, evidence(config(now.Add(7*time.Minute))), "a wrong self address is not evidence")
	quietAt := now.Add(8 * time.Minute)
	remember(capability, `"networks":[{"id":"cn","running":true,"address":"10.150.0.1/24","peers":[]}]`, quietAt)
	require.Equal(t, &addressAllocations{Subnet: cn.CIDR, ValidUntil: quietAt.Add(statusFresh).Unix(), Entries: []addressAllocationEntry{
		{Address: "10.150.0.1", Allocated: true},
	}}, evidence(config(quietAt)), "a matching reporter can receive its own allocation before seeing peers")
}

func TestDeviceAddressAllocationsOnConfigPoll(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	cn := region(t, db, "cn", "10.150.0.0/24")
	_, err := AddNode(ctx, db, cn.ID, proxy(1), true, now)
	require.NoError(t, err)
	issued, err := CreateEnrollment(ctx, db, EnrollmentInput{RegionID: cn.ID, Hostname: "laptop"}, nil, now)
	require.NoError(t, err)
	capabilities := []string{FeatureNativeKeys, FeatureAddressAllocations}
	enrolled, err := Enroll(ctx, db, EnrollRequest{Features: capabilities, Token: issued.Token, DeviceKey: laptopKey}, now)
	require.NoError(t, err)
	require.NotContains(t, enrolled.Config["networks"].([]map[string]any)[0], AddressAllocationsField)
	device, err := Authenticate(ctx, db, enrolled.DeviceToken, now)
	require.NoError(t, err)
	payload := `{"features":["mesh_native_keys","mesh_address_allocations"],"networks":[
		{"id":"cn","running":true,"address":"10.150.0.128/24","peers":[{"address":"10.150.0.1"},{"address":"10.150.0.10"}]}]}`
	require.NoError(t, RecordDeviceStatus(ctx, db, device, enrolled.DeviceToken, []byte(payload), now))
	poll := func(capabilities []string, at time.Time) map[string]any {
		t.Helper()
		config, err := DeviceConfig(ctx, db, device, capabilities, at)
		require.NoError(t, err)
		return config["networks"].([]map[string]any)[0]
	}
	expect := &addressAllocations{Subnet: cn.CIDR, ValidUntil: now.Add(statusFresh).Unix(), Entries: []addressAllocationEntry{
		{Address: "10.150.0.128", Allocated: true},
		{Address: "10.150.0.1", Allocated: true},
		{Address: "10.150.0.10", Allocated: false},
	}}
	require.Equal(t, expect, poll(nil, now)[AddressAllocationsField])
	require.Equal(t, expect, poll(capabilities, now.Add(time.Minute))[AddressAllocationsField])
	require.NotContains(t, poll([]string{FeatureNativeKeys}, now), AddressAllocationsField)
	require.NotContains(t, poll(capabilities, now.Add(statusFresh)), AddressAllocationsField)

	var saved model.MeshStatus
	require.NoError(t, db.First(&saved, "node_ref = ?", DeviceRef(device.ID)).Error)
	require.Equal(t, payload, saved.Payload)

	rotatedAt := now.Add(time.Minute)
	require.NoError(t, RevokeDevice(ctx, db, device.ID))
	require.NotContains(t, poll(capabilities, rotatedAt), AddressAllocationsField, "a revoked token leaves no live address evidence")
	renewal, err := CreateEnrollment(ctx, db, EnrollmentInput{DeviceID: device.ID}, nil, rotatedAt)
	require.NoError(t, err)
	renewed, err := Enroll(ctx, db, EnrollRequest{Features: capabilities, Token: renewal.Token, DeviceKey: laptopKey}, rotatedAt)
	require.NoError(t, err)
	require.NotContains(t, renewed.Config["networks"].([]map[string]any)[0], AddressAllocationsField, "enrollment keeps its existing envelope")
	require.NotContains(t, poll(capabilities, rotatedAt), AddressAllocationsField, "a new token cannot revive the previous report")
	require.NoError(t, RecordDeviceStatus(ctx, db, device, renewed.DeviceToken, []byte(payload), rotatedAt))
	expect.ValidUntil = rotatedAt.Add(statusFresh).Unix()
	require.Equal(t, expect, poll(capabilities, rotatedAt)[AddressAllocationsField])
}
