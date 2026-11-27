// Package e2e holds the container end-to-end test. It is behind the build
// tag e2e, so `go test ./...` does not run it; use `make docker e2e`.
//
// The test runs the image with --network host, so the daemon in the
// container reaches the in-process nntptest server on 127.0.0.1 and the
// test reaches the daemon on a free local port. That needs a Linux Docker
// (or Podman) engine; Docker Desktop does not share the host network, and
// rootless Docker's host network does not reach the host's 127.0.0.1.
// The container runs as the host user (--user uid:gid), like the example
// Compose file, so the test reads the output through the bind mount.
// The test calls the docker binary; for Podman use its docker shim.
// Leftover containers carry the label downstream-e2e.
package e2e
