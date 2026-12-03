package meshregion

import (
	"context"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestRegionUnmanagedPeerAddresses(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	cn := region(t, db, "cn", "10.150.0.0/24")
	eu := region(t, db, "eu", "10.152.0.0/24")
	_, err := AddNode(ctx, db, cn.ID, proxy(1), true, now)
	require.NoError(t, err)
	_, err = AddNode(ctx, db, cn.ID, proxy(2), false, now)
	require.NoError(t, err)
	_, err = AddNode(ctx, db, eu.ID, proxy(3), false, now)
	require.NoError(t, err)
	poolDevice, err := CreateDevice(ctx, db, cn.ID, DeviceInput{Hostname: "laptop"}, now)
	require.NoError(t, err)
	require.Equal(t, "10.150.0.128", *poolDevice.Address)
	issued, err := CreateEnrollment(ctx, db, EnrollmentInput{RegionID: cn.ID, Hostname: "router", Role: RoleFull, Address: "10.150.0.9"}, nil, now)
	require.NoError(t, err)
	_, err = Enroll(ctx, db, EnrollRequest{Features: meshFeatures, Token: issued.Token, DeviceKey: laptopKey}, now)
	require.NoError(t, err)

	payload := `{"networks":[{"id":"cn","running":true,"address":"10.150.0.1/24","peers":[
		{"address":"10.150.0.2"},
		{"address":"10.150.0.9"},
		{"address":"10.150.0.128"},
		{"address":"10.150.0.10"},
		{"address":"10.150.0.10/24"},
		{"address":"10.150.0.11/bad"},
		{"address":"10.152.0.2"},
		{}
	]},{"id":"eu","running":true,"peers":[{"address":"10.152.0.10"}]},
	{"id":"old","running":true,"peers":[{"address":"10.150.0.11"}]},
	{"id":"legacy-local","running":true,"peers":[{"address":"10.150.0.12"}]}]}`
	reported := now.Add(time.Minute)
	require.NoError(t, RecordStatus(ctx, db, proxy(1), []byte(payload), reported, reported))

	read := func(at time.Time) (MemberView, MemberView) {
		t.Helper()
		regions, err := List(ctx, db.Session(&gorm.Session{NowFunc: func() time.Time { return at }}))
		require.NoError(t, err)
		require.Len(t, regions, 2)
		require.Equal(t, cn.ID, regions[0].ID)
		require.Equal(t, eu.ID, regions[1].ID)
		require.Equal(t, "proxy-1", regions[0].Members[0].NodeRef)
		require.Equal(t, "proxy-1", regions[1].Members[1].NodeRef)
		return regions[0].Members[0], regions[1].Members[1]
	}
	home, boundary := read(reported.Add(statusFresh))
	require.Equal(t, []string{"10.150.0.10"}, home.UnmanagedPeerAddresses)
	require.Contains(t, home.Warnings, WarningAddressUnmanaged)
	require.Equal(t, []string{"10.152.0.10"}, boundary.UnmanagedPeerAddresses)
	require.Equal(t, payload, string(home.Status))

	// A current allocation clears the warning from the same report. Removing
	// one leaves the observed address unmanaged until it is assigned again.
	issued, err = CreateEnrollment(ctx, db, EnrollmentInput{RegionID: cn.ID, Hostname: "second", Role: RoleFull, Address: "10.150.0.10"}, nil, reported)
	require.NoError(t, err)
	home, _ = read(reported)
	require.Equal(t, []string{"10.150.0.10"}, home.UnmanagedPeerAddresses, "an unused credential is only a reservation")
	_, err = Enroll(ctx, db, EnrollRequest{Features: meshFeatures, Token: issued.Token, DeviceKey: "second-router-device-key"}, reported)
	require.NoError(t, err)
	home, _ = read(reported)
	require.Empty(t, home.UnmanagedPeerAddresses)
	require.NotContains(t, home.Warnings, WarningAddressUnmanaged)
	require.NoError(t, DeleteDevice(ctx, db, poolDevice.ID, reported))
	home, _ = read(reported)
	require.Equal(t, []string{"10.150.0.128"}, home.UnmanagedPeerAddresses)
	reassigned, err := CreateDevice(ctx, db, cn.ID, DeviceInput{Hostname: "tablet"}, reported)
	require.NoError(t, err)
	require.Equal(t, poolDevice.Address, reassigned.Address)
	home, _ = read(reported)
	require.Empty(t, home.UnmanagedPeerAddresses)
	require.NotContains(t, home.Warnings, WarningAddressUnmanaged)
	home, boundary = read(reported.Add(statusFresh + time.Second))
	require.Empty(t, home.UnmanagedPeerAddresses)
	require.Empty(t, boundary.UnmanagedPeerAddresses)
	require.NotContains(t, boundary.Warnings, WarningAddressUnmanaged)
}

func TestUnmanagedPeerAddressesRequiresLiveRegionalNetwork(t *testing.T) {
	region := model.MeshRegion{Code: "cn", CIDR: "10.150.0.0/24", Enabled: true}
	peer := `"peers":[{"address":"10.150.0.9"}]`
	for name, payload := range map[string]string{
		"held":         `{"held":true,"networks":[{"id":"cn","running":true,` + peer + `}]}`,
		"stopped":      `{"networks":[{"id":"cn","running":false,` + peer + `}]}`,
		"local":        `{"networks":[{"id":"legacy-local","running":true,` + peer + `}]}`,
		"declared old": `{"networks":[{"id":"cn","kind":"legacy","running":true,` + peer + `}]}`,
		"duplicate":    `{"networks":[{"id":"cn","running":true,` + peer + `},{"id":"cn","running":false}]}`,
		"malformed":    `{"networks":[{"id":"cn","running":true,"peers":3}]}`,
		"missing":      `{"networks":[{"id":"cn","running":true}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			require.Empty(t, unmanagedPeerAddresses(model.MeshStatus{Payload: payload, ReceivedAt: now}, region, nil, now))
		})
	}
	payload := `{"networks":[{"id":"cn","kind":"managed","running":true,` + peer + `}]}`
	require.Empty(t, unmanagedPeerAddresses(model.MeshStatus{Payload: payload}, region, nil, now))
	status := model.MeshStatus{Payload: payload, ReceivedAt: now}
	require.Equal(t, []string{"10.150.0.9"}, unmanagedPeerAddresses(status, region, nil, now))
	region.Enabled = false
	require.Empty(t, unmanagedPeerAddresses(status, region, nil, now))
}

func TestEnrolledDeviceUnmanagedPeerAddresses(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	cn := region(t, db, "cn", "10.150.0.0/24")
	member, err := AddNode(ctx, db, cn.ID, proxy(1), false, now)
	require.NoError(t, err)
	require.Equal(t, "10.150.0.1", member.Address)
	issued, err := CreateEnrollment(ctx, db, EnrollmentInput{RegionID: cn.ID, Hostname: "laptop"}, nil, now)
	require.NoError(t, err)
	enrolled, err := Enroll(ctx, db, EnrollRequest{Features: meshFeatures, Token: issued.Token, DeviceKey: laptopKey}, now)
	require.NoError(t, err)
	device, err := Authenticate(ctx, db, enrolled.DeviceToken, now)
	require.NoError(t, err)
	payload := `{"networks":[{"id":"cn","running":true,"peers":[{"address":"10.150.0.1"},{"address":"10.150.0.10"}]}]}`
	require.NoError(t, RecordDeviceStatus(ctx, db, device, enrolled.DeviceToken, []byte(payload), now))
	views, err := Devices(ctx, db, cn.ID, now)
	require.NoError(t, err)
	require.Len(t, views, 1)
	require.Equal(t, payload, string(views[0].Status))
	require.Equal(t, []string{"10.150.0.10"}, views[0].UnmanagedPeerAddresses)
	require.Contains(t, views[0].Warnings, WarningAddressUnmanaged)

	views, err = Devices(ctx, db, 0, now.Add(statusFresh+time.Second))
	require.NoError(t, err)
	require.Empty(t, views[0].UnmanagedPeerAddresses)
	require.NotContains(t, views[0].Warnings, WarningAddressUnmanaged)

	require.NoError(t, RevokeDevice(ctx, db, device.ID))
	views, err = Devices(ctx, db, 0, now)
	require.NoError(t, err)
	require.False(t, views[0].Enrolled)
	require.NotContains(t, views[0].Warnings, WarningAddressUnmanaged)
}
