package meshregion

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/meshsecret"
	"github.com/AnixOps/anix-control/v5/internal/meshsecret/meshsecrettest"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// storedRegion reads a region row and its old plaintext column.
func storedRegion(t *testing.T, db *gorm.DB, id uint) (model.MeshRegion, string) {
	t.Helper()
	var row model.MeshRegion
	require.NoError(t, db.First(&row, id).Error)
	var column string
	require.NoError(t, db.Raw("SELECT secret FROM v5_mesh_region WHERE id = ?", id).Scan(&column).Error)
	return row, column
}

// A region's network key is sealed when it is created, filled in or
// rotated, with the row id as additional data; the old plaintext column is
// never written.
func TestRegionNetworkKeyIsSealed(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	cn := region(t, db, "cn", "10.150.0.0/16")
	eu := region(t, db, "eu", "10.152.0.0/16")
	for _, created := range []model.MeshRegion{cn, eu} {
		row, column := storedRegion(t, db, created.ID)
		assert.Empty(t, column, "created")
		assert.Empty(t, row.PlainSecret)
		assert.True(t, strings.HasPrefix(row.SecretSealed, "v1:"), row.SecretSealed)
		plain, err := openRegionSecret(row)
		require.NoError(t, err)
		assert.NotEmpty(t, plain)
		assert.NotContains(t, row.SecretSealed, plain)
	}

	// The sealed value of one row copied to another does not open there.
	cnRow, _ := storedRegion(t, db, cn.ID)
	require.NoError(t, db.Model(&model.MeshRegion{}).Where("id = ?", eu.ID).Update("secret_sealed", cnRow.SecretSealed).Error)
	swapped, _ := storedRegion(t, db, eu.ID)
	_, err := openRegionSecret(swapped)
	require.ErrorIs(t, err, meshsecret.ErrUnseal)
	require.Error(t, checkRegionSecret(swapped))
	assert.NotContains(t, err.Error(), cnRow.SecretSealed)
	// ... and the region is marked in the list.
	regions, err := List(ctx, db)
	require.NoError(t, err)
	require.Len(t, regions, 2)
	assert.NotContains(t, regions[0].Warnings, WarningSecretUnavailable)
	assert.Contains(t, regions[1].Warnings, WarningSecretUnavailable)

	// A region without a key (a seeded one) gets one when it is updated.
	require.NoError(t, db.Model(&model.MeshRegion{}).Where("id = ?", eu.ID).Update("secret_sealed", "").Error)
	empty, _ := storedRegion(t, db, eu.ID)
	_, err = openRegionSecret(empty)
	require.Error(t, err)
	filled, err := UpdateRegion(ctx, db, eu.ID, RegionInput{Code: "eu", Name: "eu", CIDR: "10.152.0.0/16", Enabled: true}, now)
	require.NoError(t, err)
	row, column := storedRegion(t, db, eu.ID)
	assert.Equal(t, filled.SecretSealed, row.SecretSealed)
	assert.Empty(t, column)
	filledKey, err := openRegionSecret(row)
	require.NoError(t, err)
	assert.NotEmpty(t, filledKey)
	// An update that finds a key keeps its sealed value.
	_, err = UpdateRegion(ctx, db, eu.ID, RegionInput{Code: "eu", Name: "Europe", CIDR: "10.152.0.0/16", Enabled: true}, now)
	require.NoError(t, err)
	again, _ := storedRegion(t, db, eu.ID)
	assert.Equal(t, row.SecretSealed, again.SecretSealed)

	// A rotation seals a new key.
	require.NoError(t, RotateRegionSecret(ctx, db, eu.ID, now))
	rotated, column := storedRegion(t, db, eu.ID)
	assert.NotEqual(t, row.SecretSealed, rotated.SecretSealed)
	assert.Empty(t, column)
	rotatedKey, err := openRegionSecret(rotated)
	require.NoError(t, err)
	assert.NotEqual(t, filledKey, rotatedKey)
}

// Without a usable root key a region is neither created nor given a key nor
// rotated, and the error says what to configure, not any key.
func TestRegionNetworkKeyNeedsTheRootKey(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	cn := region(t, db, "cn", "10.150.0.0/16")
	before, _ := storedRegion(t, db, cn.ID)
	plain, err := openRegionSecret(before)
	require.NoError(t, err)

	for _, kek := range []string{"", "not a key"} {
		useTestKEK(t, kek)
		_, err := CreateRegion(ctx, db, RegionInput{Code: "eu", Name: "eu", CIDR: "10.152.0.0/16", Enabled: true}, now)
		require.ErrorIs(t, err, ErrInvalid, kek)
		require.Contains(t, err.Error(), "ca_kek")
		var count int64
		require.NoError(t, db.Model(&model.MeshRegion{}).Where("code = ?", "eu").Count(&count).Error)
		require.Zero(t, count, "nothing was created: %q", kek)

		require.ErrorIs(t, RotateRegionSecret(ctx, db, cn.ID, now), ErrInvalid, kek)
		after, _ := storedRegion(t, db, cn.ID)
		require.Equal(t, before.SecretSealed, after.SecretSealed, "the key stays")
		require.NoError(t, db.Model(&model.MeshRegion{}).Where("id = ?", cn.ID).Update("secret_sealed", "").Error)
		_, err = UpdateRegion(ctx, db, cn.ID, RegionInput{Code: "cn", Name: "cn", CIDR: "10.150.0.0/16", Enabled: true}, now)
		require.ErrorIs(t, err, ErrInvalid, kek)
		require.NoError(t, db.Model(&model.MeshRegion{}).Where("id = ?", cn.ID).Update("secret_sealed", before.SecretSealed).Error)
		require.NotContains(t, err.Error(), plain)
	}
}

// A region whose key does not open holds the node's whole mesh configuration
// (no item is dropped) and is delivered to no device, and what is logged
// holds no key.
func TestRegionWithoutItsKeyHoldsTheNodeConfiguration(t *testing.T) {
	var logged bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })

	db := openDB(t)
	ctx := context.Background()
	cn := region(t, db, "cn", "10.150.0.0/16")
	_, err := AddNode(ctx, db, cn.ID, proxy(1), false, now)
	require.NoError(t, err)
	device, err := CreateDevice(ctx, db, cn.ID, DeviceInput{Hostname: "tablet"}, now)
	require.NoError(t, err)
	row, _ := storedRegion(t, db, cn.ID)
	plain, err := openRegionSecret(row)
	require.NoError(t, err)

	member, err := NodeMember(db, proxy(1))
	require.NoError(t, err)
	networks := member["networks"].([]map[string]any)
	require.Len(t, networks, 1)
	assert.Equal(t, regionSecretReference(row), networks[0]["secret"], "the node's document holds a reference")
	assert.NotContains(t, networks[0]["secret"], plain)
	config, err := DeviceConfig(ctx, db, device, meshFeatures, now)
	require.NoError(t, err)
	deviceNetworks := config["networks"].([]map[string]any)
	require.Len(t, deviceNetworks, 1)
	assert.Equal(t, plain, deviceNetworks[0]["secret"], "a device reads the key itself")

	for _, kek := range []string{meshsecrettest.Other, ""} {
		useTestKEK(t, kek)
		member, err = NodeMember(db, proxy(1))
		require.ErrorIs(t, err, ErrConfigHeld, "the node's configuration is held, not emptied")
		assert.Nil(t, member)
		assert.NotContains(t, err.Error(), plain)
		config, err = DeviceConfig(ctx, db, device, meshFeatures, now)
		require.ErrorIs(t, err, ErrConfigHeld, "the device's read is held, not emptied")
		assert.Nil(t, config, "no configuration, and so no empty networks")
		assert.NotContains(t, err.Error(), plain)
		regions, err := List(ctx, db)
		require.NoError(t, err)
		assert.Contains(t, regions[0].Warnings, WarningSecretUnavailable)
		require.Len(t, regions[0].Members, 1)
		assert.Contains(t, regions[0].Members[0].Warnings, WarningMeshConfigHeld)
	}
	assert.Contains(t, logged.String(), "the node's mesh configuration is held")
	assert.NotContains(t, logged.String(), plain)
	assert.NotContains(t, logged.String(), row.SecretSealed)
}

// A disabled region and one never given a key need no key and raise no warning.
func TestRegionWithoutKeyWarnsOnlyWhenEnabled(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	off, err := CreateRegion(ctx, db, RegionInput{Code: "off", Name: "off", CIDR: "10.150.0.0/16"}, now)
	require.NoError(t, err)
	require.NoError(t, db.Model(&model.MeshRegion{}).Where("id = ?", off.ID).Update("secret_sealed", "").Error)
	regions, err := List(ctx, db)
	require.NoError(t, err)
	assert.NotContains(t, regions[0].Warnings, WarningSecretUnavailable)
	require.NoError(t, db.Model(&model.MeshRegion{}).Where("id = ?", off.ID).Update("enabled", true).Error)
	regions, err = List(ctx, db)
	require.NoError(t, err)
	assert.Contains(t, regions[0].Warnings, WarningSecretUnavailable)
}

// A node whose report lists mesh_hold gets the held member when a network
// key cannot be unsealed: {"hold": true} and the region object, never
// "networks" (not even an empty list). A node without the feature gets
// ErrConfigHeld, and one whose report says held is marked in the list.
func TestNodeMemberHoldIsSentOnlyToANodeThatHonoursIt(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	cn := region(t, db, "cn", "10.150.0.0/16")
	_, err := AddNode(ctx, db, cn.ID, proxy(1), false, now)
	require.NoError(t, err)
	row, _ := storedRegion(t, db, cn.ID)
	plain, err := openRegionSecret(row)
	require.NoError(t, err)
	useTestKEK(t, meshsecrettest.Other)

	_, err = NodeMember(db, proxy(1))
	require.ErrorIs(t, err, ErrConfigHeld, "no report yet: no feature")
	report := func(payload string) {
		require.NoError(t, RecordStatus(ctx, db, proxy(1), []byte(payload), now, now))
	}
	report(`{"features":["mesh","mesh_legacy_keep"],"networks":[{"id":"cn","running":true}]}`)
	_, err = NodeMember(db, proxy(1))
	require.ErrorIs(t, err, ErrConfigHeld, "an Agent without mesh_hold ignores the flag")

	report(`{"features":["mesh","mesh_hold"],"networks":[{"id":"cn","running":true}]}`)
	member, err := NodeMember(db, proxy(1))
	require.NoError(t, err)
	assert.Equal(t, true, member["hold"])
	assert.Contains(t, member, "region")
	assert.NotContains(t, member, "networks")
	encoded, err := json.Marshal(member)
	require.NoError(t, err)
	assert.NotContains(t, string(encoded), plain)
	assert.NotContains(t, string(encoded), row.SecretSealed)
	assert.Equal(t, "cn", member["region"].(map[string]any)["current"], "the home region object is kept")

	// The key opens again: the networks are back and there is no hold.
	useTestKEK(t, meshsecrettest.KEK)
	member, err = NodeMember(db, proxy(1))
	require.NoError(t, err)
	assert.NotContains(t, member, "hold")
	assert.Len(t, member["networks"], 1)

	// An Agent that reports held is marked in the list.
	report(`{"held":true,"features":["mesh","mesh_hold"],"networks":[{"id":"cn","running":true}]}`)
	regions, err := List(ctx, db)
	require.NoError(t, err)
	require.Len(t, regions[0].Members, 1)
	assert.Contains(t, regions[0].Members[0].Warnings, WarningMeshHeld)
	report(`{"features":["mesh","mesh_hold"],"networks":[{"id":"cn","running":true}]}`)
	regions, err = List(ctx, db)
	require.NoError(t, err)
	assert.NotContains(t, regions[0].Members[0].Warnings, WarningMeshHeld)
}

// A region whose key does not open holds a device's enrollment: the answer
// is ErrConfigHeld, the credential is not used up, no device or token is
// written, and the same credential enrolls once the key opens. Nothing
// secret is in the error or the log.
func TestEnrollmentHeldDoesNotUseTheCredential(t *testing.T) {
	var logged bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })

	db := openDB(t)
	ctx := context.Background()
	cn := region(t, db, "cn", "10.150.0.0/16")
	row, _ := storedRegion(t, db, cn.ID)
	plain, err := openRegionSecret(row)
	require.NoError(t, err)
	issued, err := CreateEnrollment(ctx, db, EnrollmentInput{RegionID: cn.ID, Hostname: "laptop"}, nil, now)
	require.NoError(t, err)

	useTestKEK(t, meshsecrettest.Other)
	request := EnrollRequest{Features: meshFeatures, Token: issued.Token, DeviceKey: laptopKey}
	// Twice: the second try finds the credential as the first left it.
	for range 2 {
		enrolled, err := Enroll(ctx, db, request, now)
		require.ErrorIs(t, err, ErrConfigHeld)
		require.NotErrorIs(t, err, ErrUnauthorized)
		assert.Empty(t, enrolled.DeviceToken)
		assert.NotContains(t, err.Error(), plain)
		assert.NotContains(t, err.Error(), row.SecretSealed)
	}
	var credentials []model.MeshEnrollment
	require.NoError(t, db.Find(&credentials).Error)
	require.Len(t, credentials, 1)
	assert.Nil(t, credentials[0].UsedAt, "the credential is not used up")
	assert.Nil(t, credentials[0].DeviceID)
	var devices, tokens int64
	require.NoError(t, db.Model(&model.MeshDevice{}).Count(&devices).Error)
	require.NoError(t, db.Model(&model.MeshDeviceToken{}).Count(&tokens).Error)
	assert.Zero(t, devices, "no device is left behind")
	assert.Zero(t, tokens)
	assert.NotContains(t, logged.String(), plain)
	assert.NotContains(t, logged.String(), row.SecretSealed)
	assert.NotContains(t, logged.String(), issued.Token)

	// The key opens again: the same credential enrolls, as it always did.
	useTestKEK(t, meshsecrettest.KEK)
	enrolled, err := Enroll(ctx, db, request, now.Add(time.Hour))
	require.NoError(t, err)
	assert.NotEmpty(t, enrolled.DeviceToken)
	networks := enrolled.Config["networks"].([]map[string]any)
	require.Len(t, networks, 1)
	assert.Equal(t, plain, networks[0]["secret"])
	require.NoError(t, db.Find(&credentials).Error)
	require.NotNil(t, credentials[0].UsedAt)
}
