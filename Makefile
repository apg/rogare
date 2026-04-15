.PHONY: build test lint vet clean

build:
	go build ./...

test:
	go test ./... -count=1

lint: vet
	@echo "lint: ok (staticcheck not yet configured)"

vet:
	go vet ./...

clean:
	rm -f rog
	go clean ./...
