---
name: flashmemory-index-retrieval
description: 核对 FlashMemory 项目索引、定位漏召回或旧结果，并用文件、行号和稳定标识复核选择性更新。支持 Go CLI 与 Python stdio MCP 两种独立入口。
---

# FlashMemory 索引与检索验收

先确认目标项目、允许的写入范围、可发送给模型的内容和可接受的费用。只读排查期间不要主动索引或发起模型请求。首轮验证优先使用没有业务数据的独立样例。

## 选对索引

- 对整个仓库建索引或按文件更新，使用 `fm index` 和 `fm query`。Go 核心同时依赖 SQLite 元数据和选定的向量引擎。
- 对已解析的单条函数写入向量，使用 `python -m flashmemory.mcp_server`。要求安装 `flashmemory[mcp,zvec]`。此入口不会为 Go 新建 SQLite 函数记录。两个入口使用不同测试目录，避免向量编号、模型维度和写入锁冲突。
- IDE 中的 `GET /api/tools/mcp` 返回 Go 服务的工具声明。Python stdio 客户端通过 `tools/list` 发现下面三个工具。两份清单的名称和用途不同。

## 检查 Go 项目

1. 核对 `fm version`、`fm query --help` 和目标目录。记录工作区分支与提交、待验证的相对文件和预期函数名。检查目标项目的 `.gitgo/code_index.db` 与 `.gitgo/zvec_collections/functions/` 是否存在。文件存在只能说明发现了索引痕迹。
2. 已获索引授权后按需执行下列命令。首次运行可能下载二进制、初始化配置或调用模型。涉及真实源代码时先核对授权范围。即便选用 keyword 模式也可能调用模型扩展关键词。

```sh
fm --engine zvec index /path/to/project
fm --engine zvec query "Upload_File" --dir /path/to/project --mode keyword --limit 3
fm --engine zvec query "upload file" --dir /path/to/project --mode hybrid --limit 3 --include-code
```

3. 记录排名、相对文件、函数名、行号和可用的来源锚点。只在允许查看代码片段时使用 `--include-code`。与当前源文件交叉核对。关键词搜索会按函数名、包名、描述三个字段分别给 3、2、1 的权重，结果数以跨函数和模块的总上限为准。
4. 若只有一个文件过期，确认可修改索引后运行 `fm --engine zvec index /path/to/project --file src/upload.go`。用相同查询和上限复测。验证改动后的函数能找到，已移除的名称不再出现，未变更的对照文件仍可查。未验证的项目不能标记为完成。

## 验证 Python stdio

将 `FM_DEFAULT_PROJECT` 设为已存在、允许写入的独立样例目录的绝对路径，仅传给本次测试进程。它是默认路径，调用方仍可显式指定项目。初始化会在目标目录下创建集合并可能加载或下载本地模型。使用 `tools/call` 依次调用以下工具，参数按 JSON 传入。

1. `flashmemory_info` 使用 `{}`。检查初始化状态、向量维度和 `embedding.dense_type`。出现 `_FallbackDenseEmbedding` 时只评估写入、过滤和重开。语义相关性另行验证。
2. `flashmemory_index` 使用 `{"func_id":"upload","text":"upload file","metadata":{"func_name":"Upload","language":"go","file_path":"src/upload.go","start_line":2,"end_line":4}}`。预期返回 `status=indexed`。
3. `flashmemory_search` 使用 `{"query":"upload file","language":"go","top_k":1}`。核对 `count`、`results[0].id` 和 `fields.file_path`。模块查询使用 `search_type=modules`，去掉函数专用的语言过滤。
4. 保持 `func_id` 不变，完整重发记录并更新路径。关闭会话，重开同一目录，重复查询，预期只返回更新后的路径。错误响应中的 `error` 与成功但无命中的 `count=0` 要分别处理。

## 遇到异常

出现锁冲突时先核对同一目录的活跃写入方，等待其结束或由持有方关闭。禁止删除 LOCK、清空 `.gitgo` 或强制重建。对缺失索引、维度不匹配、连接失败和空结果分别记录证据。报告只保留验收所需的样例、版本、结果与未验证项，省略口令、真实代码和本机绝对路径。
