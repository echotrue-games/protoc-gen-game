# protoc-gen-game

`protoc-gen-game` 是一个用于生成 Go 代码的 Protocol Buffers 插件，适合需要统一 JSON、BSON 和 Redis 字段标签的游戏配置或数据模型。它先调用官方 `protoc-gen-go` 生成 `.pb.go` 文件，再通过 Go AST 修改消息字段的结构体标签。

## 功能与标签规则

- 默认为消息字段添加或覆盖 `json`、`bson`、`redis` 三种标签，保留原有 `protobuf` 标签。
- 标签值取 proto 字段名的小写形式，保留已有下划线；例如 `display_name` 保持不变，`displayName` 变为 `displayname`。
- 字段名为 `id`（忽略大小写），或生成的 Go 字段名为 `ID` 时，三种标签值均使用 `_id`。
- 默认覆盖已有标签的完整值，因此原有 JSON 标签中的 `omitempty` 会被移除。
- 遍历嵌套消息，跳过 protobuf 内部字段、map 的隐式 entry 消息，以及不带 `protobuf` 标签的字段。

例如，以下消息：

```proto
syntax = "proto3";

package game;
option go_package = "example.com/game/proto;gamepb";

message Player {
  int64 id = 1;
  string display_name = 2;
}
```

生成的 Go 结构体包含以下字段（省略内部字段和方法）：

```go
type Player struct {
    Id          int64  `protobuf:"varint,1,opt,name=id,proto3" json:"_id" bson:"_id" redis:"_id"`
    DisplayName string `protobuf:"bytes,2,opt,name=display_name,json=displayName,proto3" json:"display_name" bson:"display_name" redis:"display_name"`
}
```

这些标签供读取 Go struct tag 的库使用，例如标准库 `encoding/json`。`protojson` 根据 protobuf 描述符生成 JSON，不使用这里修改的 `json` 标签；添加 `redis` 标签也不会自动执行 Redis 读写。

## 环境要求

- Go 1.24.12 或更高版本，与 `go.mod` 的要求一致。
- Protocol Buffers 编译器 `protoc`。
- 官方 Go 插件 `protoc-gen-go`；建议使用与本项目 protobuf 依赖一致的 `v1.35.1`。
- GNU Make（可选，仅运行 Makefile 时需要）。

`protoc` 应位于 `PATH` 中。`protoc-gen-go` 可通过 `PATH` 查找，也可以使用环境变量指定路径。

## 安装与构建

安装官方插件：

```sh
go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.35.1
```

`go install` 默认将可执行文件放入 `go env GOPATH` 对应目录下的 `bin`；设置了 `GOBIN` 时使用该目录。将实际安装目录加入 `PATH`，或按下文设置 `PROTOC_GEN_GO`。

在本项目根目录构建插件。Windows / PowerShell：

```powershell
go build -buildvcs=false -o protoc-gen-game.exe .
```

Linux / macOS：

```sh
go build -buildvcs=false -o protoc-gen-game .
```

## 快速使用

在项目根目录执行以下命令，使用仓库中的 `example/schema.proto` 生成 `example/schema.pb.go`。该命令会覆盖已有的示例生成文件。

Windows / PowerShell：

```powershell
protoc -I example --plugin="protoc-gen-game=$((Get-Location).Path)/protoc-gen-game.exe" --game_out=paths=source_relative:example example/schema.proto
```

Linux / macOS：

```sh
protoc -I example --plugin="protoc-gen-game=$PWD/protoc-gen-game" --game_out=paths=source_relative:example example/schema.proto
```

`--game_out` 让 `protoc` 调用本插件；`paths=source_relative` 使输出路径相对于 `-I` 指定的 proto 导入根目录生成。用于自己的项目时，替换输入文件、导入目录和输出目录，并在 proto 中设置有效的 `option go_package`。输出根目录需要事先存在。

本插件已经调用 `protoc-gen-go` 生成 Go 消息代码，同一次生成无需再为相同文件指定 `--go_out`。插件通过 stdin/stdout 与 `protoc` 通信，应由 `protoc` 调用。

### 指定官方生成器路径

如果官方插件未加入 `PATH`，设置 `PROTOC_GEN_GO` 为可执行文件的路径，再运行上述生成命令。

Windows / PowerShell：

```powershell
$env:PROTOC_GEN_GO = 'D:/tools/protoc-gen-go.exe'
```

Linux / macOS：

```sh
export PROTOC_GEN_GO=/path/to/protoc-gen-go
```

该变量只接收可执行文件路径，不接收包含命令行参数的命令字符串。

## 配置与当前限制

配置解析器中定义了以下参数，但注册参数不代表当前完整生成流程均可使用：

| 参数 | 默认值 | 含义与当前状态 |
| --- | --- | --- |
| `paths` | `import`（官方生成器默认值） | 输出路径模式；示例使用 `paths=source_relative`。 |
| `tags` | `json,bson,redis` | 要注入的标签键；显式传参受下述限制。 |
| `id_alias` | `_id` | ID 字段的标签值；显式传参受下述限制。 |
| `overwrite` | `true` | 是否替换已有同名标签的完整值；显式传参受下述限制。 |
| `protoc_gen_go` | `PROTOC_GEN_GO` 环境变量，未设置时为 `protoc-gen-go` | 官方生成器路径；当前请通过环境变量设置。 |

当前实现会将原始生成请求直接转发给 `protoc-gen-go`，没有移除 `tags`、`id_alias`、`overwrite`、`protoc_gen_go` 等本插件专有参数。通过 `--game_out` 或 `--game_opt` 显式传入这些参数时，官方生成器会因无法识别参数而报错。建议使用默认标签配置，并通过 `PROTOC_GEN_GO` 设置生成器路径。

此外，参数解析直接以逗号分隔各项，没有转义规则，因此 `tags=json,bson` 也无法被解析为一个完整的标签列表。默认标签列表不受此问题影响。`module`、`M文件=导入路径` 等其他官方插件参数尚未被本插件的配置解析器接纳，不应假设可以直接透传。

标签处理针对消息结构体中已有 `protobuf` 标签的字段；普通 `oneof` 容器及其包装结构体不在当前处理范围内。本插件不生成 gRPC 服务代码。

## 使用 Makefile

在安装了 GNU Make 的环境中，可执行：

```sh
make build
make test
```

- `make` 或 `make build`：构建项目，输出 `protoc-gen-game.exe`（Makefile 在各平台均使用此文件名）。
- `make test`：先构建插件，再重新生成 `example/schema.pb.go`，最后运行 `go test ./...`。

工具路径可以通过 Make 变量覆盖，例如：

```sh
make test PROTOC_GEN_GO=D:/tools/protoc-gen-go.exe
```

可用变量包括 `GO`、`PROTOC`、`PROTOC_GEN_GO`。Windows 下 Makefile 默认将 `GOCACHE` 设置为临时目录中的 `protoc-gen-game-gocache`，已有环境变量或 Make 参数配置时保留该配置。

当前仓库没有 `_test.go` 文件，`make test` 主要验证构建和示例生成流程，尚未逐项断言标签结果。仅验证现有代码能否编译时，可运行 `go test ./...`。

## 项目结构

```text
.
├── main.go                # 插件入口，读取请求并返回响应
├── config.go              # 参数与环境变量解析
├── generator.go           # 调用官方生成器、收集字段元数据并组装响应
├── tags.go                # 通过 Go AST 合并结构体标签
├── example/
│   ├── schema.proto       # 示例消息定义
│   └── schema.pb.go       # 示例生成结果
├── Makefile               # 构建与示例生成检查
├── go.mod
└── LICENSE
```

## 常见问题

- **找不到 `protoc-gen-game`**：检查插件是否已构建，以及 `--plugin` 是否指向正确的可执行文件；也可以将插件所在目录加入 `PATH`。
- **`run protoc-gen-go` 报错或提示找不到可执行文件**：安装官方插件，检查 `PATH`，或设置 `PROTOC_GEN_GO` 为正确路径。
- **出现 `no such flag` 或 `unknown flag`**：检查是否传入了当前无法端到端使用的自定义参数，参见“配置与当前限制”。
- **提示无法确定 Go 导入路径**：在 proto 文件中设置有效的 `option go_package`，示例见上文。
- **零值字段开始出现在 JSON 中**：默认覆盖策略移除了 `omitempty`，这是使用 `encoding/json` 时的预期行为。

## 许可证

本项目采用 [MIT License](LICENSE)。
