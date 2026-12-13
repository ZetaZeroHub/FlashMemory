# FlashMemory

用于代码索引与检索的 Python SDK、MCP stdio 服务和 Go 命令启动器。

## 选择入口

- 已有函数描述，希望嵌入自己的程序或给助手调用，使用 Python SDK 或 MCP 服务。它们在目标目录下维护 Zvec 集合。
- 需要遍历整个仓库、分析调用关系或增量更新，使用 Go 命令。它同时维护 SQLite 和向量索引。两个入口请用独立的测试目录，避免混用编号、维度和写入锁。

## MCP stdio

```bash
python -m pip install 'flashmemory[mcp,zvec]'
python -m flashmemory.mcp_server
```

也可以将客户端启动命令设为 `fm-mcp`。用 `FM_DEFAULT_PROJECT` 指定一个已存在、允许写入的样例目录绝对路径，或在每次调用时传入 `project_dir`。启动器不需要 HTTP 端口。首次访问项目可能创建集合、下载并加载本地模型。

| 工具 | 样例参数 | 核验内容 |
| --- | --- | --- |
| `flashmemory_info` | `{}` | 查看 `embedding.dense_type` 与向量维度 |
| `flashmemory_index` | `{"func_id":"upload","text":"upload file","metadata":{"language":"go","file_path":"src/upload.go"}}` | 单条写入成功返回 `status=indexed`，相同标识覆盖原记录 |
| `flashmemory_search` | `{"query":"upload file","language":"go","top_k":1}` | 检查 `results[0].id` 和 `fields.file_path` |

如果诊断显示 `_FallbackDenseEmbedding`，只能用来验证流程。语义质量需要单独验证。遇到锁冲突，请先确认是否有其它进程仍在写同一集合，保留 LOCK 和索引数据。

## Go 命令

```bash
fm version
fm --engine zvec index /path/to/project
fm --engine zvec query "文件上传处理" --dir /path/to/project --mode hybrid --limit 3
```

首次运行 `fm` 可能从 GitHub Releases 下载平台二进制。Python SDK 与本机已缓存的 Go 版本可能不同，请用 `fm version` 核对。分析和关键词扩展均可能调用模型，请先确认代码共享范围、配置和费用。

[仓库](https://github.com/ZetaZeroHub/FlashMemory) · [索引与检索验收 Skill](https://github.com/ZetaZeroHub/FlashMemory/blob/master/skills/flashmemory-index-retrieval/SKILL.md) · [Go HTTP 接口](https://github.com/ZetaZeroHub/FlashMemory/blob/master/cmd/app/README.md)
