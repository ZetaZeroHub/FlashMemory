# 查看语法树

从仓库根目录选择与文件类型匹配的语言。以下命令仅解析本地示例文件。

```sh
go run ./cmd/tree -lang go -file ./cmd/fm/main.go
go run ./cmd/tree -lang js -file ./npm-package/bin/run.js
go run ./cmd/tree -lang py -file ./pip-package/flashmemory/client.py
```

也支持 `java` 和 `cpp`，请用 `-file` 指定相应源码路径。
