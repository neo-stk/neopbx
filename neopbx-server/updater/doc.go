// Package updater finds, checks and installs releases of neopbx-server
// (docs/updates.md).
//
// # A release
//
// A release on GitHub (neo-stk/neopbx, NEOPBX_UPDATE_SOURCE) carries
// one binary per platform (neopbx-server-linux-amd64,
// neopbx-server-linux-arm64), manifest.json with each file's size and
// SHA-256, and manifest.json.sig, an ed25519 signature over the bytes of
// manifest.json. For the installers it also carries SHA256SUMS and
// SHA256SUMS.sig, signed with the same key. Signatures are the 64 raw
// bytes. cmd/releasesign writes all four.
//
// The public key is compiled in: release-key.pub in this folder, a PEM
// "PUBLIC KEY" block, read with go:embed. A build without a key can look
// for releases but refuses to install one. Every install checks the
// signature of the manifest and the size and SHA-256 of the binary, and
// runs the new binary's "version" to see that it is the release's.
//
// # How a release is installed
//
// The kind of install (NEOPBX_INSTALL_KIND) decides:
//
//   - binary: the server's folder is its own. The server downloads and
//     checks the binary, keeps the running one as <binary>.prev, renames
//     the new one into place, writes the pending marker and ends with
//     exit status 3 so that its supervisor starts the new binary.
//   - native: the install of neopbx.sh, whose binary belongs to root. The
//     server writes DATA_DIR/updates/request.json; the root unit
//     neopbx-update.service runs "neopbx-server update install --request",
//     which downloads and checks the release itself, swaps the binary,
//     restarts the server and puts the old binary back when the new one
//     does not answer as the new version.
//   - docker: the image is updated by its manager; the server only says
//     what is available and the command to run.
//
// # The pending marker and the rollback
//
// <binary>.update-pending.json names the update and the SHA-256 of
// .prev. StartupCheck, the first thing a start of the server does, counts
// the starts in it; Ready removes it once the server listens. The fourth
// start without that puts .prev back, records the outcome and ends with
// exit status 3. Outcomes go to DATA_DIR/updates/result.json, which the
// Updates page shows.
package updater
