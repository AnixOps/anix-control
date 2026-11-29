package meshregion

import (
	"context"
	"testing"

	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setServerOS(t *testing.T, db *gorm.DB, id uint, value any) {
	t.Helper()
	require.NoError(t, db.Model(&model.Node{}).Where("id = ?", id).Update("server_os", value).Error)
}

func windowsMesh(t *testing.T) (*gorm.DB, model.MeshRegion) {
	t.Helper()
	db := openDB(t)
	cn := region(t, db, "cn", "10.150.0.0/16")
	for _, id := range []uint32{1, 2, 3} {
		_, err := AddNode(context.Background(), db, cn.ID, proxy(id), false, now)
		require.NoError(t, err)
	}
	return db, cn
}

func TestHostGroupRefusesWindowsGateway(t *testing.T) {
	db, _ := windowsMesh(t)
	ctx := context.Background()
	setServerOS(t, db, 1, "windows/amd64")

	_, err := CreateHostGroup(ctx, db, HostGroupInput{Name: "vms", Gateway: "proxy-1"}, now)
	require.ErrorIs(t, err, ErrGatewayWindows)
	require.ErrorIs(t, err, ErrInvalid)
	_, err = CreateHostGroup(ctx, db, HostGroupInput{Name: "vms", Gateway: "proxy-2", Standby: "proxy-1"}, now)
	require.ErrorIs(t, err, ErrGatewayWindows, "a Windows standby is refused too")
	var count int64
	require.NoError(t, db.Model(&model.MeshHostGroup{}).Count(&count).Error)
	require.Zero(t, count, "nothing is created")

	// Unknown or empty OS stays allowed; macOS too.
	setServerOS(t, db, 1, nil)
	setServerOS(t, db, 2, "")
	setServerOS(t, db, 3, "darwin/arm64")
	_, err = CreateHostGroup(ctx, db, HostGroupInput{Name: "a", Gateway: "proxy-1", Standby: "proxy-2"}, now)
	require.NoError(t, err)
	_, err = CreateHostGroup(ctx, db, HostGroupInput{Name: "b", Gateway: "proxy-3"}, now)
	require.NoError(t, err)
}

func TestHostGroupUpdateRefusesWindowsAndRollsBack(t *testing.T) {
	db, _ := windowsMesh(t)
	ctx := context.Background()
	group, err := CreateHostGroup(ctx, db, HostGroupInput{Name: "vms", Gateway: "proxy-1", Standby: "proxy-2"}, now)
	require.NoError(t, err)
	setServerOS(t, db, 3, "Windows/amd64")

	_, err = UpdateHostGroup(ctx, db, group.ID, HostGroupInput{Name: "renamed", Gateway: "proxy-3", Standby: "proxy-2"}, now)
	require.ErrorIs(t, err, ErrGatewayWindows)
	_, err = UpdateHostGroup(ctx, db, group.ID, HostGroupInput{Name: "renamed", Gateway: "proxy-1", Standby: "proxy-3"}, now)
	require.ErrorIs(t, err, ErrGatewayWindows)

	var stored model.MeshHostGroup
	require.NoError(t, db.First(&stored, group.ID).Error)
	require.Equal(t, "vms", stored.Name)
	require.Equal(t, "proxy-1", stored.GatewayRef)
	require.Equal(t, "proxy-2", *stored.StandbyRef)
}

func TestHostGroupListWarnsOfStoredWindowsGateway(t *testing.T) {
	db, _ := windowsMesh(t)
	ctx := context.Background()
	gatewayRow, err := CreateHostGroup(ctx, db, HostGroupInput{Name: "gw", Gateway: "proxy-1"}, now)
	require.NoError(t, err)
	standbyRow, err := CreateHostGroup(ctx, db, HostGroupInput{Name: "sb", Gateway: "proxy-2", Standby: "proxy-3"}, now)
	require.NoError(t, err)
	okRow, err := CreateHostGroup(ctx, db, HostGroupInput{Name: "ok", Gateway: "proxy-2"}, now)
	require.NoError(t, err)

	// The nodes become Windows after the groups exist: the rows stay.
	setServerOS(t, db, 1, "windows/amd64")
	setServerOS(t, db, 3, "windows/arm64")
	groups, err := HostGroups(ctx, db)
	require.NoError(t, err)
	warnings := map[uint][]string{}
	for _, group := range groups {
		warnings[group.ID] = group.Warnings
	}
	require.Equal(t, []string{WarningGatewayWindows}, warnings[gatewayRow.ID])
	require.Equal(t, []string{WarningGatewayWindows}, warnings[standbyRow.ID])
	require.Empty(t, warnings[okRow.ID])

	// A report of another platform wins over the recorded one.
	require.NoError(t, RecordStatus(ctx, db, proxy(1), []byte(`{"networks":[],"platform":"linux"}`), now, now))
	groups, err = HostGroups(ctx, db)
	require.NoError(t, err)
	for _, group := range groups {
		if group.ID == gatewayRow.ID {
			require.Empty(t, group.Warnings)
		}
	}
}
