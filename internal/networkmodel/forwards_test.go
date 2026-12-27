package networkmodel

import (
	"strconv"
	"strings"
	"testing"

	networkv1 "github.com/AnixOps/anix-control/sdk/api/network/v1"
	"github.com/AnixOps/anix-control/sdk/network"
	"github.com/stretchr/testify/require"
)

func sshForward() Forward {
	return Forward{
		ID: "01HXROUTE0000000000000000A", Entries: []string{"proxy-1"}, Listen: Endpoint{Address: "0.0.0.0", Port: 20022},
		Protocols: []string{"tcp"}, Targets: []*networkv1.ForwardTarget{{Host: "10.1.0.5", Port: 22}},
		Policy:   &networkv1.ForwardPolicy{Balance: "failover", MaxConns: 10},
		Segments: []string{"tr-jp"}, Egress: "eg-jp",
	}
}

// A forward over the path's transport shares it: the entry gets a port
// forward into tr-jp, the transport is planned once.
func TestPlanForwardSharesTheTransport(t *testing.T) {
	result, err := Plan(twoHops(), map[string]string{"tr-jp": linkKey}, japanKey(), []Forward{sshForward()})
	require.NoError(t, err)
	require.Empty(t, result.Pending)
	entry := result.Plans["proxy-1"]
	require.Len(t, entry.GetPortForwards(), 1)
	forward := entry.GetPortForwards()[0]
	require.Equal(t, "tr-jp", forward.GetTransportId())
	require.Equal(t, uint32(20022), forward.GetListen().GetPort())
	require.Equal(t, "failover", forward.GetPolicy().GetBalance())
	require.Len(t, entry.GetTransports(), 1)
	require.Len(t, result.Plans["proxy-2"].GetForwarding(), 1)

	// Without the path the forward plans the transport itself.
	doc := twoHops()
	doc.Paths = nil
	doc.Ingresses[0].Pairing = nil
	doc.Ingresses = doc.Ingresses[1:]
	result, err = Plan(doc, map[string]string{"tr-jp": linkKey}, japanKey(), []Forward{sshForward()})
	require.NoError(t, err)
	require.Empty(t, result.Pending)
	require.Len(t, result.Plans["proxy-1"].GetTransports(), 1)
	require.Equal(t, "eg-jp", result.Plans["proxy-2"].GetForwarding()[0].GetEgressId())

	// A forward on the exit device leaves by the egress directly.
	local := sshForward()
	local.Entries, local.Segments = []string{"proxy-2"}, nil
	result, err = Plan(twoHops(), map[string]string{"tr-jp": linkKey}, japanKey(), []Forward{local})
	require.NoError(t, err)
	require.Empty(t, result.Pending)
	require.Equal(t, "eg-jp", result.Plans["proxy-2"].GetPortForwards()[0].GetEgressId())
}

// keysFor answers a link key for every transport of doc.
func keysFor(doc *Document) map[string]string {
	keys := map[string]string{}
	for _, transport := range doc.Transports {
		keys[transport.ID] = linkKey
	}
	return keys
}

// planCompleted completes doc for forwards and plans it with every
// transport keyed, answering the completed forwards too.
func planCompleted(t *testing.T, doc *Document, devices map[string]device, forwards ...Forward) (*Result, []Forward) {
	t.Helper()
	full, filled := complete(doc, forwards, devices)
	result, err := Plan(full, keysFor(full), japanKey(), filled)
	require.NoError(t, err)
	return result, filled
}

// privateTargetsOf answers the private targets of each accepting transport
// of node's plan, as transport id to "host:port" list.
func privateTargetsOf(result *Result, node string) map[string][]string {
	out := map[string][]string{}
	for _, forwarding := range result.Plans[node].GetForwarding() {
		var targets []string
		for _, target := range forwarding.GetPrivateTargets() {
			targets = append(targets, target.GetAddress()+":"+strconv.Itoa(int(target.GetPort())))
		}
		out[forwarding.GetFromTransportId()] = targets
	}
	return out
}

func privateForward() Forward {
	forward := sshForward()
	forward.AllowPrivate = true
	return forward
}

// A forward whose route allows private targets runs on a transport of its
// own, which names them on the exit's forwarding, once each; a path and
// another forward on the named transport get none.
func TestPlanForwardPrivateTargets(t *testing.T) {
	result, _ := planCompleted(t, twoHops(), nil, sshForward())
	require.Empty(t, result.Pending)
	require.Equal(t, map[string][]string{"tr-jp": nil}, privateTargetsOf(result, "proxy-2"))

	private := privateForward()
	private.Targets = append(private.Targets, &networkv1.ForwardTarget{Host: "10.1.0.5", Port: 22})
	ordinary := sshForward()
	ordinary.ID, ordinary.Listen.Port = "01HXROUTE0000000000000000B", 20023
	ordinary.Targets = []*networkv1.ForwardTarget{{Host: "10.1.0.6", Port: 22}}
	result, filled := planCompleted(t, twoHops(), nil, private, ordinary)
	require.Empty(t, result.Pending)
	own := filled[0].Segments[0]
	require.NotEqual(t, "tr-jp", own)
	require.True(t, strings.HasPrefix(own, AutoPrefix+"private-"))
	require.Regexp(t, idPattern, own)
	require.Equal(t, []string{"tr-jp"}, filled[1].Segments)
	require.Equal(t, map[string][]string{"tr-jp": nil, own: {"10.1.0.5:22"}}, privateTargetsOf(result, "proxy-2"))
	entry := result.Plans["proxy-1"]
	require.NoError(t, network.Check(entry))
	require.NoError(t, network.Check(result.Plans["proxy-2"]))
	sent := map[string]string{}
	for _, forward := range entry.GetPortForwards() {
		sent[forward.GetId()] = forward.GetTransportId()
	}
	require.Equal(t, map[string]string{private.ID: own, ordinary.ID: "tr-jp"}, sent)
	require.Equal(t, "tr-jp", entry.GetPaths()[0].GetTransportId())
	require.Len(t, entry.GetTransports(), 2)

	// The ids are the same every time.
	_, again := complete(twoHops(), []Forward{private, ordinary}, nil)
	require.Equal(t, filled[0].Segments, again[0].Segments)

	// Two such forwards to the same target do not share either.
	other := privateForward()
	other.ID, other.Listen.Port = "01HXROUTE0000000000000000C", 20024
	other.Targets = []*networkv1.ForwardTarget{{Host: "10.1.0.7", Port: 80}}
	result, filled = planCompleted(t, twoHops(), nil, privateForward(), other)
	require.Empty(t, result.Pending)
	first, second := filled[0].Segments[0], filled[1].Segments[0]
	require.NotEqual(t, first, second)
	require.Equal(t, map[string][]string{"tr-jp": nil, first: {"10.1.0.5:22"}, second: {"10.1.0.7:80"}}, privateTargetsOf(result, "proxy-2"))
}

// Only names and private or carrier-grade NAT addresses are granted.
func TestPlanForwardPrivateGrants(t *testing.T) {
	forward := privateForward()
	forward.Targets = nil
	for _, host := range []string{
		"db.internal.example", "10.1.0.5", "192.168.1.9", "100.64.0.9", "fd12::5", "::ffff:172.16.0.4",
		"203.0.113.9", "2001:db8::9", "127.0.0.1", "::1", "169.254.169.254", "fe80::1", "0.0.0.0", "224.0.0.1",
		"100.100.100.200", "fd00:ec2::254", "::ffff:100.100.100.200",
	} {
		forward.Targets = append(forward.Targets, &networkv1.ForwardTarget{Host: host, Port: 443})
	}
	result, filled := planCompleted(t, twoHops(), nil, forward)
	require.Empty(t, result.Pending)
	require.Equal(t, []string{
		"db.internal.example:443", "10.1.0.5:443", "192.168.1.9:443", "100.64.0.9:443", "fd12::5:443", "172.16.0.4:443",
	}, privateTargetsOf(result, "proxy-2")[filled[0].Segments[0]])

	_, ok := privateGrant(&networkv1.ForwardTarget{Host: "10.1.0.5"})
	require.False(t, ok, "no port")
}

// Every hop of a longer chain is the route's own, named or not; the
// targets are named on the last one only.
func TestPlanForwardPrivateChain(t *testing.T) {
	devices := hostsOnly(map[string]string{"proxy-4": "d.example.com"})
	forward := privateForward()
	forward.Segments, forward.Via, forward.Egress = []string{"tr-jp", ""}, []string{"proxy-2", "proxy-4"}, ""
	full, filled := complete(twoHops(), []Forward{forward}, devices)
	keys := japanKey()
	keys["proxy-4"] = keys["proxy-2"]
	result, err := Plan(full, keysFor(full), keys, filled)
	require.NoError(t, err)
	require.Empty(t, result.Pending)
	named, auto := filled[0].Segments[0], filled[0].Segments[1]
	require.NotEqual(t, "tr-jp", named)
	require.NotEqual(t, "auto-proxy-2-proxy-4", auto)
	require.True(t, strings.HasPrefix(auto, AutoPrefix+"private-"))
	for _, transport := range full.Transports {
		require.NotEqual(t, "auto-proxy-2-proxy-4", transport.ID)
	}
	// The path keeps the named transport beside the route's copy of it.
	require.Equal(t, map[string][]string{"tr-jp": nil, named: nil}, privateTargetsOf(result, "proxy-2"))
	require.Equal(t, map[string][]string{auto: {"10.1.0.5:22"}}, privateTargetsOf(result, "proxy-4"))
}

// Each entry of such a forward starts on a transport of its own, whether
// the route names the first one or leaves it to Control.
func TestPlanForwardPrivateSeveralEntries(t *testing.T) {
	devices := hostsOnly(map[string]string{"proxy-2": "b.example.com"})
	for name, segment := range map[string]string{"named": "tr-jp", "auto": ""} {
		t.Run(name, func(t *testing.T) {
			forward := privateForward()
			forward.Entries, forward.Via = []string{"proxy-1", "proxy-3"}, []string{"proxy-2"}
			forward.Segments = []string{segment}
			result, filled := planCompleted(t, threeEntries(), devices, forward)
			require.Empty(t, result.Pending)
			first := result.Plans["proxy-1"].GetPortForwards()[0].GetTransportId()
			second := result.Plans["proxy-3"].GetPortForwards()[0].GetTransportId()
			require.Equal(t, filled[0].Segments[0], first)
			require.NotEqual(t, first, second)
			for _, id := range []string{first, second} {
				require.True(t, strings.HasPrefix(id, AutoPrefix+"private-"), id)
			}
			granted := privateTargetsOf(result, "proxy-2")
			require.Equal(t, []string{"10.1.0.5:22"}, granted[first])
			require.Equal(t, []string{"10.1.0.5:22"}, granted[second])
		})
	}
}

// A reversed named transport is copied with its settings.
func TestPlanForwardPrivateReversed(t *testing.T) {
	doc := twoHops()
	doc.Transports[0].AnxLine = &AnxLine{Reverse: true, ReverseHost: "198.51.100.1"}
	result, filled := planCompleted(t, doc, nil, privateForward())
	require.Empty(t, result.Pending)
	own := filled[0].Segments[0]
	found := false
	for _, transport := range result.Plans["proxy-1"].GetTransports() {
		if transport.GetId() == own {
			found = true
			require.True(t, transport.GetAnxLine().GetReverse())
			require.Equal(t, own, transport.GetAnxLine().GetLinkId())
		}
	}
	require.True(t, found)
	require.Equal(t, []string{"10.1.0.5:22"}, privateTargetsOf(result, "proxy-2")[own])
}

// The planner holds the reservation whatever ids are named: nothing else
// uses a reserved transport, and a forward that allows private targets
// uses no shared one.
func TestPlanForwardReservationHolds(t *testing.T) {
	full, filled := complete(twoHops(), []Forward{privateForward()}, nil)
	own := filled[0].Segments[0]

	named := sshForward()
	named.ID, named.Listen.Port, named.Segments = "01HXROUTE0000000000000000B", 20023, []string{own}
	proxy := webProxy()
	proxy.Segments = []string{own}
	again := privateForward()
	again.ID, again.Listen.Port, again.Segments = "01HXROUTE0000000000000000C", 20024, []string{own}
	result, err := Plan(full, keysFor(full), japanKey(), []Forward{filled[0], named, proxy, again})
	require.NoError(t, err)
	require.Len(t, result.Pending, 3, "%v", result.Pending)
	for _, pending := range result.Pending {
		require.Contains(t, pending.Reason, "reserved for another route")
	}
	require.Len(t, result.Plans["proxy-1"].GetPortForwards(), 1)

	// Without complete the named transport is a shared one.
	result, err = Plan(twoHops(), map[string]string{"tr-jp": linkKey}, japanKey(), []Forward{privateForward()})
	require.NoError(t, err)
	require.Len(t, result.Pending, 1)
	require.Contains(t, result.Pending[0].Reason, "not reserved for this route")
	require.Empty(t, result.Plans["proxy-1"].GetPortForwards())

	// A path cannot name a reserved transport.
	full.Paths = append([]Path(nil), full.Paths...)
	full.Paths[0].Segments = []string{own}
	_, err = Plan(full, keysFor(full), japanKey(), filled)
	var invalid *Invalid
	require.ErrorAs(t, err, &invalid)
	require.Contains(t, invalid.Error(), "reserved for a forward route")
}

// A forward that cannot be planned waits; the document stays valid.
func TestPlanForwardWaits(t *testing.T) {
	cases := map[string]struct {
		edit func(f *Forward, d *Document)
		keys map[string]string
		want string
	}{
		"unknown entry": {edit: func(f *Forward, _ *Document) { f.Entries = []string{"proxy-9"} }, want: "no line"},
		"wrong start":   {edit: func(f *Forward, _ *Document) { f.Entries = []string{"proxy-2"} }, want: "leaves proxy-1"},
		"egress":        {edit: func(f *Forward, _ *Document) { f.Egress = "eg-ix" }, want: "not an internet egress"},
		"no key":        {edit: func(*Forward, *Document) {}, keys: map[string]string{}, want: "no link key"},
		"listen taken":  {edit: func(f *Forward, _ *Document) { f.Listen.Port = 8388 }, want: "taken by ingress in-ss"},
		"wrong hop":     {edit: func(f *Forward, _ *Document) { f.Via = []string{"proxy-3"} }, want: "hop 1 is on proxy-3"},
		"bad policy":    {edit: func(f *Forward, _ *Document) { f.Policy.Balance = "fastest" }, want: "balance"},
		"continues elsewhere": {edit: func(f *Forward, d *Document) {
			d.Egresses = append(d.Egresses, Egress{ID: "eg-jp2", Line: "ln-jp", Kind: "nat_direct", Audience: "internet", Family: "v4", Source: "auto"})
			f.Egress = "eg-jp2"
		}, want: "continues elsewhere"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			doc, forward := twoHops(), sshForward()
			c.edit(&forward, doc)
			keys := c.keys
			if keys == nil {
				keys = map[string]string{"tr-jp": linkKey}
			}
			result, err := Plan(doc, keys, japanKey(), []Forward{forward})
			require.NoError(t, err)
			var reasons []string
			for _, pending := range result.Pending {
				if pending.Forward == forward.ID {
					reasons = append(reasons, pending.Reason)
				}
			}
			require.Len(t, reasons, 1, "%v", result.Pending)
			require.Contains(t, reasons[0], c.want)
			require.Empty(t, result.Plans["proxy-1"].GetPortForwards())
		})
	}

	paused := sshForward()
	paused.Paused = true
	result, err := Plan(twoHops(), map[string]string{"tr-jp": linkKey}, japanKey(), []Forward{paused})
	require.NoError(t, err)
	require.Empty(t, result.Pending)
	require.Empty(t, result.Plans["proxy-1"].GetPortForwards())
}

// threeEntries adds a second entry device, proxy-3, with its own
// transport into proxy-2's hop ingress, and an internet egress of its own.
func threeEntries() *Document {
	doc := twoHops()
	doc.Lines = append(doc.Lines, Line{ID: "ln-hk", Node: "proxy-3", Interface: "eth0", Families: []string{"v4"}, GatewayV4: "198.51.100.1"})
	doc.Egresses = append(doc.Egresses,
		Egress{ID: "eg-hk", Line: "ln-hk", Kind: "hop", Audience: "hop", Family: "v4", Source: "198.51.100.10"},
		Egress{ID: "eg-hk-net", Line: "ln-hk", Kind: "nat_direct", Audience: "internet", Family: "v4", Source: "198.51.100.10"})
	doc.Transports = append(doc.Transports,
		Transport{ID: "tr-hk", Kind: "anx_line", FromEgress: "eg-hk", ToIngress: "in-hop", Trusted: true, AnxLine: &AnxLine{QUICPort: 8443}})
	return doc
}

// Several entries each run the port forward: the first on the named
// transport, another on its own transport into the same ingress, which
// continues the same way.
func TestPlanForwardSeveralEntries(t *testing.T) {
	keys := map[string]string{"tr-jp": linkKey, "tr-hk": linkKey}
	forward := sshForward()
	forward.Entries = []string{"proxy-1", "proxy-3"}
	forward.Via = []string{"proxy-2"}
	result, err := Plan(threeEntries(), keys, japanKey(), []Forward{forward})
	require.NoError(t, err)
	require.Empty(t, result.Pending)
	require.Equal(t, "tr-jp", result.Plans["proxy-1"].GetPortForwards()[0].GetTransportId())
	second := result.Plans["proxy-3"]
	require.Len(t, second.GetPortForwards(), 1)
	require.Equal(t, "tr-hk", second.GetPortForwards()[0].GetTransportId())
	require.Equal(t, uint32(20022), second.GetPortForwards()[0].GetListen().GetPort())
	require.Len(t, second.GetTransports(), 1)
	var forwarding []string
	for _, f := range result.Plans["proxy-2"].GetForwarding() {
		forwarding = append(forwarding, f.GetFromTransportId()+">"+f.GetEgressId())
	}
	require.ElementsMatch(t, []string{"tr-jp>eg-jp", "tr-hk>eg-jp"}, forwarding)

	// Without a key for its transport the second entry waits, named, and
	// the first runs.
	result, err = Plan(threeEntries(), map[string]string{"tr-jp": linkKey}, japanKey(), []Forward{forward})
	require.NoError(t, err)
	require.Len(t, result.Pending, 1)
	require.Contains(t, result.Pending[0].Reason, "entry proxy-3: no enabled transport")
	require.Len(t, result.Plans["proxy-1"].GetPortForwards(), 1)
	require.Empty(t, result.Plans["proxy-3"].GetPortForwards())

	// A transport that continues elsewhere (for a forward planned
	// earlier) is not chosen.
	doc := threeEntries()
	doc.Egresses = append(doc.Egresses, Egress{ID: "eg-jp2", Line: "ln-jp", Kind: "nat_direct", Audience: "internet", Family: "v4", Source: "auto"})
	other := sshForward()
	other.ID, other.Entries, other.Segments, other.Egress, other.Listen.Port = "01HXROUTE00000000000000000", []string{"proxy-3"}, []string{"tr-hk"}, "eg-jp2", 20023
	result, err = Plan(doc, keys, japanKey(), []Forward{forward, other})
	require.NoError(t, err)
	require.Len(t, result.Pending, 1)
	require.Contains(t, result.Pending[0].Reason, "entry proxy-3: no enabled transport")
	require.Equal(t, "01HXROUTE00000000000000000", result.Plans["proxy-3"].GetPortForwards()[0].GetId())

	// Without segments each entry leaves by an internet egress of its own.
	local := sshForward()
	local.Entries, local.Segments, local.Egress = []string{"proxy-2", "proxy-3"}, nil, "eg-jp"
	result, err = Plan(threeEntries(), keys, japanKey(), []Forward{local})
	require.NoError(t, err)
	require.Empty(t, result.Pending)
	require.Equal(t, "eg-jp", result.Plans["proxy-2"].GetPortForwards()[0].GetEgressId())
	require.Equal(t, "eg-hk-net", result.Plans["proxy-3"].GetPortForwards()[0].GetEgressId())
}

// Kernel hops forward to the next hop's nodes, the last to the network
// entry (or to the targets on an all-kernel route), each node with its own
// kernel forward.
func TestPlanForwardKernelHops(t *testing.T) {
	forward := sshForward()
	forward.Kernel = []KernelHop{
		{Nodes: []string{"proxy-7", "proxy-8"}, Listen: Endpoint{Address: "::", Port: 30022}, Policy: &networkv1.ForwardPolicy{Balance: "ip_hash"}},
		{Nodes: []string{"proxy-9"}, Listen: Endpoint{Address: "::", Port: 30122}, DialAddress: "10.9.0.9"},
	}
	devices := map[string]device{"proxy-1": {Host: "[2001:db8::1]"}, "proxy-9": {Host: "203.0.113.9"}}
	doc, forwards := complete(twoHops(), []Forward{forward}, devices)
	result, err := Plan(doc, map[string]string{"tr-jp": linkKey}, japanKey(), forwards)
	require.NoError(t, err)
	require.Empty(t, result.Pending)
	for _, node := range []string{"proxy-7", "proxy-8"} {
		kernel := result.Plans[node].GetKernelForwards()
		require.Len(t, kernel, 1)
		require.Equal(t, uint32(30022), kernel[0].GetListen().GetPort())
		require.Equal(t, "ip_hash", kernel[0].GetPolicy().GetBalance())
		require.Equal(t, []string{"10.9.0.9:30122"}, targetsOf(kernel[0].GetTargets()))
	}
	require.Equal(t, []string{"2001:db8::1:20022"}, targetsOf(result.Plans["proxy-9"].GetKernelForwards()[0].GetTargets()))
	require.Len(t, result.Plans["proxy-1"].GetPortForwards(), 1)

	// All kernel: the last hop forwards to the targets.
	forward.Entries, forward.Segments, forward.Egress = nil, nil, ""
	doc, forwards = complete(twoHops(), []Forward{forward}, devices)
	result, err = Plan(doc, map[string]string{"tr-jp": linkKey}, japanKey(), forwards)
	require.NoError(t, err)
	require.Empty(t, result.Pending)
	require.Equal(t, []string{"10.1.0.5:22"}, targetsOf(result.Plans["proxy-9"].GetKernelForwards()[0].GetTargets()))
	require.Empty(t, result.Plans["proxy-1"].GetPortForwards())

	// A next hop without an address waits.
	forward.Kernel[1].DialAddress = ""
	delete(devices, "proxy-9")
	forward.Kernel[1].Nodes = []string{"proxy-10"}
	doc, forwards = complete(twoHops(), []Forward{forward}, devices)
	result, err = Plan(doc, map[string]string{"tr-jp": linkKey}, japanKey(), forwards)
	require.NoError(t, err)
	require.Len(t, result.Pending, 2)
	require.Contains(t, result.Pending[0].Reason, "kernel hop 0 on proxy-7")
}

func targetsOf(targets []*networkv1.ForwardTarget) []string {
	var out []string
	for _, target := range targets {
		out = append(out, target.GetHost()+":"+strconv.Itoa(int(target.GetPort())))
	}
	return out
}
