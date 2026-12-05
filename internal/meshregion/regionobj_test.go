package meshregion

import (
	"context"
	"encoding/json"
	"strconv"
	"testing"

	"github.com/AnixOps/anix-control/sdk/agentcontrol"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/stretchr/testify/require"
)

var probeFeatures = append([]string{FeatureRegionProbe, FeatureRegionRequestState}, meshFeatures...)

func regionOf(t *testing.T, config map[string]any) map[string]any {
	t.Helper()
	// What a device or an Agent reads is the JSON of the answer.
	raw, err := json.Marshal(config["region"])
	require.NoError(t, err)
	var object map[string]any
	require.NoError(t, json.Unmarshal(raw, &object))
	return object
}

func TestDeviceConfigRegionObjectFollowsTheKernelsFeatures(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	cn := region(t, db, "cn", "10.150.0.0/16")
	eu := region(t, db, "eu", "10.152.0.0/16")
	_, err := AddNode(ctx, db, eu.ID, proxy(1), true, now)
	require.NoError(t, err)
	setAddress(t, db, 1, "203.0.113.7")
	reportProbe(t, db, "proxy-1", probeKeyOf(1))

	enroll := func(host, key string, input EnrollmentInput, features []string, latencies map[string]float64) (Enrolled, map[string]any) {
		input.Hostname = host
		issued, err := CreateEnrollment(ctx, db, input, nil, now)
		require.NoError(t, err)
		enrolled, err := Enroll(ctx, db, EnrollRequest{Features: features, Token: issued.Token, DeviceKey: key + "-device-key-padding", Latencies: latencies}, now)
		require.NoError(t, err)
		return enrolled, enrolled.Config
	}
	// Chosen by latency; the enrollment's features decide the fields.
	enrolled, config := enroll("one", "one", EnrollmentInput{}, probeFeatures, map[string]float64{"cn": 50, "eu": 10})
	object := regionOf(t, config)
	require.Equal(t, "eu", object["current"])
	require.Equal(t, "latency", object["basis"])
	require.Nil(t, object["responder"])
	directory := object["directory"].(map[string]any)
	require.EqualValues(t, 1, directory["version"])
	require.Len(t, directory["regions"], 1)
	network := config["networks"].([]map[string]any)[0]
	require.Contains(t, network, "region_request")
	require.Nil(t, network["region_request"])

	// An old kernel gets neither the region object nor the request state.
	_, config = enroll("two", "two", EnrollmentInput{}, meshFeatures, map[string]float64{"cn": 50, "eu": 10})
	require.NotContains(t, config, "region")
	require.NotContains(t, config["networks"].([]map[string]any)[0], "region_request")
	_, config = enroll("three", "three", EnrollmentInput{}, append([]string{FeatureRegionProbe}, meshFeatures...), map[string]float64{"cn": 50, "eu": 10})
	require.Contains(t, config, "region")
	require.NotContains(t, config["networks"].([]map[string]any)[0], "region_request")
	_, config = enroll("four", "four", EnrollmentInput{}, append([]string{FeatureRegionRequestState}, meshFeatures...), map[string]float64{"cn": 50, "eu": 10})
	require.NotContains(t, config, "region")
	require.Contains(t, config["networks"].([]map[string]any)[0], "region_request")

	// A credential that fixes the region.
	_, config = enroll("five", "five", EnrollmentInput{RegionID: cn.ID}, probeFeatures, nil)
	object = regionOf(t, config)
	require.Equal(t, "cn", object["current"])
	require.Equal(t, "credential", object["basis"])

	// A request: pending, then rejected until it is replaced; approved:
	// null and the basis is migration.
	device, err := Authenticate(ctx, db, enrolled.DeviceToken, now)
	require.NoError(t, err)
	asked, err := RequestDeviceChange(ctx, db, device, "cn", "closer", now)
	require.NoError(t, err)
	config, err = DeviceConfig(ctx, db, device, probeFeatures, now)
	require.NoError(t, err)
	request := config["networks"].([]map[string]any)[0]["region_request"].(map[string]any)
	require.Equal(t, map[string]any{"id": strconv.Itoa(int(asked.ID)), "region": "cn", "state": "pending", "reason": "closer", "reject_reason": ""}, request)
	_, err = RejectChange(ctx, db, asked.ID, "not yet", nil, now)
	require.NoError(t, err)
	config, err = DeviceConfig(ctx, db, device, probeFeatures, now)
	require.NoError(t, err)
	request = config["networks"].([]map[string]any)[0]["region_request"].(map[string]any)
	require.Equal(t, "rejected", request["state"])
	require.Equal(t, "not yet", request["reject_reason"])
	asked, err = RequestDeviceChange(ctx, db, device, "cn", "again", now)
	require.NoError(t, err)
	_, err = ApproveChange(ctx, db, asked.ID, "", nil, now)
	require.NoError(t, err)
	device, err = Authenticate(ctx, db, enrolled.DeviceToken, now)
	require.NoError(t, err)
	config, err = DeviceConfig(ctx, db, device, probeFeatures, now)
	require.NoError(t, err)
	require.Nil(t, config["networks"].([]map[string]any)[0]["region_request"])
	require.Equal(t, "migration", regionOf(t, config)["basis"])
	require.Equal(t, "cn", regionOf(t, config)["current"])

	// An administrator's move.
	_, err = MoveDevice(ctx, db, device.ID, eu.ID, nil, now)
	require.NoError(t, err)
	device, err = Authenticate(ctx, db, enrolled.DeviceToken, now)
	require.NoError(t, err)
	config, err = DeviceConfig(ctx, db, device, probeFeatures, now)
	require.NoError(t, err)
	require.Equal(t, "admin", regionOf(t, config)["basis"])

	// A disabled region delivers no network, so no current region.
	_, err = UpdateRegion(ctx, db, eu.ID, RegionInput{Code: "eu", Name: "eu", CIDR: eu.CIDR}, now)
	require.NoError(t, err)
	config, err = DeviceConfig(ctx, db, device, probeFeatures, now)
	require.NoError(t, err)
	object = regionOf(t, config)
	require.Nil(t, object["current"])
	require.Nil(t, object["basis"])
}

func TestAgentConfigCarriesTheRegionObject(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	cn := region(t, db, "cn", "10.150.0.0/16")
	eu := region(t, db, "eu", "10.152.0.0/16")
	_, err := AddNode(ctx, db, cn.ID, proxy(1), true, now)
	require.NoError(t, err)
	_, err = AddNode(ctx, db, cn.ID, proxy(2), false, now)
	require.NoError(t, err)
	setAddress(t, db, 1, "203.0.113.7")
	reportProbe(t, db, "proxy-1", probeKeyOf(1))

	border, err := NodeMember(db, proxy(1))
	require.NoError(t, err)
	object := regionOf(t, border)
	require.Equal(t, "cn", object["current"])
	require.Equal(t, "admin", object["basis"])
	require.Equal(t, map[string]any{"listen": []any{"0.0.0.0:11013", "[::]:11013"}}, object["responder"])
	require.Len(t, border["networks"], 2, "a border node has a network in every region; the region is its home")
	require.Len(t, object["directory"].(map[string]any)["regions"], 1)

	plain, err := NodeMember(db, proxy(2))
	require.NoError(t, err)
	object = regionOf(t, plain)
	require.Equal(t, "cn", object["current"])
	require.Nil(t, object["responder"], "only a border node probes")
	require.Nil(t, plain["networks"].([]map[string]any)[0]["region_request"])

	// A request of the node shows on its home network; its approval is the
	// basis migration.
	asked, err := RequestChange(ctx, db, ChangeInput{Node: "proxy-2", ToRegionID: eu.ID, Reason: "closer"}, model.MeshChangeMember, nil, now)
	require.NoError(t, err)
	plain, err = NodeMember(db, proxy(2))
	require.NoError(t, err)
	require.Equal(t, "pending", plain["networks"].([]map[string]any)[0]["region_request"].(map[string]any)["state"])
	_, err = ApproveChange(ctx, db, asked.ID, "", nil, now)
	require.NoError(t, err)
	plain, err = NodeMember(db, proxy(2))
	require.NoError(t, err)
	object = regionOf(t, plain)
	require.Equal(t, "eu", object["current"])
	require.Equal(t, "migration", object["basis"])
	require.Nil(t, plain["networks"].([]map[string]any)[0]["region_request"])

	// The administrator's move from the member list is admin.
	var home model.MeshMember
	require.NoError(t, db.Where("node_ref = ? AND home = ?", "proxy-2", true).First(&home).Error)
	_, err = UpdateMember(ctx, db, home.ID, cn.ID, false, nil, now)
	require.NoError(t, err)
	plain, err = NodeMember(db, proxy(2))
	require.NoError(t, err)
	require.Equal(t, "admin", regionOf(t, plain)["basis"])
}

func TestWithdrawnRegionRequests(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	region(t, db, "cn", "10.150.0.0/16")
	eu := region(t, db, "eu", "10.152.0.0/16")
	_, err := AddNode(ctx, db, eu.ID, proxy(1), false, now)
	require.NoError(t, err)
	var pushed []string
	cancel := OnChange(func(nodes []agentcontrol.AgentNode) {
		for _, node := range nodes {
			pushed = append(pushed, node.String())
		}
	})
	defer cancel()

	requestOf := func() any {
		member, err := NodeMember(db, proxy(1))
		require.NoError(t, err)
		return member["networks"].([]map[string]any)[0]["region_request"]
	}
	payload := func(body string) []byte { return []byte(body) }

	// None to withdraw is not an error.
	_, err = RequestNodeChange(ctx, db, proxy(1), payload(`{"withdraw":true}`), now)
	require.NoError(t, err)
	_, err = RequestNodeChange(ctx, db, proxy(1), payload(`{"withdraw":false}`), now)
	require.ErrorIs(t, err, ErrInvalid)

	// A request pushes the node's configuration; withdrawn, it is no longer
	// pending: a new one is allowed and the history keeps the row.
	pushed = nil
	asked, err := RequestNodeChange(ctx, db, proxy(1), payload(`{"region":"cn","reason":"closer"}`), now)
	require.NoError(t, err)
	require.Equal(t, []string{"proxy-1"}, pushed)
	require.NotNil(t, requestOf())
	pushed = nil
	_, err = RequestNodeChange(ctx, db, proxy(1), payload(`{"withdraw":true}`), now)
	require.NoError(t, err)
	require.Equal(t, []string{"proxy-1"}, pushed)
	require.Nil(t, requestOf())
	var row model.MeshRegionChange
	require.NoError(t, db.First(&row, asked.ID).Error)
	require.Equal(t, model.MeshChangeWithdrawn, row.Status)
	_, err = ApproveChange(ctx, db, asked.ID, "", nil, now)
	require.ErrorIs(t, err, ErrConflict, "a withdrawn request is not decided")
	views, err := Changes(ctx, db, model.MeshChangeWithdrawn)
	require.NoError(t, err)
	require.Len(t, views, 1)
	again, err := RequestNodeChange(ctx, db, proxy(1), payload(`{"region":"cn"}`), now)
	require.NoError(t, err)

	// A rejected request stays shown until it is withdrawn.
	_, err = RejectChange(ctx, db, again.ID, "no", nil, now)
	require.NoError(t, err)
	require.Equal(t, "rejected", requestOf().(map[string]any)["state"])
	_, err = RequestNodeChange(ctx, db, proxy(1), payload(`{"withdraw":true}`), now)
	require.NoError(t, err)
	require.Nil(t, requestOf())
	_, err = RequestNodeChange(ctx, db, proxy(1), payload(`{"withdraw":true}`), now)
	require.NoError(t, err, "withdrawing twice")

	// A device: the same, and an approved change is not touched.
	issued, err := CreateEnrollment(ctx, db, EnrollmentInput{Hostname: "laptop", RegionID: eu.ID}, nil, now)
	require.NoError(t, err)
	enrolled, err := Enroll(ctx, db, EnrollRequest{Features: probeFeatures, Token: issued.Token, DeviceKey: laptopKey}, now)
	require.NoError(t, err)
	device, err := Authenticate(ctx, db, enrolled.DeviceToken, now)
	require.NoError(t, err)
	require.NoError(t, WithdrawDeviceChange(ctx, db, device, now), "none")
	_, err = RequestDeviceChange(ctx, db, device, "cn", "", now)
	require.NoError(t, err)
	require.NoError(t, WithdrawDeviceChange(ctx, db, device, now))
	config, err := DeviceConfig(ctx, db, device, probeFeatures, now)
	require.NoError(t, err)
	require.Nil(t, config["networks"].([]map[string]any)[0]["region_request"])
	second, err := RequestDeviceChange(ctx, db, device, "cn", "", now)
	require.NoError(t, err)
	_, err = ApproveChange(ctx, db, second.ID, "", nil, now)
	require.NoError(t, err)
	device, err = Authenticate(ctx, db, enrolled.DeviceToken, now)
	require.NoError(t, err)
	require.NoError(t, WithdrawDeviceChange(ctx, db, device, now))
	// A fresh row: First adds the primary key of a filled one.
	var approved model.MeshRegionChange
	require.NoError(t, db.First(&approved, second.ID).Error)
	require.Equal(t, model.MeshChangeApproved, approved.Status, "an approved change stays")
}

func TestRegionRequestShowsOnlyTheMembersOwnRequestToAnExistingRegion(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	cn := region(t, db, "cn", "10.150.0.0/16")
	eu := region(t, db, "eu", "10.152.0.0/16")
	ap := region(t, db, "ap", "10.154.0.0/16")
	_, err := AddNode(ctx, db, cn.ID, proxy(1), false, now)
	require.NoError(t, err)
	requestOf := func() any {
		member, err := NodeMember(db, proxy(1))
		require.NoError(t, err)
		return member["networks"].([]map[string]any)[0]["region_request"]
	}

	// An administrator's pending move is not the member's request: not
	// shown, and the member's withdrawal leaves it pending.
	moved, err := RequestChange(ctx, db, ChangeInput{Node: "proxy-1", ToRegionID: eu.ID}, model.MeshChangeAdmin, nil, now)
	require.NoError(t, err)
	require.Nil(t, requestOf())
	_, err = RequestNodeChange(ctx, db, proxy(1), []byte(`{"withdraw":true}`), now)
	require.NoError(t, err)
	var row model.MeshRegionChange
	require.NoError(t, db.First(&row, moved.ID).Error)
	require.Equal(t, model.MeshChangePending, row.Status, "the administrator's move stays pending")
	_, err = RejectChange(ctx, db, moved.ID, "", nil, now)
	require.NoError(t, err)
	require.Nil(t, requestOf(), "nor is it shown once rejected")

	// The member's request to ap, rejected, then ap deleted: null, so the
	// kernel is never handed an empty region code.
	asked, err := RequestNodeChange(ctx, db, proxy(1), []byte(`{"region":"ap"}`), now)
	require.NoError(t, err)
	_, err = RejectChange(ctx, db, asked.ID, "no", nil, now)
	require.NoError(t, err)
	require.Equal(t, "ap", requestOf().(map[string]any)["region"])
	require.NoError(t, DeleteRegion(ctx, db, ap.ID))
	require.Nil(t, requestOf())
}
