# MyMusicWebsite · 常用开发命令
#
# 说明：本机 Go 安装在仓库内的 .toolchain/（不入库），用 make 会自动指过去；
#      若系统已装 Go，可忽略 GO 相关变量直接执行。

GO ?= $(shell command -v go 2>/dev/null || echo $(CURDIR)/.toolchain/go/bin/go)
GOROOT ?= $(CURDIR)/.toolchain/go
GOPATH ?= $(CURDIR)/.toolchain/gopath
GOCACHE ?= $(CURDIR)/.toolchain/gocache
export GOROOT GOPATH GOCACHE

BINARY := mymusicwebsite

.PHONY: help build run vet test fmt admin-install admin-dev admin-build clean

help:
	@echo "make run            启动后端（:8080）"
	@echo "make build          编译单文件可执行程序 $(BINARY)"
	@echo "make vet            静态检查"
	@echo "make test           运行 Go 测试"
	@echo "make admin-install  安装管理后台依赖"
	@echo "make admin-dev      启动管理后台开发服务器（:5174，代理 /api → :8080）"
	@echo "make admin-build    构建管理后台到 Admin/dist"
	@echo "make clean          清理构建产物与本地数据"

build:
	$(GO) build -o $(BINARY) .

run:
	$(GO) run .

vet:
	$(GO) vet ./...

test:
	$(GO) test ./...

fmt:
	$(GO) fmt ./...

admin-install:
	cd Admin && npm install --cache /tmp/npmcache

admin-dev:
	cd Admin && npm run dev

admin-build:
	cd Admin && npm run build

clean:
	rm -f $(BINARY)
	rm -rf Admin/dist data
