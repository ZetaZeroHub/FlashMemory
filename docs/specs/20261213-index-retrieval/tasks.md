# 验收任务

- [x] T001 在 pip-package/tests/test_mcp_retrieval.py 复现最小元数据写入、过滤与非法输入。
- [x] T002 在客户端实现元数据补齐与调用前校验。
- [x] T003 在 pip-package/tests/test_mcp_stdio.py 用 stdio 测试工具发现、两种元数据、更新和重开。
- [x] T004 在 MCP 服务兼容对象和 JSON 字符串，释放会话资源。
- [x] T005 在 internal/search/keyword_order_test.go 固定关键词排序、上限与片段范围。
- [x] T006 在检索实现中修正排序与越界片段。
- [x] T007 在 cmd/cli/query_flags_test.go 和 cmd/main/query_index_test.go 验证选项传递与索引识别。
- [x] T008 在两个命令入口修正参数和索引定位。
- [x] T009 核对候选版本与白名单打包方式。
- [x] T010 更新版本与操作指南，在外置盘隔离目录验收。

- [x] T011 使用两条正交向量复现余弦距离方向相反、融合分低于 0.1 的问题。
- [x] T012 在 Python Zvec 单路召回中将余弦距离换算成相似度，保留融合得分，在两个 CLI 查询入口使用一致的阈值。

## 本地验收记录

- Python 3.12、MCP 1.26.0、Zvec 0.3.1。SDK、集合保护、BM25 开关、发布清单、MCP 与分值方向共 39 项定向测试通过。使用构建后的 wheel 独立运行其中 12 项，通过两轮 stdio 会话验证工具发现、写入、更新、语言过滤和重开。
- 两条正交向量的原始余弦距离分别是 0 和 1。转换后同向相似度为 1，正交相似度为 0。真实 RRF 测试中第一名约 0.0328，第二名约 0.0323，保持高分优先。未做模型相关性评估。
- Go 1.23.6，串行运行 internal/search、internal/back、internal/index、cmd/cli、cmd/main 的 33 个顶层用例，全部通过。本机离线环境缺少 Cobra 下载归档，使用与 go.sum 校验一致的 v1.7.0 已展开源码和临时模块文件，未修改项目依赖文件。
- 本机编译 fm、fm_core 和 fm_http。验证了版本、命令帮助、非法上限与缺失索引。没有运行 HTTP 服务、训练或付费模型、生产数据、FAISS 服务或多平台构建。
- 白名单复制 Python 和 npm 源码后离线打包。wheel 14 个文件，sdist 19 个文件，npm 包 4 个文件。检查归档路径、wheel RECORD、常见凭据和本机路径，确认 Python 的 9 个模块与源码一致。未执行 npm 安装脚本。
- 公开发布需另行确认原生二进制、编译时嵌入的配置模板、已有 HTTP 写入接口及目标平台归档。Python 和 npm 启动器依赖 GitHub Releases 的原生包，包版本不能证明本机 Go 版本。

## 在隔离目录复验

```sh
python -m pytest -q -p no:cacheprovider pip-package/tests/test_mcp_retrieval.py pip-package/tests/test_mcp_stdio.py pip-package/tests/test_zvec_scores.py
go test -p 1 -count=1 -run '^(TestLegacyNullableProvenance|TestDeleteFile_.*|TestModuleAnalysisStartsAfterVectorRelease|TestZvecResetReleasesOldWriterBeforeReplacement|TestEnsureIndexDB|TestMemoryFaissWrapper_.*|TestZvecRequestSerialization|TestParseSearchResults|TestQueryPassesKeywordModelToCompletion|TestKeywordRankBeforeLimit|TestSnippetStaysInsideProject|TestCoreQueryArguments|TestExistingVectorPath|TestSelectedFileStaysInProject|TestKeywordNullableFields|TestCoreQueryScoreScale|TestInitialScanAndFileSelection)$' ./internal/search ./internal/back ./internal/index ./cmd/cli ./cmd/main
```

运行前使用隔离的 HOME 与临时目录。将候选 wheel 或源码目录 pip-package 放入测试进程的 PYTHONPATH，确认三个 Python 测试文件均无跳过。测试向量不需要远程模型。
