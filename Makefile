.PHONY: test race build demo desktop bench
test:
	go test ./...
	go vet ./...
race:
	go test -race ./...
build:
	CGO_ENABLED=0 go build -ldflags="-s -w" -o bin/ ./cmd/...
demo:
	go run ./cmd/brus chat read README.md
desktop:
	go run ./cmd/brus-desktop
bench:
	go test ./ai -bench=. -benchmem
