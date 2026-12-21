// 本文件通过 Go AST 定位消息字段，再合并结构体标签，避免对整份源码做文本替换。
package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/printer"
	"go/token"
	"strconv"
	"strings"
)

// injectStructTags 修改已有 Go 源码中的消息字段标签，并返回格式化后的源码。
// msgFields 由 proto 元数据生成，用于排除普通结构体和 protobuf 内部辅助字段。
func injectStructTags(src string, msgFields map[string]map[string]string, cfg pluginConfig) (string, error) {
	// FileSet 保存源码位置信息；ParseComments 让原有注释参与解析和后续输出。
	// gen.pb.go 只是解析时使用的文件名，不会实际读取或创建这个文件。
	fset := token.NewFileSet()
	fileAST, err := parser.ParseFile(fset, "gen.pb.go", src, parser.ParseComments)
	if err != nil {
		return "", err
	}

	// Inspect 回调返回 true 表示继续遍历子节点，返回 false 表示停止深入当前节点。
	ast.Inspect(fileAST, func(node ast.Node) bool {
		// 只关注 type 声明中的结构体，并要求类型名存在于消息映射中。
		typeSpec, ok := node.(*ast.TypeSpec)
		if !ok {
			return true
		}
		structType, ok := typeSpec.Type.(*ast.StructType)
		if !ok {
			return true
		}
		fields, ok := msgFields[typeSpec.Name.Name]
		if !ok {
			return true
		}

		for _, field := range structType.Fields.List {
			// 跳过没有显式名字的嵌入字段，以及原本没有标签的字段。
			if len(field.Names) == 0 || field.Tag == nil {
				continue
			}

			goName := field.Names[0].Name
			// state、sizeCache 等生成器内部字段不在 proto 字段映射内。
			protoName, isMessageField := fields[goName]
			if !isMessageField {
				continue
			}

			// AST 中保存的是带外层引号的字符串字面量；
			// Unquote 去掉外层引号后，才能处理 protobuf:"..." 等标签内容。
			// 再检查 protobuf 标签，避免误改 oneof 容器等不符合条件的字段。
			rawTag, err := strconv.Unquote(field.Tag.Value)
			if err != nil || !strings.Contains(rawTag, `protobuf:"`) {
				continue
			}

			// 标签值使用转为小写的 proto 原名，保留已有下划线，不额外转换蛇形命名。
			// 例如 displayName 变为 displayname，而 display_name 仍是 display_name。
			tagValue := strings.ToLower(protoName)
			if strings.EqualFold(protoName, "id") || goName == "ID" {
				// id、Id、ID 等 proto 名统一使用配置中的 ID 别名。
				tagValue = cfg.idAlias
			}

			merged := mergeTagString(rawTag, cfg.tagKeys, tagValue, cfg.overwrite)
			// 写回 AST 时重新补上反引号，形成合法的 Go 结构体标签字面量。
			field.Tag.Value = "`" + merged + "`"
		}
		// 当前结构体的字段已处理完成，无须再逐个遍历它们的子节点。
		return false
	})

	// 先把 AST 打印为源码，再按 gofmt 规则整理缩进和字段对齐。
	var buf bytes.Buffer
	if err := printer.Fprint(&buf, fset, fileAST); err != nil {
		return "", err
	}
	formatted, err := format.Source(buf.Bytes())
	if err != nil {
		// 保留当前回退策略：格式化失败时返回 printer 的结果，不额外报错。
		return buf.String(), nil
	}
	return string(formatted), nil
}

// mergeTagString 为 keys 中的每个标签键添加 value，或按 overwrite 决定是否覆盖旧值。
// 例如已有 json:"id,omitempty" 时：
// overwrite=false 会保留原 json 标签；overwrite=true 会整体替换它，移除原来的 omitempty。
// 未在 keys 中指定的标签（通常包括 protobuf）保持原有内容和顺序。
func mergeTagString(existing string, keys []string, value string, overwrite bool) string {
	// 这里是针对生成代码的简单标签拆分，不是通用的 Go 标签解析器。
	// strings.Fields 按空白分隔，假定每个标签值内部没有空白字符。
	tokens := strings.Fields(existing)
	// 记录“标签键 → 原切片下标”，便于原地替换，避免改变已有标签的排列。
	present := make(map[string]int, len(tokens))
	for i, token := range tokens {
		if colon := strings.IndexByte(token, ':'); colon > 0 {
			present[token[:colon]] = i
		}
	}

	for _, key := range keys {
		// value 直接写入双引号内，当前实现未转义其中的引号或反斜杠。
		entry := fmt.Sprintf(`%s:"%s"`, key, value)
		if idx, ok := present[key]; ok {
			if overwrite {
				tokens[idx] = entry
			}
			continue
		}
		// 原先没有的标签追加到末尾；keys 通常已在配置解析阶段去重。
		tokens = append(tokens, entry)
	}
	return strings.Join(tokens, " ")
}
