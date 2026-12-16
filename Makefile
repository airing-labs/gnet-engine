BINARY := gnet-engine
CMD := ./cmd/gnet-engine
DB_PATH ?= ./gnet.db

.PHONY: build-web build build-all build-linux test vet fmt backup restore-test clean

build-web:
	cd web && npm ci && npm run build

build:
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o $(BINARY) $(CMD)

build-all: build-web build

build-linux:
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o $(BINARY)-linux-amd64 $(CMD)

test:
	go test -race -count=1 ./...

vet:
	go vet ./...

fmt:
	gofmt -w .

backup:
	@mkdir -p backups
	sqlite3 $(DB_PATH) ".backup backups/pre-mig-$$(date +%Y%m%d-%H%M%S).db"

restore-test:
	@latest=$$(ls -1t backups/*.db 2>/dev/null | head -n 1); \
	test -n "$$latest" || (echo "No backup found"; exit 1); \
	sqlite3 "$$latest" "PRAGMA integrity_check;"

clean:
	rm -f $(BINARY) $(BINARY)-linux-amd64
