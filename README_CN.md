<div align="center">

# ⚡ FlashMemory

**跨语言代码分析与语义搜索系统**

[![Go](https://img.shields.io/badge/Go-1.23.6+-00ADD8?style=flat&logo=go&logoColor=white)](https://go.dev)
[![Python](https://img.shields.io/badge/Python-3.8+-3776AB?style=flat&logo=python&logoColor=white)](https://python.org)
[![License](https://img.shields.io/badge/License-MIT-green?style=flat)](LICENSE)
[![Version](https://img.shields.io/badge/Version-0.4.6-blue?style=flat)]()

[English README](README.md)

</div>

---

## FlashMemory 是什么？

FlashMemory 通过 LLM 驱动的代码分析和向量搜索，为你的代码库建立索引，实现跨 Go、Python、JavaScript、Java、C++ 的**自然语言代码搜索**。

**核心能力：**

- 🔍 **混合搜索** — Dense（语义）+ Sparse（关键词）向量，RRF 融合排序
- 🧠 **LLM 分析** — 自动生成函数描述和重要性评分
- 📊 **知识图谱** — 函数调用关系和模块依赖可视化
- ⚡ **增量索引** — 基于 Git 的智能更新，仅重新索引变更文件
- 🔌 **MCP 集成** — 通过 Model Context Protocol 向 AI Agent 暴露搜索工具
- 🏎️ **Zvec 引擎** — 进程内向量数据库，无需外部服务
- 🛡️ **索引保护** — Zvec 打开失败会有限重试并保留原有数据，详见[可靠性](#可靠性)。

---

## 安装

```bash
# 安装 Python SDK（含本地向量模型，推荐）
python -m pip install 'flashmemory[embedding]'

# 基础 SDK 和 CLI 启动器。向量存储需要安装 zvec 扩展。
pip install flashmemory

# 全功能安装（含云端 Embedding）
python -m pip install 'flashmemory[full]'

# 从源码编译 Go CLI
go build -o fm cmd/fm/main.go
go build -o fm_core cmd/main/fm.go
go build -o fm_http cmd/app/fm_http.go
```

---

## 快速开始

### 命令行使用

发布包中的 `fm` 提供子命令，`fm_core` 直接接收底层参数。先确认目标项目、模型配置和调用费用。索引会写入项目的 `.gitgo` 目录，关键词扩展也可能调用模型。首次运行启动器可能下载发布包或初始化配置。

```bash
fm version
fm --engine zvec index /path/to/project
fm --engine zvec query "文件上传处理" --dir /path/to/project --mode hybrid --limit 5
fm --engine zvec index /path/to/project --file src/handlers/
fm --engine zvec query "Upload" --dir /path/to/project --mode keyword --limit 3 --include-code
```

[索引与检索验收 Skill](skills/flashmemory-index-retrieval/SKILL.md) 包含覆盖更新、重开和语言过滤的核验步骤。

### Python SDK

```python
from flashmemory import FlashMemoryClient

# Context Manager 方式（推荐）
with FlashMemoryClient(project_dir="/path/to/project") as client:
    # 语义搜索
    results = client.search("文件上传处理器", top_k=10)
    for r in results:
        print(f"{r['fields'].get('func_name')} → {r['score']:.3f}")

    # 按语言过滤
    results = client.search_functions("认证中间件", language="go")

    # 搜索模块级别
    results = client.search_modules("搜索引擎模块")

    # 生成向量
    vec = client.embed("搜索查询文本")

    # 添加函数到索引
    client.add_function("func_1", "处理文件上传", {
        "func_name": "UploadFile",
        "package": "handlers",
        "language": "go",
    })
```

### MCP 工具集成（AI Agent）

用 `python -m pip install 'flashmemory[mcp,zvec]'` 安装依赖，再用 `fm-mcp` 或 `python -m flashmemory.mcp_server` 启动 stdio 服务。用 `FM_DEFAULT_PROJECT` 指定已存在的样例目录绝对路径，或逐次传入 `project_dir`。该服务写入单条函数向量，不会同步构建 Go 的 SQLite 索引。请使用独立目录。Go 服务的 `GET /api/tools/mcp` 返回另一份 HTTP 工具声明。

```python
from flashmemory import get_mcp_tools, handle_mcp_tool_call

# 获取 MCP 工具定义，注册到 MCP Server
tools = get_mcp_tools()
# 包含三个工具：
# - flashmemory_search:  代码语义搜索
# - flashmemory_index:   添加函数到索引
# - flashmemory_info:    获取引擎诊断信息

# 处理 AI Agent 的工具调用
client_cache = {}  # 跨请求复用客户端
result = handle_mcp_tool_call(
    "flashmemory_search",
    {
        "project_dir": "/path/to/project",
        "query": "数据库连接池管理",
        "top_k": 5,
        "language": "go",
    },
    client_cache=client_cache,
)
for client in client_cache.values():
    client.close()
```

---

## 整体架构

```
┌──────────────────────────────────────┐
│  FlashMemoryClient (Python SDK)      │  高级 SDK API
├──────────────────────────────────────┤
│  SearchPipeline（检索管线）           │  召回 → 精排
│  EmbeddingProvider（嵌入提供器）      │  Dense + Sparse 向量生成
├──────────────────────────────────────┤
│  ZvecEngine（Collection 管理）       │  向量存储与检索
│  ZvecBridge（JSON-line 协议）        │  Go ↔ Python 进程间通信
├──────────────────────────────────────┤
│  Go 核心层                           │
│  Parser · Analyzer · Graph · Index   │  代码分析管线
│  Search · Ranking · Embedding        │  搜索与评分
├──────────────────────────────────────┤
│  存储层                              │
│  Zvec（HNSW + Sparse）· SQLite       │  向量 + 元数据
│  FAISS（传统兼容）· 文件系统          │  向后兼容
└──────────────────────────────────────┘
```

---

## 可靠性

Go 索引流程结束后释放 Zvec 桥进程。Python SDK 请用上下文管理器或显式调用 `close()`。同一项目只允许一个写入方。已有集合出现锁冲突或恢复错误时，SDK 最多尝试打开三次，失败后返回错误并保留原数据。先核对活动进程、目录和向量维度。不要手动删除 LOCK 或清空索引。

---

## fm_core 命令行参数

| 参数 | 默认值 | 说明 |
|------|--------|------|
| `-dir` | `.` | 要索引的项目目录 |
| `-query` | `""` | 自然语言查询（支持中英文） |
| `-engine` | _(回退到 `fm.yaml` 中 `zvec_config.engine`，默认 `zvec`)_ | 向量引擎：`zvec`（推荐）或 `faiss` |
| `-search_mode` | `auto` | 搜索模式：`semantic` / `keyword` / `hybrid` |
| `-force_full` | `false` | 强制全量索引，跳过增量检测 |
| `-branch` | `master` | Git 分支名 |
| `-commit` | `""` | 指定 commit hash |
| `-file` | `""` | 指定索引的文件或子目录 |
| `-limit` | `5` | 查询结果总数上限 |
| `-include_code` | `false` | 显示项目内代码片段 |
| `-query_only` | `false` | 仅查询模式，跳过索引构建 |

---

## HTTP API

启动 HTTP API 服务：

```bash
fm serve --port 5532
```

主要接口：

| 方法 | 路由 | 说明 |
|------|------|------|
| GET | `/api/health` | 健康检查 |
| POST | `/api/search` | 代码搜索（语义 / 关键词 / 混合） |
| POST | `/api/index` | 构建索引 |
| DELETE | `/api/index` | 删除索引 |
| POST | `/api/index/incremental` | 增量更新 |
| POST | `/api/index/check` | 检查索引状态 |
| POST | `/api/functions` | 函数列表 |
| POST | `/api/ranking` | 函数重要性评级 |
| POST | `/api/module-graphs/update` | 更新模块图谱（异步） |
| GET | `/c/config` | 获取配置 |
| PUT | `/c/config` | 更新配置 |

完整 API 文档见 [HTTP API 深度分析](docs/interfaces/http_api_deep_analysis.md)。

---

## 支持语言

| 语言 | 解析器 | 文件扩展名 |
|------|--------|------------|
| Go | AST | `.go` |
| Python | Tree-sitter | `.py` |
| JavaScript / TypeScript | Tree-sitter | `.js` `.ts` `.jsx` `.tsx` |
| Java | Tree-sitter | `.java` |
| C / C++ | Tree-sitter | `.c` `.cpp` `.h` `.hpp` |

---

## 配置文件

FlashMemory 使用 `fm.yaml` 进行项目配置：

```yaml
# LLM 配置
api_url: "https://api.openai.com/v1"
api_model: "gpt-4o-mini"
api_token: "sk-..."

# Zvec 向量引擎（推荐，v0.4.0+）
zvec_config:
  collection_path: ".gitgo/zvec_collections"  # 向量数据存储路径
  dimension: 384                               # 向量维度
  metric_type: "cosine"                        # 相似度计算方式
```

---

## 项目结构

```
flashmemory/
├── cmd/
│   ├── main/fm.go              # CLI 入口（含 -engine 参数）
│   ├── app/fm_http.go          # HTTP API 服务器
│   └── cli/                    # Cobra 子命令
├── internal/
│   ├── parser/                 # 多语言代码解析
│   ├── analyzer/               # LLM 智能分析
│   ├── graph/                  # 知识图谱构建
│   ├── index/                  # SQLite + 向量索引（Zvec/FAISS）
│   ├── search/                 # 搜索引擎
│   ├── embedding/              # 向量嵌入生成
│   ├── ranking/                # 函数重要性评分
│   └── module_analyzer/        # 异步模块分析
├── pip-package/flashmemory/    # Python SDK
│   ├── zvec_engine.py          # Zvec Collection 管理
│   ├── zvec_bridge.py          # subprocess 通信协议（15 actions）
│   ├── embedding_provider.py   # 多源 Embedding 抽象
│   ├── search_pipeline.py      # 两阶段检索管线
│   └── client.py               # FlashMemoryClient + MCP 工具
├── config/                     # 配置管理
├── docs/                       # 文档目录
│   ├── guides/
│   │   ├── zvec_integration_guide_cn.md   # Zvec 集成指南（中文）
│   │   ├── zvec_integration_guide.md      # Zvec Integration Guide (EN)
│   │   └── release_guide.md               # 构建与发布指南
│   └── interfaces/
│       └── http_api_deep_analysis.md      # HTTP API 深度分析
└── fm.yaml                     # 项目配置文件
```

---

## 文档索引

| 文档 | 说明 |
|------|------|
| [Zvec 集成指南（中文）](docs/guides/zvec_integration_guide_cn.md) | Zvec 引擎、混合搜索、Embedding、SDK、MCP 完整中文指南 |
| [Zvec Integration Guide (EN)](docs/guides/zvec_integration_guide.md) | English version of the Zvec integration guide |
| [HTTP API 深度分析](docs/interfaces/http_api_deep_analysis.md) | 完整 HTTP API 参考及调用链分析 |
| [发布指南](docs/guides/release_guide.md) | 构建和发布说明 |
| [文档总目录](docs/INDEX.md) | 跨所有 docs 子目录的导航入口 |

---

## 开源协议

MIT License — 详见 [LICENSE](LICENSE)。
