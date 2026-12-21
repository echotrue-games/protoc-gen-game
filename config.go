// 本文件解析插件配置；它不执行生成器，也不修改生成代码。
package main

import (
	"flag"
	"os"
	"strings"
)

// pluginConfig 保存标签注入与官方生成器调用所需的配置。
type pluginConfig struct {
	protocGenGo string   // 官方 protoc-gen-go 的可执行文件名或完整路径。
	tagKeys     []string // 需要添加或覆盖的标签键，例如 json、bson、redis。
	idAlias     string   // ID 字段使用的标签值，默认是 _id。
	overwrite   bool     // 同名标签已存在时，是否替换它的值及原有选项。
}

// parseConfig 将 protoc 请求中的 Parameter 字符串转换为插件配置。
// 生成器路径的优先级为：显式 protoc_gen_go 参数 > PROTOC_GEN_GO 环境变量 > 默认值。
// 当前函数只支持已注册的参数；实际覆盖策略还受 main.go 中强制赋值的影响。
func parseConfig(param string) (pluginConfig, error) {
	// 空参数时直接使用这组默认值；每次调用都会建立独立配置。
	cfg := pluginConfig{
		protocGenGo: "protoc-gen-go",
		tagKeys:     []string{"json", "bson", "redis"},
		idAlias:     "_id",
		overwrite:   true,
	}
	// Makefile 中的 export PROTOC_GEN_GO 使插件进程可以在这里读取该变量。
	if envBin := os.Getenv("PROTOC_GEN_GO"); envBin != "" {
		cfg.protocGenGo = envBin
	}

	if param == "" {
		return cfg, nil
	}

	// 使用独立 FlagSet，避免与进程的全局 flag 混用。
	// ContinueOnError 表示解析失败时返回错误，由入口决定如何结束程序。
	// flag 的诊断信息默认写入 stderr，不会污染插件的 stdout。
	fs := flag.NewFlagSet("protoc-gen-game", flag.ContinueOnError)
	var (
		paths     string // 兼容 protoc 传入的 paths=source_relative
		tagsRaw   string
		genGoBin  string
		idAlias   string
		overwrite bool
	)
	fs.StringVar(&paths, "paths", "", "ignored, handled by protoc-gen-go")
	fs.StringVar(&tagsRaw, "tags", "json,bson,redis", "comma-separated struct tag keys")
	fs.StringVar(&genGoBin, "protoc_gen_go", cfg.protocGenGo, "path to protoc-gen-go binary")
	fs.StringVar(&idAlias, "id_alias", cfg.idAlias, "tag name for ID field")
	// 注意：有参数时，这里的默认值是 false，随后会回写 cfg.overwrite；
	// 无参数时则在前面直接返回默认配置中的 true。入口目前会统一强制为 true。
	fs.BoolVar(&overwrite, "overwrite", true, "overwrite existing tags if present")

	// protoc 用逗号分隔参数，例如 paths=source_relative,overwrite=true。
	// flag 包接收的是 -key=value 形式，因此需要逐项转换。
	// 当前拆分方式没有转义规则；直接传 tags=json,bson 会将 bson 拆成另一项，
	// 不能把它当作一个完整的标签列表。默认标签列表不经过这里的参数拆分。
	parts := strings.Split(param, ",")
	var kvArgs []string
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		// paths 由官方生成器和 protogen 解释，本插件不重复解析。
		// 此处只跳过本地 flag 解析，请求本身仍保留该参数。
		if part == "paths=source_relative" || strings.HasPrefix(part, "paths=") {
			continue
		}
		kvArgs = append(kvArgs, "-"+part)
	}
	if err := fs.Parse(kvArgs); err != nil {
		return cfg, err
	}

	// 将 flag 解析出的局部变量写回配置；空路径不会清除已有默认值。
	if genGoBin != "" {
		cfg.protocGenGo = genGoBin
	}
	cfg.idAlias = idAlias
	cfg.overwrite = overwrite
	cfg.tagKeys = parseTagKeys(tagsRaw)
	return cfg, nil
}

// parseTagKeys 清理标签键列表：去掉首尾空白、空项和重复项，并保留首次出现顺序。
// 例如 " json, bson, json " 得到 ["json", "bson"]。
// 没有有效项时回退到默认标签；当前实现不能通过空列表关闭标签注入。
func parseTagKeys(raw string) []string {
	var keys []string
	// map 用作集合；struct{} 不携带额外数据，只用于记录某个键是否出现过。
	seen := make(map[string]struct{})
	for _, key := range strings.Split(raw, ",") {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		keys = append(keys, key)
	}
	if len(keys) == 0 {
		return []string{"json", "bson", "redis"}
	}
	return keys
}
