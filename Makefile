.PHONY: dev splash generate build run test vet fmt

# Rebuild on Go/templ changes, and on CSS/Markdown since those are embedded.
WATCH := (.+\.go$$)|(.+\.templ$$)|(.+_templ\.txt$$)|(.+\.css$$)|(.+\.md$$)

dev:          ## Full site, live reload at http://127.0.0.1:7331 (no splash)
	GATE=off go tool templ generate --watch --proxy="http://127.0.0.1:4321" --open-browser=false --watch-pattern='$(WATCH)' --cmd="go run ./src"

run: build    ## Full site at http://127.0.0.1:4321 (no splash)
	GATE=off ./bin/nuptials

splash: build ## Production behavior locally: splash gate on, password "dev"
	GATE_PASSWORD_HASH='$$2a$$12$$4Fx6x9vN3aCu7IZHMojfs.SfSvFF8kYDJ6BwI0cj7RnmaK6Ae1NGC' ./bin/nuptials

generate:     ## Compile .templ files to Go
	go tool templ generate

build: generate
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/nuptials ./src

test: generate
	go test ./...

vet: generate
	go vet ./...

fmt:
	go tool templ fmt src
	gofmt -w src
