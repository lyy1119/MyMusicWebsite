# MyMusicWebsite · 开发与构建命令
#
# 说明：本机 Go 安装在仓库内的 .toolchain/（已 gitignore），make 会自动指过去；
#      若系统已装 Go，可用 `make GO=$(command -v go)` 或直接 export PATH 后用系统 Go。

GO ?= $(shell command -v go 2>/dev/null || echo $(CURDIR)/.toolchain/go/bin/go)
GOROOT ?= $(CURDIR)/.toolchain/go
GOPATH ?= $(CURDIR)/.toolchain/gopath
GOCACHE ?= $(CURDIR)/.toolchain/gocache
export GOROOT GOPATH GOCACHE

BINARY  := mymusicwebsite
DIST    := dist
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
# 静态编译：不依赖 libc，可直接丢进 scratch/alpine；-s -w 去掉符号表，-trimpath 去掉本机路径
LDFLAGS := -s -w -X main.version=$(VERSION)
BUILDFLAGS := -trimpath -ldflags "$(LDFLAGS)"

IMAGE   ?= mymusicwebsite:local

.PHONY: help build build-linux build-all web-package docker-artifacts docker-build-prebuilt run vet test fmt check admin-install admin-dev admin-build web-install web-dev web-build frontend-build docker-build docker-run docker-up docker-down clean

help:
	@echo "make build          本机静态编译到 ./$(BINARY)"
	@echo "make build-linux    linux/amd64 静态编译到 dist/"
	@echo "make build-all      linux/amd64 + linux/arm64 + darwin/arm64 静态编译"
	@echo "make run            启动后端（:8080）"
	@echo "make check          vet + 单测（提交前跑这个）"
	@echo "make admin-install  安装管理后台依赖"
	@echo "make admin-dev      管理后台开发服务器（:5174，代理 /api → :8080）"
	@echo "make admin-build    构建管理后台到 Admin/dist"
	@echo "make web-install    安装主站 PWA 依赖"
	@echo "make web-dev        主站 PWA 开发服务器（:5173）"
	@echo "make web-build      构建主站 PWA 到 Web/dist"
	@echo "make web-package    把 Web/dist + Admin/dist 打成可直接解压使用的静态资源包"
	@echo "make frontend-build 一次构建管理台 + 主站"
	@echo "make docker-artifacts 构建当前平台的前端产物与二进制到 dist/docker/<arch>/"
	@echo "make docker-build   一键构建镜像（容器内编译前端 + Go）"
	@echo "make docker-build-prebuilt 装配式构建（复用 docker-artifacts，更快）"
	@echo "make docker-up      docker compose 起 app + redis"
	@echo "make clean          清理构建产物"

build:
	CGO_ENABLED=0 $(GO) build $(BUILDFLAGS) -o $(BINARY) .
	@echo "built ./$(BINARY) ($(VERSION))"

build-linux:
	@mkdir -p $(DIST)
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GO) build $(BUILDFLAGS) -o $(DIST)/$(BINARY)-linux-amd64 .
	@ls -lh $(DIST)/$(BINARY)-linux-amd64

build-all:
	@mkdir -p $(DIST)
	CGO_ENABLED=0 GOOS=linux  GOARCH=amd64 $(GO) build $(BUILDFLAGS) -o $(DIST)/$(BINARY)-linux-amd64 .
	CGO_ENABLED=0 GOOS=linux  GOARCH=arm64 $(GO) build $(BUILDFLAGS) -o $(DIST)/$(BINARY)-linux-arm64 .
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 $(GO) build $(BUILDFLAGS) -o $(DIST)/$(BINARY)-darwin-arm64 .
	@ls -lh $(DIST)

run:
	$(GO) run .

vet:
	$(GO) vet ./...

test:
	$(GO) test ./...

fmt:
	$(GO) fmt ./...

check: vet test
	@echo "check passed"

admin-install:
	cd Admin && npm install --cache /tmp/npmcache

admin-dev:
	cd Admin && npm run dev

admin-build:
	cd Admin && npm run build

web-install:
	cd Web && npm install --cache /tmp/npmcache

web-dev:
	cd Web && npm run dev

web-build:
	cd Web && npm run build

frontend-build: admin-build web-build

# 把前端产物打成发布包：解压到二进制所在目录后即可直接运行
web-package: frontend-build
	@mkdir -p $(DIST)/web-pkg/Web $(DIST)/web-pkg/Admin
	@cp -r Web/dist $(DIST)/web-pkg/Web/dist
	@cp -r Admin/dist $(DIST)/web-pkg/Admin/dist
	@printf '%s\n' \
	  '把 Web 与 Admin 两个目录整体放到「启动二进制时的当前工作目录」下：' \
	  '' \
	  '  <你的目录>/' \
	  '  ├── $(BINARY)-$(VERSION)' \
	  '  ├── Web/dist/...' \
	  '  └── Admin/dist/...' \
	  '' \
	  '然后在该目录执行：./$(BINARY)-$(VERSION)' \
	  '' \
	  '若想放到别处，用环境变量指定：' \
	  '  WEB_DIST=/path/to/Web/dist ADMIN_DIST=/path/to/Admin/dist' \
	  > $(DIST)/web-pkg/README-放置说明.txt
	@tar -czf $(DIST)/mymusicwebsite-web-$(VERSION).tar.gz -C $(DIST)/web-pkg .
	@( command -v zip >/dev/null && cd $(DIST)/web-pkg && zip -qr ../mymusicwebsite-web-$(VERSION).zip . ) || true
	@ls -lh $(DIST)/mymusicwebsite-web-$(VERSION).*


# 组装镜像所需的构建上下文：当前平台的前端产物 + 静态二进制
# 目录结构与 CI 一致：dist/docker/<arch>/{mymusicwebsite,mymusicwebsite-Web,mymusicwebsite-Admin}
docker-artifacts: frontend-build
	@ARCH=$$(go env GOARCH 2>/dev/null || echo amd64); \
	mkdir -p dist/docker/$$ARCH; \
	CGO_ENABLED=0 GOOS=linux GOARCH=$$ARCH $(GO) build $(BUILDFLAGS) -o dist/docker/$$ARCH/mymusicwebsite . ; \
	rm -rf dist/docker/$$ARCH/mymusicwebsite-Web dist/docker/$$ARCH/mymusicwebsite-Admin; \
	mkdir -p dist/docker/$$ARCH/mymusicwebsite-Web dist/docker/$$ARCH/mymusicwebsite-Admin; \
	cp -r Web/dist dist/docker/$$ARCH/mymusicwebsite-Web/dist; \
	cp -r Admin/dist dist/docker/$$ARCH/mymusicwebsite-Admin/dist; \
	test -f dist/docker/$$ARCH/mymusicwebsite-Web/dist/index.html; \
	test -f dist/docker/$$ARCH/mymusicwebsite-Admin/dist/index.html; \
	du -sh dist/docker/$$ARCH

# 一键构建：容器内完成前端 + Go 构建，任何机器上都能直接跑
docker-build:
	docker build -t $(IMAGE) .

# 装配式构建：复用 docker-artifacts 的产物，构建更快（CI 用的就是这条路）
docker-build-prebuilt: docker-artifacts
	docker build -f Dockerfile.prebuilt -t $(IMAGE) .

docker-run:
	docker run --rm -p 8080:8080 -v "$(CURDIR)/data:/data" --env-file .env $(IMAGE)

docker-up:
	docker compose up -d --build

docker-down:
	docker compose down

clean:
	rm -f $(BINARY)
	rm -rf $(DIST) Admin/dist Web/dist data
