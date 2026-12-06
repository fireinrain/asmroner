APP := asmroner
CMD := ./cmd/asmroner

.PHONY: build run test vet fmt lint tidy clean

build:
	CGO_ENABLED=0 go build -trimpath -o bin/$(APP) $(CMD)

run:
	go run $(CMD)

test:
	go test -race -count=1 ./...

vet:
	go vet ./...

fmt:
	gofmt -s -w .

lint:
	golangci-lint run ./...

tidy:
	go mod tidy

clean:
	rm -rf bin