### Fixed

- Release: the Release Tag workflow with `replace_unreleased` also deletes the
  old tag from its own checkout, so it can create the new tag instead of
  failing with "tag already exists" after deleting the remote one.
