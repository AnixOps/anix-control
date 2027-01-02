package meshnative

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"net/netip"
	"slices"
	"strconv"

	"github.com/AnixOps/anix-control/v5/internal/model"
	"gorm.io/gorm"
)

// What the device routes read (agent-contract.md section 7.5). Everything
// answers a member of the network only; who asks comes from the
// authentication, never from the request.

// ErrNoObject: the network has no graph yet, or no such page.
var ErrNoObject = errors.New("mesh native: no such graph object")

// DeviceNetwork answers the network networkHex for the authenticated device
// deviceID: the network of the device's region, while it is not off, if the
// device is enrolled and has an address. A device whose user withdrew consent
// is no member (it may only consent again or withdraw again), unless
// withdrawn allows it. Everything else is ErrNoNetwork, without saying why.
func DeviceNetwork(ctx context.Context, db *gorm.DB, networkHex string, deviceID uint, withdrawn bool) (model.MeshNativeNetwork, error) {
	if !isHex(networkHex, 32) {
		return model.MeshNativeNetwork{}, ErrNoNetwork
	}
	return deviceNetwork(db.WithContext(ctx), deviceID, withdrawn, "network_id = ?", networkHex)
}

// isHex reports size hexadecimal digits. A path value is checked before the
// query: PostgreSQL fails on text that is not valid, which is no such object
// and not a database error.
func isHex(value string, size int) bool {
	_, err := hex.DecodeString(value)
	return err == nil && len(value) == size
}

func deviceNetwork(db *gorm.DB, deviceID uint, withdrawn bool, where string, value any) (model.MeshNativeNetwork, error) {
	var none model.MeshNativeNetwork
	var devices []model.MeshDevice
	if err := db.Where("id = ? AND address IS NOT NULL AND id IN (?)", deviceID,
		db.Model(&model.MeshDeviceToken{}).Select("device_id")).Limit(1).Find(&devices).Error; err != nil {
		return none, err
	}
	if len(devices) == 0 {
		return none, ErrNoNetwork
	}
	if address, err := netip.ParseAddr(*devices[0].Address); err != nil || !address.Is4() {
		return none, ErrNoNetwork
	}
	var networks []model.MeshNativeNetwork
	if err := db.Where(where, value).Where("region_id = ? AND state IN ?", devices[0].RegionID, publishedStates).
		Limit(1).Find(&networks).Error; err != nil {
		return none, err
	}
	if len(networks) == 0 {
		return none, ErrNoNetwork
	}
	if !withdrawn {
		var count int64
		if err := db.Model(&model.MeshNativeNode{}).Where("native_id = ? AND member_ref = ? AND consent = ?",
			networks[0].ID, DeviceMember(deviceID), model.MeshNativeConsentWithdrawn).Count(&count).Error; err != nil {
			return none, err
		}
		if count > 0 {
			return none, ErrNoNetwork
		}
	}
	return networks[0], nil
}

// DeviceGraphNotice answers "<network_id>=<version>" for the network of the
// device's region, "" when it has none with a published graph. A device is in
// one region, so there is one pair at most.
func DeviceGraphNotice(ctx context.Context, db *gorm.DB, deviceID uint) (string, error) {
	db = db.WithContext(ctx)
	var devices []model.MeshDevice
	if err := db.Select("region_id").Where("id = ?", deviceID).Limit(1).Find(&devices).Error; err != nil || len(devices) == 0 {
		return "", err
	}
	network, err := deviceNetwork(db, deviceID, false, "region_id = ?", devices[0].RegionID)
	if errors.Is(err, ErrNoNetwork) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	graph, err := latestGraph(db.Omit("manifest"), network.ID)
	if errors.Is(err, ErrNoObject) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return network.NetworkID + "=" + strconv.FormatUint(graph.Version, 10), nil
}

func latestGraph(db *gorm.DB, nativeID uint) (model.MeshNativeGraph, error) {
	var graphs []model.MeshNativeGraph
	if err := db.Where("native_id = ?", nativeID).Order("version DESC").Limit(1).Find(&graphs).Error; err != nil {
		return model.MeshNativeGraph{}, err
	}
	if len(graphs) == 0 {
		return model.MeshNativeGraph{}, ErrNoObject
	}
	return graphs[0], nil
}

// GraphHead answers the 40 byte head of the network's latest graph: the
// version (u64 little endian) and the manifest hash.
func GraphHead(ctx context.Context, db *gorm.DB, nativeID uint) ([]byte, error) {
	graph, err := latestGraph(db.WithContext(ctx).Omit("manifest"), nativeID)
	if err != nil {
		return nil, err
	}
	hash, err := hex.DecodeString(graph.ManifestHash)
	if err != nil || len(hash) != 32 {
		return nil, errors.New("mesh native: a stored manifest hash is malformed")
	}
	return slices.Concat(binary.LittleEndian.AppendUint64(nil, graph.Version), hash), nil
}

// GraphManifest answers the signed manifest of the latest graph and its hash.
func GraphManifest(ctx context.Context, db *gorm.DB, nativeID uint) ([]byte, string, error) {
	graph, err := latestGraph(db.WithContext(ctx), nativeID)
	if err != nil {
		return nil, "", err
	}
	return graph.Manifest, graph.ManifestHash, nil
}

// GraphPage answers a page of the network that a stored graph version lists.
func GraphPage(ctx context.Context, db *gorm.DB, nativeID uint, hash string) ([]byte, error) {
	if !isHex(hash, 64) {
		return nil, ErrNoObject
	}
	var pages []model.MeshNativePage
	if err := db.WithContext(ctx).Where("native_id = ? AND hash = ?", nativeID, hash).Limit(1).Find(&pages).Error; err != nil {
		return nil, err
	}
	if len(pages) == 0 {
		return nil, ErrNoObject
	}
	return pages[0].Data, nil
}
