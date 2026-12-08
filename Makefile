.PHONY: run test race bench cover docker

run:
	go run ./cmd/api

test:
	go test ./...

race:
	go test -race -count=1 ./...

bench:
	go test -run=^$$ -bench=. -benchmem ./internal/wallet/

cover:
	go test -coverprofile=coverage.out ./internal/... && go tool cover -func=coverage.out | tail -1

docker:
	docker build -t go-wallet-api . && docker run --rm -p 8080:8080 -v wallet-data:/data go-wallet-api
