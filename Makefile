.PHONY: build test test-race coverage coverage-html lint vet fmt tidy clean

# Build the binary
build:
	go build -o bin/podcast ./...

# Run all tests
test:
	go test ./... -v -count=1

# Run tests and print total coverage percentage
coverage:
	go test ./... -coverprofile=coverage.out -count=1
	go tool cover -func=coverage.out | tail -1
	@rm -f coverage.out

# Run tests and open HTML coverage report
coverage-html:
	go test ./... -coverprofile=coverage.out -count=1
	go tool cover -html=coverage.out

# Run tests with race detector
test-race:
	go test -race ./... -count=1

# Format all Go files
fmt:
	gofmt -w .

# Run go vet
vet:
	go vet ./...

# Run golangci-lint (install: brew install golangci-lint)
lint:
	golangci-lint run ./...

# Tidy go.mod and go.sum
tidy:
	go mod tidy

# Remove built binary
clean:
	rm -rf bin/

# Full check — run before committing
check: fmt vet lint test
