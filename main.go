// protoc-gen-game 是 protoc 的 Go 代码生成插件。
//
// 一次调用的流程是：读取二进制请求 → 解析配置 → 调用官方生成器
// → 修改生成代码中的结构体标签 → 返回二进制响应。
// 本文件负责入口和标准输入输出；配置、生成过程、标签修改分别在
// config.go、generator.go、tags.go 中实现。
//
// 注意：stdout 是与 protoc 通信的数据通道，调试信息必须写入 stderr。
// 可以使用默认输出到 stderr 的 log.Printf，或 fmt.Fprintf(os.Stderr, ...)。
package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/pluginpb"
)

// main 统一处理顶层错误；内部函数返回 error，避免在处理途中直接退出。
func main() {
	if err := run(); err != nil {
		fail(err)
	}
}

// run 完成一次 protoc 插件调用。它不直接写磁盘，最终由 protoc
// 根据响应中的文件名和内容创建生成文件。
func run() error {
	// protoc 通过 stdin 发送序列化的 CodeGeneratorRequest，而不是文本参数。
	// 保留原始字节，后续可直接转交给官方 protoc-gen-go。
	rawReq, err := io.ReadAll(os.Stdin)
	if err != nil {
		return err
	}

	// 请求中包含 proto 文件描述、待生成文件列表，以及 --game_out/--game_opt 参数。
	var req pluginpb.CodeGeneratorRequest
	if err := proto.Unmarshal(rawReq, &req); err != nil {
		return err
	}

	// 调试示例（使用时需导入 log）：打印本次指定生成的 proto 文件列表。
	// log.Println(req.GetParameter(), req.GetFileToGenerate())

	// 参数来自 protoc 请求中的 Parameter 字段，不是当前进程的命令行参数。
	cfg, err := parseConfig(req.GetParameter())
	if err != nil {
		return err
	}

	// 调试示例：%+v 会同时显示结构体的字段名和值；默认 log 写入 stderr。
	// log.Printf("%+v\n", cfg)

	// 官方生成器先生成合法的 .pb.go，再由本插件注入配置指定的标签。
	resp, err := generateResponse(&req, rawReq, cfg)
	if err != nil {
		return err
	}

	// stdout 只能写入序列化后的 CodeGeneratorResponse。
	// 使用 fmt.Println 打印调试文本会混入协议数据，使 protoc 解析响应失败。
	outBytes, err := proto.Marshal(resp)
	if err != nil {
		return err
	}
	_, err = os.Stdout.Write(outBytes)
	return err
}

// fail 向 stderr 输出带程序名的错误信息，并用非零退出码通知 protoc 调用失败。
func fail(err error) {
	fmt.Fprintln(os.Stderr, filepath.Base(os.Args[0])+":", err)
	os.Exit(1)
}
