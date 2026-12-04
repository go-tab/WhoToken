APP := whotokend

.PHONY: all build run test check tidy clean

all: check build

build:
	CGO_ENABLED=0 go build -o $(APP) ./cmd/whotokend

run:
	CGO_ENABLED=0 go run ./cmd/whotokend

test:
	go test ./...

check:
	go vet ./...
	go test ./...

tidy:
	go mod tidy

clean:
	rm -f $(APP)
