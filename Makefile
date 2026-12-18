.PHONY: dev splash build run test vet fmt

dev:          ## Site at http://127.0.0.1:4321 and admin at http://localhost:4322; templates and CSS reload on refresh (no splash)
	DEV=1 GATE=off go run ./src

run: build    ## Full site from the built binary (no splash)
	GATE=off ./bin/nuptials

splash: build ## Production behavior locally: splash gate on, password "dev"
	GATE_PASSWORD_HASH='$$2a$$12$$4Fx6x9vN3aCu7IZHMojfs.SfSvFF8kYDJ6BwI0cj7RnmaK6Ae1NGC' ./bin/nuptials

build:
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/nuptials ./src

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -w src
