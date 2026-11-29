### Changed

- The subscription page warns instead of hiding the AnixOps Net downloads when
  the reverse proxy marks a request from mainland China
  (`X-AnixOps-Region: mainland`, the AnixOps-ansible default
  `control_region_mode=warn`). A `451` (block mode) still hides the files.
