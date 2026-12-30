.PHONY: test race build desktop catalog ui ui-build bench
test:
	go test ./...
	go vet ./...
race:
	go test -race ./...
build:
	CGO_ENABLED=0 go build -ldflags="-s -w" -o bin/ ./cmd/...
desktop:
	go run ./cmd/brus-desktop
catalog:
	go run ./components/catalog
ui:
	go run ./cmd/brus-ui
ui-build:
	go run ./cmd/brus-ui -export dist
bench:
	go test ./ai ./durable -bench=. -benchmem

.PHONY: cross
cross:
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags="-s -w" -o bin/windows-amd64/ ./cmd/...
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -ldflags="-s -w" -o bin/darwin-arm64/ ./cmd/...
