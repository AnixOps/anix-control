// The node area's Mesh page: regions, the nodes' fixed addresses and
// boundary nodes, and the mesh status each node reports. Same keys as
// zh-CN/mesh.js.
export default {
  mesh: {
    nav: 'Mesh',
    page: {
      title: 'Mesh',
      description: 'The intranet is divided into regions, each a network of its own. Nodes have fixed addresses; boundary nodes connect the regions.',
      unavailable: 'This version does not provide the mesh.',
      loadFailed: 'Could not load the mesh configuration',
      addRegion: 'New region',
      addMember: 'Add node',
      regions: 'Regions',
      members: 'Nodes',
      emptyRegions: 'No regions',
      emptyMembers: 'No mesh nodes',
      emptyMembersDescription: 'An added node gets a fixed address from the server segment of its region.',
      disabled: 'Disabled',
      enabled: 'Enabled',
      fewBoundaries: 'Fewer than two boundary nodes',
      sharedAddressSpace: 'In shared address space',
      resolverAddress: 'Resolver {address}',
      resolverAddressHeld: 'Resolver address held',
      secretUnavailable: 'Network key unavailable: not delivered',
      memberCount: '{n} node | {n} nodes',
      boundaryCount: '{n} boundary node | {n} boundary nodes',
      note: 'Region networks always use forward secrecy. The nodes of a disabled region stop its network.',
      edit: 'Edit…',
      enable: 'Enable',
      disable: 'Disable',
      rotateSecret: 'Change network key…',
      delete: 'Delete…',
      move: 'Move to region…',
      setBoundary: 'Make boundary node',
      unsetBoundary: 'Remove boundary role',
      remove: 'Remove from mesh…',
      boundary: 'Boundary node',
      externalBridge: 'External bridge',
      member: 'Node',
      columns: {
        region: 'Region',
        cidr: 'Range',
        members: 'Nodes',
        state: 'State',
        node: 'Node',
        address: 'Address',
        role: 'Role',
        status: 'Mesh status'
      },
      status: {
        none: 'Not reported',
        running: 'Running',
        pending: 'On hold',
        stopped: 'Not running',
        lost: 'Control link lost'
      },
      // The command is fixed to the installer's service and process names until the panel has a takeover setting; then it follows that list.
      takeoverHelp: 'The original mesh program is still running on this node, so the Agent holds the mesh configuration. Run anix-agent mesh takeover --service anixops-mesh.service --process anixops-mesh as root on the node, from the deployment tool, to stop it.',
      transitionPort: 'Transition port',
      heldForLocalLegacy: 'Enter the legacy network {name} under "Legacy networks" first. No mesh configuration is sent to this node until it is entered.',
      regionProbeHint: 'The node kernel does not report mesh_region_probe: upgrade the kernel, or enter the legacy network first.',
      localLegacy: {
        badge: 'Local legacy network kept',
        help: 'Register a legacy network with the same name under "Legacy networks" (network name: {name}). Until delivery sets are available, add the node as a bridge only when it is certain to act as one; otherwise leave it as it is and the legacy network keeps running.',
        helpNoName: 'Register a legacy network with the same name under "Legacy networks". Until delivery sets are available, add the node as a bridge only when it is certain to act as one; otherwise leave it as it is and the legacy network keeps running.',
        refused: 'Refused by the kernel, not applied'
      },
      security: {
        no_forward_secrecy: 'Forward secrecy off'
      },
      alerts: {
        local_legacy_config_unreadable: 'Local legacy configuration unreadable',
        local_legacy_unmanaged: 'Local legacy network not managed (reason unknown)',
        local_legacy_port_conflict: 'Conflicts with the port of a kept local legacy network (port {port}); the panel network is on hold. Use a transition port for this node, or change the conflicting port.',
        local_legacy_name_taken: 'Has the name of a kept local legacy network; the panel network is not applied',
        address_conflict: 'Address conflict',
        address_unmanaged: 'Unmanaged address',
        unsupported: 'Kernel without mesh',
        start_refused: 'Start refused',
        takeover_pending: 'Waiting to take over the existing mesh program',
        peer_not_native: 'Refused a peer not admitted',
        native_keys_pending: 'Waiting for the admission list',
        native_keys_unsupported: 'Kernel without admission list',
        invalid_kind: 'Invalid network kind',
        static_key_taken: 'Static key used by another member',
        mesh_config_held: 'Mesh configuration held: a network key cannot be unsealed',
        route_prefixes_exceeded: 'Too many route prefixes (over 256 in one network): the mesh configuration is held',
        mesh_held: 'Mesh configuration on hold',
        external_bridge_unsupported: 'Kernel without external network bridges',
        external_bridge_apply_failed: 'External network bridge not applied',
        external_bridge_ipv6_forwarding_off: 'IPv6 forwarding off',
        external_bridge_downgrade_residue: 'External network bridge rules may remain. Remove them, then delete the record file.',
        external_bridge_lock_held: 'Another process on this host holds the external network bridge; the bridge capability is not enabled.',
        paths_unsupported: 'The kernel on this host does not support custom paths; the paths are not applied.',
        advertise_withdrawn: 'Some advertised ranges are not advertised because this host cannot carry them',
        ipv6_forwarding_off: 'IPv6 forwarding off on this host',
        subnet_router_lock_held: 'Another process on this host holds the subnet routing; no advertised range is carried',
        reverse_zones_truncated: 'Reverse zones were truncated',
        subnets_left_out: 'Some advertised ranges do not fit in the route information (at most 256) and are not sent',
        unencrypted_refused: 'Unencrypted traffic dropped',
        unencrypted_refused_peer: 'Dropped unencrypted traffic from {peer}',
        handshake_refused: 'Handshake did not complete',
        handshake_refused_peer: 'Handshake with {peer} did not complete',
        secret_mismatch: 'Network name or secret does not match',
        secret_mismatch_peer: 'Network name or secret does not match {peer}',
        security_mismatch: 'Encryption mode does not match',
        security_mismatch_peer: 'Encryption mode does not match {peer}'
      }
    },
    region: {
      createTitle: 'New region',
      editTitle: 'Edit {name}',
      description: 'The first half of the range is the server segment, the second half the device pool. Region ranges must not overlap.',
      code: 'Code',
      codeHelp: '2 to 16 lowercase letters, digits or dashes, starting with a letter.',
      name: 'Name',
      cidr: 'Range',
      cidrHelp: 'A private IPv4 range with a prefix length of 8 to 24. The range of a region with nodes cannot change.',
      cidrShared: 'This range lies in 100.64.0.0/10, which other overlay software on the same host may take over entirely. Use another private range.',
      sort: 'Order',
      enabled: 'Enabled',
      create: 'Create',
      save: 'Save'
    },
    member: {
      addTitle: 'Add node',
      moveTitle: 'Move {name}',
      description: 'The node gets the lowest free address of its region\'s server segment. Moving changes the node\'s address.',
      node: 'Node',
      region: 'Region',
      boundary: 'Boundary node',
      boundaryHelp: 'A boundary node joins every region and advertises the other regions\' ranges in each. Each region needs at least two.',
      add: 'Add',
      save: 'Save'
    },
    delete: {
      regionTitle: 'Delete region {name}',
      regionMessage: 'Boundary nodes leave the region. A region that is still a node\'s home region cannot be deleted.',
      memberTitle: 'Remove {name} from the mesh',
      memberMessage: 'The node stops every mesh network and releases its addresses.',
      confirm: 'Delete',
      confirmRemove: 'Remove'
    },
    rotate: {
      title: 'Change the network key of {name}',
      message: 'The new key goes to every node of the region at once and to devices with their next configuration read. Revoked or deleted devices can no longer join with the old key. Connections in the region are interrupted briefly.',
      confirm: 'Change'
    },
    toast: {
      rotated: 'Network key changed',
      saved: 'Saved',
      deleted: 'Deleted',
      removed: 'Removed'
    },
    required: 'Required'
  }
}
