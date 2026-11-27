// Package e2e holds the container end-to-end test. It is behind the build
// tag e2e, so `go test ./...` does not run it; use `make docker e2e`.
//
// The test runs the image with --network host, so the daemon in the
// container reaches the in-process nntptest server on 127.0.0.1 and the
// test reaches the daemon on a free local port. That needs a Linux Docker
// (or Podman) engine; Docker Desktop does not share the host network.
package e2e
