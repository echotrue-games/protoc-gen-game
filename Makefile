# 工具默认从 PATH 查找；?= 表示调用方未设置变量时才使用该默认值。
# 例如：make test PROTOC_GEN_GO=D:/tools/protoc-gen-go.exe
GO ?= go
PROTOC ?= protoc
PROTOC_GEN_GO ?= protoc-gen-go

# 使用仓库现有示例作为输入；生成的 schema.pb.go 也放在 example 目录下。
EXAMPLE_DIR := example
EXAMPLE_PROTO := $(EXAMPLE_DIR)/schema.proto
PLUGIN_BINARY := protoc-gen-game.exe
# protoc 通过显式绝对路径调用刚编译的本地插件，避免误用 PATH 中的旧版本。
PLUGIN_PATH := $(abspath $(PLUGIN_BINARY))

# Windows 下默认使用临时目录保存 Go 构建缓存，避免默认缓存目录不可写。
# 已经通过环境变量或 make 参数提供 GOCACHE 时，?= 不会覆盖它。
ifeq ($(OS),Windows_NT)
GOCACHE ?= $(TEMP)/protoc-gen-game-gocache
export GOCACHE
endif

# 将 make 变量传给命令及其子进程；插件在 config.go 中通过 os.Getenv 读取它。
# export 只影响本次执行的进程树，不会永久修改系统环境变量。
export PROTOC_GEN_GO

# 声明为伪目标，避免同名文件存在时导致 make 跳过执行。
.PHONY: build test

# 构建当前包中的所有 Go 文件；关闭 VCS 信息嵌入，避免本地版本库状态影响构建。
# 这是 Makefile 的第一个普通目标，因此直接执行 make 等同于 make build。
build:
	$(GO) build -buildvcs=false -o "$(PLUGIN_BINARY)" .

# make test 会先完成 build，再依次执行以下两条命令，任一步失败都会停止。
# -I 指定 proto 导入根目录；paths=source_relative 让输出名相对该目录生成。
# --game_out 会调用上面显式指定的 protoc-gen-game 插件。
# 最后 go test ./... 会同时编译项目和刚生成的 example 包。
# 当前没有 _test.go 文件，因此主要验证构建与生成流程，尚未逐项断言标签值。
test: build
	$(PROTOC) -I "$(EXAMPLE_DIR)" --plugin=protoc-gen-game="$(PLUGIN_PATH)" --game_out=paths=source_relative:"$(EXAMPLE_DIR)" "$(EXAMPLE_PROTO)"
	$(GO) test ./...
