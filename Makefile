.PHONY: dev generate build run vet fmt

dev:          ## Live reload: regenerate templ, rebuild, and proxy on 127.0.0.1:7331
	go tool templ generate --watch --proxy="http://127.0.0.1:4321" --open-browser=false --cmd="go run ./src"

generate:     ## Compile .templ files to Go
	go tool templ generate

build: generate
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/nuptials ./src

run: build
	./bin/nuptials

vet: generate
	go vet ./...

fmt:
	go tool templ fmt src
	gofmt -w src
