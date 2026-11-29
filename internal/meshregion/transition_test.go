package meshregion

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func baseSettings() SettingsInput {
	return SettingsInput{NameSuffix: DefaultNameSuffix, HostGroupSupernet: "10.127.0.0/16", HostGroupPrefix: 24, ReservedRanges: []string{}}
}

// The transition port is a global setting, 1024 to 65535, and not the region
// network port, the responder port or the port of a legacy network; and the
// other way round: a legacy network port and the responder port are never
// the transition port.
func TestTransitionPortSettingAndConflicts(t *testing.T) {
	db, _, _ := legacyEnv(t)
	ctx := context.Background()
	settings, err := LoadSettings(ctx, db)
	require.NoError(t, err)
	require.Equal(t, DefaultTransitionPort, settings.TransitionPort)

	for name, mutate := range map[string]func(*SettingsInput){
		"below 1024":                 func(in *SettingsInput) { in.TransitionPort = 1023 },
		"above 65535":                func(in *SettingsInput) { in.TransitionPort = 65536 },
		"negative":                   func(in *SettingsInput) { in.TransitionPort = -1 },
		"the network port":           func(in *SettingsInput) { in.TransitionPort = Port },
		"the default responder port": func(in *SettingsInput) { in.TransitionPort = DefaultResponderPort },
		"the saved responder port":   func(in *SettingsInput) { in.ResponderPort, in.TransitionPort = 12345, 12345 },
		"the default transition port is the responder port": func(in *SettingsInput) { in.ResponderPort = DefaultTransitionPort },
	} {
		input := baseSettings()
		mutate(&input)
		_, err := SaveSettings(ctx, db, input, now)
		require.ErrorIs(t, err, ErrInvalid, name)
	}

	// A legacy network listens on 12001: the transition port is not that.
	input := legacyInput()
	input.ListenPort = 12001
	_, err = CreateLegacyNetwork(ctx, db, input, now)
	require.NoError(t, err)
	save := baseSettings()
	save.TransitionPort = 12001
	_, err = SaveSettings(ctx, db, save, now)
	require.ErrorIs(t, err, ErrConflict)

	save.TransitionPort = 12000
	settings, err = SaveSettings(ctx, db, save, now)
	require.NoError(t, err)
	require.Equal(t, 12000, settings.TransitionPort)
	loaded, err := LoadSettings(ctx, db)
	require.NoError(t, err)
	require.Equal(t, 12000, loaded.TransitionPort)

	// The other way round: with 12000 saved, a legacy network does not take
	// it, and 11012 is free for one.
	other := legacyInput()
	other.Code, other.Name, other.CIDR, other.Subnets, other.ListenPort = "two", "Two", "10.131.0.0/16", nil, 12000
	_, err = CreateLegacyNetwork(ctx, db, other, now)
	require.ErrorIs(t, err, ErrInvalid)
	other.ListenPort = DefaultTransitionPort
	two, err := CreateLegacyNetwork(ctx, db, other, now)
	require.NoError(t, err, "11012 is no transition port while 12000 is")
	other.Secret, other.ListenPort = "", 12000
	_, err = UpdateLegacyNetwork(ctx, db, two.ID, other, now)
	require.ErrorIs(t, err, ErrInvalid, "a saved port is checked against the transition port as well")

	// 0 is the default again.
	save.TransitionPort = 0
	_, err = SaveSettings(ctx, db, save, now)
	require.ErrorIs(t, err, ErrConflict, "11012 is a legacy network's port now")
	require.NoError(t, db.Model(&two).Update("listen_port", 12002).Error)
	settings, err = SaveSettings(ctx, db, save, now)
	require.NoError(t, err)
	require.Equal(t, DefaultTransitionPort, settings.TransitionPort)

	// With the default transition port, 11012 is refused for a legacy network.
	input = legacyInput()
	input.Code, input.Name, input.CIDR, input.Subnets, input.ListenPort = "three", "Three", "10.132.0.0/16", nil, 11012
	_, err = CreateLegacyNetwork(ctx, db, input, now)
	require.ErrorIs(t, err, ErrInvalid)
	other.Secret, other.ListenPort = "", 11012
	_, err = UpdateLegacyNetwork(ctx, db, two.ID, other, now)
	require.ErrorIs(t, err, ErrInvalid)
}

// A node whose legacy network comes from the machine has its region network
// on the transition port, and the peers that point to it use the port as
// well; the node goes back to the region port when its report shows no kept
// local network and no registration has no legacy network. A held node
// keeps the port of its stored member.
func TestTransitionPortOfNodesWithALocalLegacyNetwork(t *testing.T) {
	db, cn, _ := legacyEnv(t)
	ctx := context.Background()
	_, err := AddNode(ctx, db, cn.ID, proxy(1), true, now)
	require.NoError(t, err)
	_, err = AddNode(ctx, db, cn.ID, proxy(2), false, now)
	require.NoError(t, err)
	_, err = AddNode(ctx, db, cn.ID, proxy(3), true, now)
	require.NoError(t, err)

	listen := func(node uint32) []any {
		t.Helper()
		member, err := NodeMember(db, proxy(node))
		require.NoError(t, err)
		ports := []any{}
		for _, entry := range member["networks"].([]map[string]any)[0]["listen"].([]map[string]any) {
			ports = append(ports, entry["port"])
		}
		return ports
	}
	// peers are the ports the peers of the region network of node name, by host.
	peers := func(node uint32) map[string]any {
		t.Helper()
		member, err := NodeMember(db, proxy(node))
		require.NoError(t, err)
		ports := map[string]any{}
		for _, entry := range member["networks"].([]map[string]any)[0]["peers"].([]map[string]any) {
			ports[entry["server"].(string)] = entry["port"]
		}
		return ports
	}
	both := func(port int) []any { return []any{port, port} }

	require.Equal(t, both(Port), listen(1))
	require.Equal(t, map[string]any{"a.example.com": Port, "c.example.com": Port}, peers(2))
	stored := storeMesh(t, db, 1, mustMember(t, db, 1))
	require.NotEmpty(t, stored)

	// Registered, and no legacy network has the name: held, so its stored
	// member (and its port) stays; the peers use the port that member has.
	register(t, db, "proxy-1", "Other")
	require.Equal(t, map[string]any{"a.example.com": Port, "c.example.com": Port}, peers(2))
	// Its Agent keeps local networks: the region network moves to the
	// transition port, and so do the peers that point to it.
	report(t, db, "proxy-1", `{`+keepFeature+`,"networks":[{"id":"cn","running":true},{"id":"legacy-local","running":true}]}`)
	require.Equal(t, both(DefaultTransitionPort), listen(1))
	require.Equal(t, map[string]any{"a.example.com": DefaultTransitionPort, "c.example.com": Port}, peers(2))
	require.Equal(t, map[string]any{"a.example.com": DefaultTransitionPort}, peers(3))
	require.Equal(t, both(Port), listen(3), "a node without a local network stays on the region port")

	// The saved transition port is used.
	save := baseSettings()
	save.TransitionPort = 12000
	_, err = SaveSettings(ctx, db, save, now)
	require.NoError(t, err)
	require.Equal(t, both(12000), listen(1))
	require.Equal(t, map[string]any{"a.example.com": 12000, "c.example.com": Port}, peers(2))
	save.TransitionPort = 0
	_, err = SaveSettings(ctx, db, save, now)
	require.NoError(t, err)

	// The legacy network is entered: no unmatched registration is left, but
	// the report still shows the kept local network.
	_, err = CreateLegacyNetwork(ctx, db, LegacyInput{Code: "oth", Name: "Other", Secret: legacySecret, Cipher: "aes-gcm", CIDR: "10.131.0.0/16", ListenPort: 11020}, now)
	require.NoError(t, err)
	require.Equal(t, both(DefaultTransitionPort), listen(1))
	// A reported kept network, or a delivered one held back for its name,
	// keeps the node on the transition port; neither: back to the region port.
	report(t, db, "proxy-1", `{`+keepFeature+`,"networks":[{"id":"cn","running":true},{"id":"oth","running":false,"alerts":[{"code":"legacy_network_unmanaged","reason":"name_taken"}]}]}`)
	require.Equal(t, both(DefaultTransitionPort), listen(1))
	report(t, db, "proxy-1", `{`+keepFeature+`,"networks":[{"id":"cn","running":true},{"id":"oth","running":true}]}`)
	require.Equal(t, both(Port), listen(1))
	require.Equal(t, map[string]any{"a.example.com": Port, "c.example.com": Port}, peers(2))

	// A registration with no legacy network moves it again, and removing it
	// moves it back.
	register(t, db, "proxy-1", "Third")
	require.Equal(t, both(DefaultTransitionPort), listen(1))
	rows, err := ListLocalLegacy(ctx, db, "proxy-1")
	require.NoError(t, err)
	for _, row := range rows {
		if !row.Entered {
			_, err = RemoveLocalLegacy(ctx, db, "proxy-1", row.ID)
			require.NoError(t, err)
		}
	}
	require.Equal(t, both(Port), listen(1))

	// A node that only has a registration, entered, and has told nothing
	// yet is on the transition port until its report shows it is clean.
	require.NoError(t, db.Where("1 = 1").Delete(&model.MeshStatus{}).Error)
	require.Equal(t, both(DefaultTransitionPort), listen(1))
	report(t, db, "proxy-1", `{`+keepFeature+`,"networks":[{"id":"cn","running":true}]}`)
	require.Equal(t, both(Port), listen(1))
}

func mustMember(t *testing.T, db *gorm.DB, node uint32) map[string]any {
	t.Helper()
	member, err := NodeMember(db, proxy(node))
	require.NoError(t, err)
	return member
}

// Q4 of the review of #690: a request body that has no transition_port or
// responder_port keeps the saved value; 0 still asks for the default.
func TestSettingsRequestWithoutThePortsKeepsThem(t *testing.T) {
	const rest = `"name_suffix":"mesh.internal","host_group_supernet":"10.127.0.0/16","host_group_prefix":24`
	put := func(t *testing.T, db *gorm.DB, body string) Settings {
		t.Helper()
		var input SettingsInput
		require.NoError(t, json.Unmarshal([]byte(body), &input))
		settings, err := SaveSettings(context.Background(), db, input, now)
		require.NoError(t, err)
		return settings
	}
	saved := func(t *testing.T) *gorm.DB {
		t.Helper()
		db, _, _ := legacyEnv(t)
		settings := put(t, db, `{`+rest+`,"responder_port":12345,"transition_port":12000}`)
		require.Equal(t, 12345, settings.ResponderPort)
		require.Equal(t, 12000, settings.TransitionPort)
		return db
	}

	t.Run("both omitted", func(t *testing.T) {
		db := saved(t)
		settings := put(t, db, `{`+rest+`,"reserved_ranges":["10.126.0.0/16"]}`)
		require.Equal(t, 12345, settings.ResponderPort)
		require.Equal(t, 12000, settings.TransitionPort)
	})
	t.Run("only the transition port is given", func(t *testing.T) {
		db := saved(t)
		settings := put(t, db, `{`+rest+`,"transition_port":12001}`)
		require.Equal(t, 12345, settings.ResponderPort)
		require.Equal(t, 12001, settings.TransitionPort)
	})
	t.Run("only the responder port is given", func(t *testing.T) {
		db := saved(t)
		settings := put(t, db, `{`+rest+`,"responder_port":12346}`)
		require.Equal(t, 12346, settings.ResponderPort)
		require.Equal(t, 12000, settings.TransitionPort)
	})
	t.Run("zero is the default", func(t *testing.T) {
		db := saved(t)
		settings := put(t, db, `{`+rest+`,"responder_port":0,"transition_port":0}`)
		require.Equal(t, DefaultResponderPort, settings.ResponderPort)
		require.Equal(t, DefaultTransitionPort, settings.TransitionPort)
	})
	t.Run("nothing saved yet", func(t *testing.T) {
		db, _, _ := legacyEnv(t)
		settings := put(t, db, `{`+rest+`}`)
		require.Equal(t, DefaultResponderPort, settings.ResponderPort)
		require.Equal(t, DefaultTransitionPort, settings.TransitionPort)
	})
}
