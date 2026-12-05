### Fixed

- The network model refuses a path whose segments return to a node they
  already passed (`segments[i]: revisits <node> (cycle)`), so a forwarding
  path without a data-plane TTL cannot loop.
