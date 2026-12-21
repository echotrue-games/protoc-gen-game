// 本文件负责生成流程：调用官方生成器、读取 proto 元数据、组装修改后的响应。
package main

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/pluginpb"
)

// generateResponse 在官方生成结果上修改标签，返回供 protoc 写盘的响应。
// req 用来读取文件和字段元数据，rawReq 是同一个请求尚未解码的原始字节。
// 子进程或请求初始化错误直接返回；单文件注入错误记录到 gen.Response().Error。
func generateResponse(req *pluginpb.CodeGeneratorRequest, rawReq []byte, cfg pluginConfig) (*pluginpb.CodeGeneratorResponse, error) {
	// 先委托官方工具生成标准 Go 代码，本插件不自行实现 protobuf 编解码代码生成。
	// 当前请求原样转发，尚未过滤 tags、id_alias 等本插件专有参数；
	// 显式传入这些参数时，官方生成器可能因无法识别参数而报错。
	baseResp, err := runBaseGenGo(cfg.protocGenGo, rawReq)
	if err != nil {
		return nil, err
	}
	// 子进程正常退出也可能通过响应的 Error 字段报告生成失败，需要单独检查。
	if baseResp.Error != nil {
		return nil, fmt.Errorf("protoc-gen-go: %s", *baseResp.Error)
	}

	// 用生成文件名索引源码，后面可按 protogen 推导出的文件名快速查找。
	baseFiles := make(map[string]string, len(baseResp.File))
	for _, file := range baseResp.File {
		if file.Name != nil && file.Content != nil {
			// schema.pb.go
			// log.Println(*file.Name)
			baseFiles[*file.Name] = *file.Content
		}
	}

	// protogen 将请求中的描述符整理为 Go 消息名、字段名和导入路径等元数据，
	// 并负责构建最终 CodeGeneratorResponse。
	gen, err := protogen.Options{}.New(req)
	if err != nil {
		return nil, err
	}
	// 向 protoc 声明支持 proto3 optional 字段，避免包含这类字段的请求被拒绝。
	gen.SupportedFeatures = uint64(pluginpb.CodeGeneratorResponse_FEATURE_PROTO3_OPTIONAL)

	for _, file := range gen.Files {
		// 请求中也包含导入依赖；只处理本次明确要求生成的文件。
		if !file.Generate {
			continue
		}

		// 使用 protogen 计算的前缀，匹配官方生成器处理 paths 等参数后的文件名。
		expectedName := file.GeneratedFilenamePrefix + ".pb.go"
		src, ok := baseFiles[expectedName]
		if !ok {
			// 保留当前行为：官方响应没有对应源码时跳过，不额外创建空文件。
			continue
		}

		// 使用真实的 proto 字段名决定标签值，避免仅凭 Go 字段名反推原始命名。
		fields := collectMessageFields(file)
		rewritten, err := injectStructTags(src, fields, cfg)
		if err != nil {
			// 保留文件名及底层原因；protogen 最终会将记录的错误放入响应。
			gen.Error(fmt.Errorf("inject tags %s: %w", expectedName, err))
			continue
		}

		// 写入内存中的生成文件；此处不会创建磁盘文件，最终由 protoc 落盘。
		out := gen.NewGeneratedFile(expectedName, file.GoImportPath)
		if _, err := out.Write([]byte(rewritten)); err != nil {
			gen.Error(err)
		}
	}

	return gen.Response(), nil
}

// runBaseGenGo 通过标准输入输出调用官方 protoc-gen-go。
// bin 是单个可执行文件路径，不是包含参数的 shell 命令；插件参数在 rawReq 中传递。
func runBaseGenGo(bin string, rawReq []byte) (*pluginpb.CodeGeneratorResponse, error) {
	if bin == "" {
		return nil, errors.New("empty protoc-gen-go binary")
	}

	// 不经过 shell；找不到可执行文件、权限不足或子进程非零退出都会返回错误。
	cmd := exec.Command(bin)
	cmd.Stdin = bytes.NewReader(rawReq)
	// stdout 保存二进制响应，stderr 保存诊断文本，两条通道必须分别接收。
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	// Run 等待子进程结束；失败时将 stderr 一并纳入错误，便于定位生成器问题。
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("run %s: %w (%s)", bin, err, strings.TrimSpace(stderr.String()))
	}

	// 即使子进程退出成功，也需要验证 stdout 确实是合法的 protobuf 响应。
	var resp pluginpb.CodeGeneratorResponse
	if err := proto.Unmarshal(stdout.Bytes(), &resp); err != nil {
		return nil, fmt.Errorf("unmarshal base response: %w", err)
	}
	return &resp, nil
}

// collectMessageFields 构建两级映射：
// Go 消息类型名 → Go 字段名 → proto 中声明的字段名。
// 例如 User → DisplayName → display_name；外层类型名也支持嵌套消息生成的 Go 名称。
func collectMessageFields(file *protogen.File) map[string]map[string]string {
	result := make(map[string]map[string]string)
	// 使用递归遍历消息树，因为 message 内还可以声明其他 message。
	var walk func(messages []*protogen.Message)
	walk = func(messages []*protogen.Message) {
		for _, message := range messages {
			// map 在描述符中表现为隐式 entry 消息，但在 Go 中生成的是 map 字段，
			// 不会产生需要单独修改标签的消息结构体，因此跳过该辅助描述符。
			if message.Desc.IsMapEntry() {
				continue
			}

			fields := make(map[string]string, len(message.Fields))
			for _, field := range message.Fields {
				// GoName 用于匹配 AST 中的字段；Desc.Name 保留 proto 原始命名。
				fields[field.GoName] = string(field.Desc.Name())
			}
			result[message.GoIdent.GoName] = fields
			walk(message.Messages)
		}
	}
	walk(file.Messages)
	return result
}
