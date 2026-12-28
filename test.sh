#!/bin/sh
# gofmt, go vet and go test in a container. DOCKER="docker --context x" runs it elsewhere.
set -eu
cd "$(dirname "$0")"
DOCKER=${DOCKER:-docker}
golang=golang:1.27-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e
tar -c go.mod main.go internal needs test/example-plugin |
	$DOCKER run -i --rm --network none --memory=1500m --memory-swap=1500m "$golang" sh -c '
		mkdir /w && cd /w && tar x && { [ -z "$(gofmt -l .)" ] || { echo "not gofmt-formatted:" $(gofmt -l .); exit 1; }; } && go vet ./... && go test -p 2 -count=1 -v ./...'

# The page's own logic.
node=node:22-bookworm-slim@sha256:c88745c2d38bc82ba20d2bdfdb18423b1d2b8968dbcfc6dbae140044ed14b31e
tar -c page/package.json page/src/state.js page/test |
	$DOCKER run -i --rm --network none --memory=1500m --memory-swap=1500m "$node" sh -euc 'mkdir /w; cd /w; tar x; node --test page/test/*.test.js'
