.PHONY: dev test vet templ css build clean

TEMPL ?= $(shell which templ 2>/dev/null || echo $(shell go env GOPATH)/bin/templ)
TAILWIND ?= ./bin/tailwindcss
BINARY ?= jsonforge

templ:
	$(TEMPL) generate

css:
	$(TAILWIND) -i web/static/css/input.css -o web/static/css/app.css --minify

dev: templ css
	go run ./cmd/jsonforge

vet:
	go vet ./...

test:
	go vet ./...
	go test -v -race ./...

build: templ css
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o $(BINARY) ./cmd/jsonforge

clean:
	rm -f $(BINARY)
