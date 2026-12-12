package updater

// PublicKey is the base64 raw ed25519 public key (32 bytes) that verifies
// update manifests. Its private half is the CI secret UPDATE_SIGNING_KEY
// (base64 of the 32-byte seed). An empty or malformed value disables the
// updater entirely (fail closed). Rotating it requires a release signed with
// the old key that ships the new one.
const PublicKey = "H59N5+KcV9q19nIBkiXEMA+PnC4m1ekmjD8N/yrxjE0="
