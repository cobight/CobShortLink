APP     := cob-short-link
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: help web build test check fmt vet dev clean docker

help:
	@echo "make web     构建前端到 web/dist"
	@echo "make build   构建前端并编译单二进制到 bin/$(APP)"
	@echo "make test    运行 Go 单元/集成测试"
	@echo "make check   gofmt + go vet + go test + 前端类型检查与构建"
	@echo "make dev     本地启动后端（需要 COB_SHORT_LINK_MASTER_KEY 与初始超管账号；本地自动生成 dev/.master-key）"
	@echo "make docker  构建 Docker 镜像"

web:
	cd web && npm ci --no-audit --no-fund && npm run build

build: web
	mkdir -p bin
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/$(APP) ./cmd/server

test:
	go test ./...

fmt:
	gofmt -w .

vet:
	go vet ./...

check:
	@files="$$(gofmt -l .)"; if [ -n "$$files" ]; then echo "gofmt required:"; echo "$$files"; exit 1; fi
	go vet ./...
	go test ./...
	cd web && npm run build

dev:
	@mkdir -p dev
	@if [ -z "$${COB_SHORT_LINK_MASTER_KEY:-}" ] && [ ! -s dev/.master-key ]; then openssl rand -base64 32 > dev/.master-key; fi
	COB_SHORT_LINK_MASTER_KEY="$${COB_SHORT_LINK_MASTER_KEY:-$$(cat dev/.master-key)}" \
	COB_SHORT_LINK_INIT_ADMIN_PASSWORD=$${COB_SHORT_LINK_INIT_ADMIN_PASSWORD:-devpassword123} \
	COB_SHORT_LINK_INIT_ADMIN_USERNAME=$${COB_SHORT_LINK_INIT_ADMIN_USERNAME:-admin} \
	COB_SHORT_LINK_ADMIN_PATH=$${COB_SHORT_LINK_ADMIN_PATH:-/admin} \
	go run ./cmd/server --config ./dev/config.json --data-dir ./dev/data --log-level debug

docker:
	docker build -f deploy/docker/Dockerfile --build-arg VERSION=$(VERSION) -t $(APP):$(VERSION) .

clean:
	rm -rf bin web/dist
