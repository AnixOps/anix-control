package meshnative

import (
	"cmp"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/meshnative/wire"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"gorm.io/gorm"
)

// NameSource answers the intranet names of the members in the region code, by
// virtual address. internal/meshregion, which owns the names and imports this
// package, sets it.
var NameSource func(ctx context.Context, db *gorm.DB, regionCode string) (map[string]string, error)

const (
	maxDirectoryRegions = 32
	maxMembers          = 4096
	maxRules            = 512
	maxNames            = 4096
	maxRegionBorders    = 8
	maxRelayHints       = 256
	maxRulePrefixes     = 4
)

// content is a graph without its version and times, and what publishing it
// changes in the tables.
type content struct {
	graph wire.Graph
	// listed are the certificate rows the graph lists for the first time.
	listed []uint
	// revocations and suspensions are the rows this version lists first.
	revocations []uint
	suspensions []uint
}

// urgent reports a revocation or suspension no version carries yet: those are
// published at once (section 11.3).
func (c *content) urgent() bool { return len(c.revocations) > 0 || len(c.suspensions) > 0 }

// liveCertificates are the certificates of the network that have not expired,
// oldest generation first, without their bytes.
func liveCertificates(tx *gorm.DB, nativeID uint, now time.Time) ([]model.MeshNativeCertificate, error) {
	var rows []model.MeshNativeCertificate
	err := tx.Omit("certificate").Where("native_id = ? AND not_after > ?", nativeID, now.Add(-clockSkew)).
		Order("node_id ASC, generation ASC").Find(&rows).Error
	return rows, err
}

func latestCertificates(certificates []model.MeshNativeCertificate) map[uint32]model.MeshNativeCertificate {
	latest := map[uint32]model.MeshNativeCertificate{}
	for _, c := range certificates {
		if c.Generation >= latest[c.NodeID].Generation {
			latest[c.NodeID] = c
		}
	}
	return latest
}

// transition is an old certificate a graph keeps acceptable beside the
// current one (section 2.6).
type transition struct{ previous, current model.MeshNativeCertificate }

func (t transition) rotation() bool {
	return t.previous.StaticPublic != t.current.StaticPublic || t.previous.SignPublic != t.current.SignPublic
}

// transitionEntries answers the old certificates that some node may still
// expect: listed once, of the same authorization as the current one, not
// revoked, and either not yet replaced in a graph or replaced so recently that
// the last graph listing them is valid, or expired less than an hour ago.
func transitionEntries(tx *gorm.DB, nativeID uint, certificates []model.MeshNativeCertificate, latest map[uint32]model.MeshNativeCertificate, now time.Time) ([]transition, error) {
	var graphs []model.MeshNativeGraph
	if err := tx.Omit("manifest").Where("native_id = ?", nativeID).Order("version ASC").Find(&graphs).Error; err != nil {
		return nil, err
	}
	minimum, err := minimumGenerations(tx, nativeID)
	if err != nil {
		return nil, err
	}
	// successor is the graph version that first listed a later certificate of
	// the node than the one at index, 0 while none does. The certificates are
	// sorted by node and generation.
	successor := func(index int) uint64 {
		version := uint64(0)
		for _, c := range certificates[index+1:] {
			if c.NodeID != certificates[index].NodeID {
				break
			}
			if c.GraphVersion > 0 && (version == 0 || c.GraphVersion < version) {
				version = c.GraphVersion
			}
		}
		return version
	}
	var entries []transition
	for i, previous := range certificates {
		current, ok := latest[previous.NodeID]
		if !ok || previous.Generation >= current.Generation || previous.GraphVersion == 0 ||
			previous.AuthHash != current.AuthHash || previous.Generation < minimum[previous.NodeID] {
			continue
		}
		if version := successor(i); version > 0 {
			index, _ := slices.BinarySearchFunc(graphs, version, func(g model.MeshNativeGraph, v uint64) int { return cmp.Compare(g.Version, v) })
			if index == 0 || now.After(graphs[index-1].ValidUntil.Add(transitionGrace)) {
				continue
			}
		}
		entries = append(entries, transition{previous: previous, current: current})
	}
	return entries, nil
}

// revokeDeparted revokes the certificates of every node that is no member any
// more (removed, moved, its token revoked, consent withdrawn) or whose identity
// was reset, so that the peers refuse them without the new member pages too
// (sections 2.7 and 13.9). A departed member's identity is reset: if it comes
// back it enrolls with new keys, never with those of a device that was lost.
func revokeDeparted(tx *gorm.DB, network model.MeshNativeNetwork, profiles map[string]profile, now time.Time) error {
	var nodes []model.MeshNativeNode
	if err := tx.Where("native_id = ? AND generation > 0", network.ID).Order("node_id ASC").Find(&nodes).Error; err != nil {
		return err
	}
	certificates, err := liveCertificates(tx, network.ID, now)
	if err != nil {
		return err
	}
	latest := latestCertificates(certificates)
	for _, node := range nodes {
		if _, member := profiles[node.MemberRef]; member && node.SignPublic != nil {
			continue
		}
		if node.SignPublic != nil {
			if err := tx.Model(&model.MeshNativeNode{}).Where("id = ?", node.ID).
				Updates(map[string]any{"instance_id": nil, "static_public": nil, "sign_public": nil, "updated_at": now}).Error; err != nil {
				return err
			}
		}
		if _, live := latest[node.NodeID]; live && node.Generation < math.MaxUint32 {
			if err := revokeBelow(tx, network.ID, node.NodeID, node.Generation+1, now); err != nil {
				return err
			}
		}
	}
	return nil
}

// reissue signs a new certificate, with the same keys, for every member whose
// grant no longer matches its certificate, and revokes the old generations
// when something was taken away (section 2.6 item 7); so it does for every
// member after a restore (ApplyRestore), whose certificates since the backup
// the graph would not list. The members learn of it from the graph and fetch
// it.
func reissue(tx *gorm.DB, network model.MeshNativeNetwork, profiles map[string]profile, now time.Time) error {
	if network.State == model.MeshNativeStateDisabling {
		return nil
	}
	nodes, certificates, err := currentCertificates(tx, network.ID)
	if err != nil {
		return err
	}
	minimum, err := minimumGenerations(tx, network.ID)
	if err != nil {
		return err
	}
	var room func(nodeID uint32) bool
	for _, node := range nodes {
		p, member := profiles[node.MemberRef]
		row, issued := certificates[node.NodeID]
		if !member || !issued || minimum[node.NodeID] == math.MaxUint32 {
			continue
		}
		c, err := wire.DecodeCertificate(row.Certificate)
		if err != nil {
			return err
		}
		next := *c
		p.certificate(&next)
		restored := row.Generation < node.Generation
		// Retract revoked it for a grant that shrank and has grown back
		// since: no graph lists it, so the member needs a new one.
		revoked := row.Generation < minimum[node.NodeID]
		if !restored && !revoked && c.Role == next.Role && c.Caps == next.Caps && c.VAddr4 == next.VAddr4 &&
			slices.Equal(c.AllowedSources, next.AllowedSources) && slices.Equal(c.Advertise, next.Advertise) {
			continue
		}
		if node.Generation >= math.MaxUint32-generationAhead {
			continue
		}
		next.Generation = max(node.Generation+1, minimum[node.NodeID])
		revokeOlder := reduces(c, &next)
		if restored && !revokeOlder {
			if room == nil {
				if room, err = transitionRoom(tx, network.ID, now); err != nil {
					return err
				}
			}
			revokeOlder = !room(node.NodeID)
		}
		// An authorization change has no transition entry, so there is
		// always room for it.
		if err := storeCertificate(tx, network, node, next, storeOptions{revokeOlder: revokeOlder}, now); err != nil {
			return fmt.Errorf("mesh native: reissue for node %d: %w", node.NodeID, err)
		}
	}
	return nil
}

// transitionRoom answers a function that reports, and takes, room for one more
// renewal entry of a node in the next graph.
func transitionRoom(tx *gorm.DB, nativeID uint, now time.Time) (func(nodeID uint32) bool, error) {
	certificates, err := liveCertificates(tx, nativeID, now)
	if err != nil {
		return nil, err
	}
	entries, err := transitionEntries(tx, nativeID, certificates, latestCertificates(certificates), now)
	if err != nil {
		return nil, err
	}
	perNode, total := map[uint32]int{}, len(entries)
	for _, entry := range entries {
		perNode[entry.previous.NodeID]++
	}
	return func(nodeID uint32) bool {
		if perNode[nodeID] >= maxTransitionsPerNode || total >= maxRenewalEntries {
			return false
		}
		perNode[nodeID]++
		total++
		return true
	}, nil
}

// currentCertificates answers the nodes that hold keys and, by node id, each
// one's latest certificate.
func currentCertificates(tx *gorm.DB, nativeID uint) ([]model.MeshNativeNode, map[uint32]model.MeshNativeCertificate, error) {
	var nodes []model.MeshNativeNode
	if err := tx.Where("native_id = ? AND sign_public IS NOT NULL", nativeID).Order("node_id ASC").Find(&nodes).Error; err != nil {
		return nil, nil, err
	}
	var rows []model.MeshNativeCertificate
	table := model.MeshNativeCertificate{}.TableName()
	if err := tx.Table(table+" AS c").Select("c.*").
		Joins("JOIN "+model.MeshNativeNode{}.TableName()+" AS n ON n.native_id = c.native_id AND n.node_id = c.node_id").
		Where("c.native_id = ? AND n.sign_public IS NOT NULL", nativeID).
		Where("c.generation = (SELECT MAX(l.generation) FROM " + table + " AS l WHERE l.native_id = c.native_id AND l.node_id = c.node_id)").Find(&rows).Error; err != nil {
		return nil, nil, err
	}
	certificates := make(map[uint32]model.MeshNativeCertificate, len(rows))
	for _, row := range rows {
		certificates[row.NodeID] = row
	}
	return nodes, certificates, nil
}

// buildContent gathers the graph of the network as it is to be at version.
func buildContent(tx *gorm.DB, network model.MeshNativeNetwork, profiles map[string]profile, version uint64, now time.Time) (*content, error) {
	out := &content{graph: wire.Graph{ACL: wire.ACL{Rules: []wire.Rule{{Action: wire.ActionAllow}}}}}
	g := &out.graph
	var err error
	if g.NetworkID, err = networkID(network); err != nil {
		return nil, err
	}
	var caKeys []model.MeshNativeCAKey
	if err := tx.Where("native_id = ? AND retired_at IS NULL", network.ID).Order("key_id ASC").Find(&caKeys).Error; err != nil {
		return nil, err
	}
	for _, key := range caKeys {
		public, err := publicKey(key.PublicKey)
		if err != nil {
			return nil, err
		}
		g.CAKeys = append(g.CAKeys, wire.CAKey{ID: key.KeyID, Public: public[:], NotAfter: unix(key.NotAfter)})
	}
	var region model.MeshRegion
	if err := tx.Take(&region, network.RegionID).Error; err != nil {
		return nil, err
	}
	members, refs, err := out.members(tx, network, region, profiles, now)
	if err != nil {
		return nil, err
	}
	if err := out.revoked(tx, network.ID, members, version, now); err != nil {
		return nil, err
	}
	if err := out.transitions(tx, network.ID, members, now); err != nil {
		return nil, err
	}
	if g.Regions, err = directory(tx, network, region, now); err != nil {
		return nil, err
	}
	suspended := map[uint32]bool{}
	for _, s := range g.Suspensions {
		suspended[s.NodeID] = true
	}
	for _, m := range g.Members {
		if m.Role&wire.RoleRelay != 0 && !suspended[m.NodeID] && len(g.Relays) < maxRelayHints {
			g.Relays = append(g.Relays, wire.Relay{NodeID: m.NodeID, Region: region.Code})
		}
	}
	forwardedRules(g)
	if g.Names, err = publishedNames(tx, refs, members); err != nil {
		return nil, err
	}
	return out, nil
}

// members fills the member records from the current certificates. It answers
// them by node id, and the node ids by member reference.
func (out *content) members(tx *gorm.DB, network model.MeshNativeNetwork, region model.MeshRegion, profiles map[string]profile, now time.Time) (map[uint32]bool, map[string]uint32, error) {
	nodes, certificates, err := currentCertificates(tx, network.ID)
	if err != nil {
		return nil, nil, err
	}
	hostnames := map[string]string{}
	if NameSource != nil {
		if hostnames, err = NameSource(tx.Statement.Context, tx, region.Code); err != nil {
			return nil, nil, err
		}
	}
	subnet, err := netip.ParsePrefix(region.CIDR)
	if err != nil {
		return nil, nil, fmt.Errorf("region %q: %w", region.Code, err)
	}
	minimum, err := minimumGenerations(tx, network.ID)
	if err != nil {
		return nil, nil, err
	}
	listed, refs, addresses := map[uint32]bool{}, map[string]uint32{}, map[netip.Addr]uint32{}
	for _, node := range nodes {
		p, member := profiles[node.MemberRef]
		row, issued := certificates[node.NodeID]
		if !member || !issued || row.Generation < minimum[node.NodeID] {
			continue
		}
		if len(out.graph.Members) == maxMembers {
			slog.Warn("mesh native: the network has more members than a graph holds", "network", network.NetworkID)
			break
		}
		record, err := wire.MemberFromCertificate(row.Certificate)
		if err != nil {
			return nil, nil, fmt.Errorf("mesh native: certificate of node %d: %w", node.NodeID, err)
		}
		// A certificate for another address is not listed: that address may
		// belong to someone else now. reissue replaces it.
		if record.VAddr4 != p.address || !subnet.Contains(record.VAddr4) || addresses[record.VAddr4] != 0 {
			continue
		}
		c, err := wire.DecodeCertificate(row.Certificate)
		if err != nil {
			return nil, nil, err
		}
		if name := hostnames[p.address.String()]; hostLabel(name) {
			record.Hostname = name
		}
		for _, prefix := range c.Advertise {
			if slices.Contains(p.advertise, prefix) {
				record.Advertise = append(record.Advertise, prefix)
			}
		}
		if record.Role != wire.RoleAccess {
			record.Endpoints = endpoints(p.host, network.ListenPort)
		}
		addresses[record.VAddr4], listed[node.NodeID], refs[node.MemberRef] = node.NodeID, true, node.NodeID
		out.graph.Members = append(out.graph.Members, record)
		if row.GraphVersion == 0 {
			out.listed = append(out.listed, row.ID)
		}
	}
	// A prefix that covers another member's address would invalidate the
	// whole graph: it is left out.
	for i := range out.graph.Members {
		m := &out.graph.Members[i]
		m.Advertise = slices.DeleteFunc(m.Advertise, func(prefix netip.Prefix) bool {
			for address, owner := range addresses {
				if owner != m.NodeID && prefix.Contains(address) {
					slog.Warn("mesh native: an advertised prefix covers another member and is left out", "node", m.NodeID, "prefix", prefix)
					return true
				}
			}
			return false
		})
	}
	return listed, refs, nil
}

// revoked fills the revocations and the suspensions of listed members; an item
// no version lists yet gets this one as its since.
func (out *content) revoked(tx *gorm.DB, nativeID uint, members map[uint32]bool, version uint64, now time.Time) error {
	var revocations []model.MeshNativeRevocation
	if err := tx.Where("native_id = ?", nativeID).Find(&revocations).Error; err != nil {
		return err
	}
	for _, r := range revocations {
		if r.Since > 0 && now.After(r.ExpiresAt) {
			continue
		}
		item := wire.Revocation{Type: r.Type, NodeID: r.NodeID, MinGeneration: r.MinGeneration, Since: r.Since}
		if r.Type == wire.RevokeKey {
			raw, err := hex.DecodeString(r.KeyHash)
			if err != nil || len(raw) != 16 {
				return errors.New("mesh native: a stored key hash is malformed")
			}
			item.KeyHash = [16]byte(raw)
		}
		if item.Since == 0 {
			item.Since = version
			out.revocations = append(out.revocations, r.ID)
		}
		out.graph.Revocations = append(out.graph.Revocations, item)
	}
	slices.SortFunc(out.graph.Revocations, wire.CompareRevocation)
	var suspensions []model.MeshNativeSuspension
	if err := tx.Where("native_id = ?", nativeID).Order("node_id ASC").Find(&suspensions).Error; err != nil {
		return err
	}
	for _, s := range suspensions {
		if !members[s.NodeID] {
			continue
		}
		if s.Since == 0 {
			s.Since = version
			out.suspensions = append(out.suspensions, s.ID)
		}
		out.graph.Suspensions = append(out.graph.Suspensions, wire.Suspension{NodeID: s.NodeID, Since: s.Since})
	}
	return nil
}

// transitions fills the rotation and renewal pages.
func (out *content) transitions(tx *gorm.DB, nativeID uint, members map[uint32]bool, now time.Time) error {
	certificates, err := liveCertificates(tx, nativeID, now)
	if err != nil {
		return err
	}
	entries, err := transitionEntries(tx, nativeID, certificates, latestCertificates(certificates), now)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !members[entry.previous.NodeID] {
			continue
		}
		raw, err := hex.DecodeString(entry.previous.CertHash)
		if err != nil || len(raw) != 32 {
			return errors.New("mesh native: a stored certificate hash is malformed")
		}
		if !entry.rotation() {
			out.graph.Renewals = append(out.graph.Renewals, wire.Renewal{NodeID: entry.previous.NodeID, PrevCertHash: [32]byte(raw)})
			continue
		}
		static, err := publicKey(entry.previous.StaticPublic)
		if err != nil {
			return err
		}
		sign, err := publicKey(entry.previous.SignPublic)
		if err != nil {
			return err
		}
		out.graph.Rotations = append(out.graph.Rotations, wire.Rotation{NodeID: entry.previous.NodeID,
			PrevCertHash: [32]byte(raw), PrevStaticPublic: static, PrevSignPublic: sign})
	}
	slices.SortFunc(out.graph.Rotations, func(a, b wire.Rotation) int {
		return cmp.Or(cmp.Compare(a.NodeID, b.NodeID), slices.Compare(a.PrevCertHash[:], b.PrevCertHash[:]))
	})
	slices.SortFunc(out.graph.Renewals, func(a, b wire.Renewal) int {
		return cmp.Or(cmp.Compare(a.NodeID, b.NodeID), slices.Compare(a.PrevCertHash[:], b.PrevCertHash[:]))
	})
	return nil
}

// directory lists every region with a native network, with the boundary nodes
// that have a certificate in it.
func directory(tx *gorm.DB, own model.MeshNativeNetwork, ownRegion model.MeshRegion, now time.Time) ([]wire.Region, error) {
	var networks []model.MeshNativeNetwork
	if err := tx.Find(&networks).Error; err != nil {
		return nil, err
	}
	var records []wire.Region
	for _, network := range networks {
		region := ownRegion
		if network.ID != own.ID {
			if err := tx.Take(&region, network.RegionID).Error; err != nil {
				return nil, err
			}
		}
		record := wire.Region{Code: region.Code}
		var err error
		if record.NetworkID, err = networkID(network); err != nil {
			return nil, err
		}
		_, public, err := signingKey(tx, network, now)
		if errors.Is(err, ErrCAUnavailable) && network.ID != own.ID {
			// Another region's trouble does not stop this one's graph.
			slog.Warn("mesh native: a region without a usable CA key is left out of the directory", "region", region.Code)
			continue
		}
		if err != nil {
			return nil, err
		}
		record.CAKeyHash = wire.CAKeyHash(public)
		subnet, err := netip.ParsePrefix(region.CIDR)
		if err != nil {
			return nil, fmt.Errorf("region %q: %w", region.Code, err)
		}
		record.Subnets = []netip.Prefix{subnet.Masked()}
		if record.Borders, err = borders(tx, network); err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	slices.SortFunc(records, func(a, b wire.Region) int { return strings.Compare(a.Code, b.Code) })
	if len(records) > maxDirectoryRegions {
		// A graph that is not published would hold up revocations.
		slog.Warn("mesh native: more regions than a directory holds", "regions", len(records))
		index := slices.IndexFunc(records, func(r wire.Region) bool { return r.Code == ownRegion.Code })
		if index >= maxDirectoryRegions {
			records[maxDirectoryRegions-1] = records[index]
		}
		records = records[:maxDirectoryRegions]
	}
	return records, nil
}

func borders(tx *gorm.DB, network model.MeshNativeNetwork) ([]wire.Border, error) {
	var members []model.MeshMember
	if err := tx.Where("region_id = ? AND (home = ? OR boundary = ?)", network.RegionID, false, true).Find(&members).Error; err != nil {
		return nil, err
	}
	if len(members) == 0 {
		return nil, nil
	}
	hosts, err := nodeHosts(tx, members)
	if err != nil {
		return nil, err
	}
	refs := map[string]string{}
	for _, member := range members {
		refs[memberNodePrefix+member.NodeRef] = hosts[member.NodeRef]
	}
	nodes, certificates, err := currentCertificates(tx, network.ID)
	if err != nil {
		return nil, err
	}
	minimum, err := minimumGenerations(tx, network.ID)
	if err != nil {
		return nil, err
	}
	var suspended []uint32
	if err := tx.Model(&model.MeshNativeSuspension{}).Where("native_id = ?", network.ID).Pluck("node_id", &suspended).Error; err != nil {
		return nil, err
	}
	var list []wire.Border
	for _, node := range nodes {
		host, boundary := refs[node.MemberRef]
		row, issued := certificates[node.NodeID]
		if !boundary || !issued || row.Generation < minimum[node.NodeID] || slices.Contains(suspended, node.NodeID) || len(list) == maxRegionBorders {
			continue
		}
		static, err := publicKey(row.StaticPublic)
		if err != nil {
			return nil, err
		}
		list = append(list, wire.Border{NodeID: node.NodeID, StaticPublic: static, Endpoints: endpoints(host, network.ListenPort)})
	}
	return list, nil
}

// endpoints answers the UDP and TCP endpoints of a node whose host is an
// address; a host name is not resolved.
func endpoints(host string, port int) []wire.Endpoint {
	address, err := netip.ParseAddrPort(net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil || address.Addr().Zone() != "" || address.Addr().IsUnspecified() {
		return nil
	}
	return []wire.Endpoint{{Carrier: wire.CarrierUDP, Addr: address}, {Carrier: wire.CarrierTCP, Addr: address}}
}

// forwardedRules lets the hosts behind every advertised prefix in (section
// 12.2): the template rule matches members' own packets only.
func forwardedRules(g *wire.Graph) {
	var prefixes []netip.Prefix
	for _, m := range g.Members {
		prefixes = append(prefixes, m.Advertise...)
	}
	slices.SortFunc(prefixes, wire.ComparePrefix)
	for chunk := range slices.Chunk(slices.Compact(prefixes), maxRulePrefixes) {
		if len(g.ACL.Rules) == maxRules {
			slog.Warn("mesh native: more advertised prefixes than the access list holds; the rest stays refused")
			return
		}
		g.ACL.Rules = append(g.ACL.Rules, wire.Rule{Action: wire.ActionAllow, ForwardedOK: true, SrcPrefixes: chunk})
	}
}

// publishedNames are the names listed gateways publish for the hosts behind
// them.
func publishedNames(tx *gorm.DB, refs map[string]uint32, members map[uint32]bool) ([]wire.Name, error) {
	var rows []model.MeshDeviceName
	if err := tx.Find(&rows).Error; err != nil {
		return nil, err
	}
	var names []wire.Name
	for _, row := range rows {
		owner := refs[memberNodePrefix+row.GatewayRef]
		address, err := netip.ParseAddr(row.Address)
		if owner == 0 || !members[owner] || err != nil || !address.IsPrivate() || !hostLabel(row.Name) {
			continue
		}
		names = append(names, wire.Name{OwnerNode: owner, Address: netip.PrefixFrom(address, address.BitLen()), Label: row.Name})
	}
	compare := func(a, b wire.Name) int {
		return cmp.Or(cmp.Compare(a.OwnerNode, b.OwnerNode), wire.ComparePrefix(a.Address, b.Address), strings.Compare(a.Label, b.Label))
	}
	slices.SortFunc(names, compare)
	names = slices.CompactFunc(names, func(a, b wire.Name) bool { return compare(a, b) == 0 })
	if len(names) > maxNames {
		slog.Warn("mesh native: more published names than a graph holds", "names", len(names))
		names = names[:maxNames]
	}
	return names, nil
}

// hostLabel reports a label a graph may carry (section 11.2).
func hostLabel(label string) bool {
	return label != "" && len(label) <= 63 && label[0] != '-' && label[len(label)-1] != '-' &&
		strings.Trim(label, "abcdefghijklmnopqrstuvwxyz0123456789-") == ""
}
