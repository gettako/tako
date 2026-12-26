package docker

// Base images Tako picks itself: for its helper containers and for the Dockerfile of an app without one.
// scripts/audit-deps.sh compares them with the latest stable releases.
const (
	AlpineImage = "alpine:3.25.1"
	NodeImage   = "node:26.15.1-alpine3.25"
	GolangImage = "golang:1.27.5-alpine3.25"
)
