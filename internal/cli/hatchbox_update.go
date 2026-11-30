package cli

// Hatchbox fork: `asdf update` succeeds instead of printing upstream's removal
// notice (see the update command in cli.go). The notice stays in cli.go so
// upstream changes to it merge cleanly; this keeps staticcheck from flagging
// it as unused.
var _ = updateCommandRemovedText
