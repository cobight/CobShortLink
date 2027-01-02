APP     := cob-short-link
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: help web build test check fmt vet dev clean docker

help:
	@echo "make web     构建前端到 web/dist"
	@echo "make build   构建前端并编译单二进制到 bin/$(APP)"
	@echo "make test    运行 Go 单元/集成测试"
	@echo "make check   gofmt + go vet + go test + 前端类型检查与构建"
	@echo "make dev     本地启动后端（主密钥以 dev/config.json 为准，缺失时自动生成或使用 COB_SHORT_LINK_MASTER_KEY 并写回）"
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
	@key="$${COB_SHORT_LINK_MASTER_KEY:-}"; \
	if [ -z "$$key" ] && [ -s dev/.master-key ] && ! grep -q '"masterKey"' dev/config.json 2>/dev/null; then \
		key="$$(cat dev/.master-key)"; \
		echo "检测到旧 dev/.master-key，已作为本次环境变量主密钥使用；建议迁移到 dev/config.json 后删除旧文件。"; \
	fi; \
	COB_SHORT_LINK_MASTER_KEY="$$key" \
	COB_SHORT_LINK_INIT_ADMIN_PASSWORD=$${COB_SHORT_LINK_INIT_ADMIN_PASSWORD:-devpassword123} \
	COB_SHORT_LINK_INIT_ADMIN_USERNAME=$${COB_SHORT_LINK_INIT_ADMIN_USERNAME:-admin} \
	COB_SHORT_LINK_ADMIN_PATH=$${COB_SHORT_LINK_ADMIN_PATH:-/admin} \
	go run ./cmd/server --config ./dev/config.json --data-dir ./dev/data --log-level debug

docker:
	docker build -f deploy/docker/Dockerfile --build-arg VERSION=$(VERSION) -t $(APP):$(VERSION) .

clean:
	rm -rf bin web/dist
