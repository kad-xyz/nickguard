// Package integration holds the container-based tests of the postgres rule
// source. It is a separate module so that the published module does not
// depend on testcontainers. Run with: go test -tags integration ./...
// The Guard end-to-end test also needs the e2e tag.
package integration
