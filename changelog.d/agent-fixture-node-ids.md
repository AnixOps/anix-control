### Fixed

- The protocol runtime compatibility tests no longer fail at random when two
  Agent Control fixtures drew the same node id: ids now count up within the
  test process and inherit no revision from an earlier test.
