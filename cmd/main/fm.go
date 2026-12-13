package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/kinglegendzzh/flashmemory/cmd/common"
	"github.com/kinglegendzzh/flashmemory/config"
	"github.com/kinglegendzzh/flashmemory/internal/analyzer"
	"github.com/kinglegendzzh/flashmemory/internal/embedding"
	"github.com/kinglegendzzh/flashmemory/internal/graph"
	"github.com/kinglegendzzh/flashmemory/internal/index"
	"github.com/kinglegendzzh/flashmemory/internal/llm"
	"github.com/kinglegendzzh/flashmemory/internal/parser"
	"github.com/kinglegendzzh/flashmemory/internal/router"
	"github.com/kinglegendzzh/flashmemory/internal/search"
	"github.com/kinglegendzzh/flashmemory/internal/utils"
	"github.com/kinglegendzzh/flashmemory/internal/utils/logs"
	"github.com/kinglegendzzh/flashmemory/internal/visualize"
)

func resolveSearchMode(query, searchMode string) (string, router.IntentDecision) {
	if strings.EqualFold(strings.TrimSpace(searchMode), "") || strings.EqualFold(searchMode, router.SearchModeAuto) {
		decision := router.RouteQuery(query)
		return decision.SearchMode, decision
	}
	return searchMode, router.IntentDecision{
		Intent:     "manual_override",
		SearchMode: searchMode,
		Confidence: 1.0,
		Signals:    []string{"manual_search_mode"},
		Reason:     "search_mode provided by caller",
	}
}

// Zvec persists a collection directory instead of a legacy index marker.
func existingVectorPath(gitgoDir string, useZvec, useFaiss bool) (string, bool) {
	if useZvec {
		root := filepath.Join(gitgoDir, "zvec_collections")
		info, err := os.Stat(filepath.Join(root, "functions"))
		return root, err == nil && info.IsDir()
	}
	paths := []string{"code_index.faiss"}
	if !useFaiss {
		paths = append([]string{"code_index.local"}, paths...)
	}
	for _, name := range paths {
		path := filepath.Join(gitgoDir, name)
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return path, true
		}
	}
	return "", false
}

func needsFullScan(hasIndex, incremental, force bool) bool {
	return force || (!hasIndex && !incremental)
}

func selectedPath(project, relative string) (string, error) {
	invalid := fmt.Errorf("%s", common.I18n("索引目标必须在项目目录内", "The index target must be inside the project"))
	if !filepath.IsLocal(relative) {
		return "", invalid
	}
	root, err := filepath.EvalSymlinks(project)
	if err != nil {
		return "", err
	}
	target := filepath.Join(project, relative)
	actual, err := filepath.EvalSymlinks(target)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(root, actual)
	if err != nil || !filepath.IsLocal(rel) {
		return "", invalid
	}
	return target, nil
}

func coreSearchOptions(useZvec bool, mode string, limit int, includeCode bool, keywordModel string) search.SearchOptions {
	minScore := float32(0.1)
	if useZvec {
		// Match the HTTP search path. Valid RRF scores are often below 0.1.
		minScore = 0
	}
	return search.SearchOptions{
		Limit: limit, IncludeCode: includeCode, MinScore: minScore,
		SearchMode: mode, KeywordModel: keywordModel,
	}
}

func main() {
	// 提前嗅探 lang 参数，以便在定义 flag 时能判断语言
	for i, arg := range os.Args {
		if arg == "-lang" || arg == "--lang" {
			if i+1 < len(os.Args) {
				common.SetLang(os.Args[i+1])
			}
		} else if strings.HasPrefix(arg, "-lang=") {
			common.SetLang(strings.TrimPrefix(arg, "-lang="))
		} else if strings.HasPrefix(arg, "--lang=") {
			common.SetLang(strings.TrimPrefix(arg, "--lang="))
		}
	}

	i18nFlag := func(zhStr, enStr string) string {
		if common.IsZH() {
			return zhStr
		}
		return enStr
	}

	langFlag := flag.String("lang", "", i18nFlag("指定语言 (zh/en)", "Target language (zh/en)"))
	_ = langFlag // keep declared

	// 命令行参数
	projDir := flag.String("dir", ".", i18nFlag("要建立索引或分析的项目目录路径", "Path to the project directory to index"))
	query := flag.String("query", "", i18nFlag("用于搜索代码库的自然语言查询", "Natural language query to search the codebase"))
	faissType := flag.String("faiss", "cpu", i18nFlag("Faiss 版本: 'cpu' 或 'gpu'", "Type of faiss: 'cpu' or 'gpu'"))
	searchMode := flag.String("search_mode", "auto", i18nFlag("搜索模式: auto, semantic, keyword, hybrid", "Search mode: auto, semantic, keyword, hybrid"))
	forceFullIndex := flag.Bool("force_full", false, i18nFlag("强制进行全量索引", "Force full indexing, ignore incremental updates"))
	commitHash := flag.String("commit", "", i18nFlag("指定特定的commit hash进行索引", "Specify commit hash for indexing"))
	branchName := flag.String("branch", "master", i18nFlag("指定分支名称", "Specify branch name"))
	queryOnly := flag.Bool("query_only", false, i18nFlag("仅执行查询操作，跳过构建", "Execute query only, skip indexing"))
	queryLimit := flag.Int("limit", 5, common.I18n("返回结果数量", "Number of results"))
	includeCode := flag.Bool("include_code", false, common.I18n("结果中包含代码片段", "Include code snippets"))
	onlyVectors := flag.Bool("only_vectors", false, i18nFlag("仅构建向量索引，跳过解析和LLM分析", "Only rebuild vector indexes, skipping parsing and LLM"))
	faissServicePath := flag.String("faiss_path", "", i18nFlag("指定 FAISSService 目录绝对路径", "Specify FAISSService absolute path"))
	filePath := flag.String("file", "", i18nFlag("定量更新的文件或文件夹", "Specify file or dir for partial update"))
	ingestPath := flag.String("ingest", "", i18nFlag("摄取文档文件或文件夹（支持 md/markdown/txt/rst/pdf/pptx/docx/image）", "Ingest document file or directory (supports md/markdown/txt/rst/pdf/pptx/docx/image)"))
	useFaiss := flag.Bool("use_faiss", false, i18nFlag("使用 Faiss 原生索引存储", "Use Faiss native index storage"))
	engineType := flag.String("engine", "", i18nFlag("向量引擎类型: zvec, faiss", "Vector engine type: zvec, faiss"))
	flag.Parse()
	if *queryLimit <= 0 {
		log.Fatal(common.I18n("返回结果数量必须大于零", "The result limit must be positive"))
	}

	if *ingestPath != "" {
		if *filePath != "" {
			log.Fatalf("参数冲突：-ingest 与 -file 不能同时使用")
		}
		*filePath = *ingestPath
		log.Printf("Ingest mode enabled, target: %s", *filePath)
	}

	cfg, cfgErr := config.LoadConfig()
	if cfgErr != nil {
		log.Fatalf("%s: %v", common.I18n("读取配置失败", "Failed to load configuration"), cfgErr)
	}
	if *engineType == "" {
		*engineType = config.GetEngine()
	}

	// 判断是否使用 Zvec 引擎
	useZvec := *engineType == "zvec"
	if useZvec {
		log.Println("使用 Zvec 向量引擎 (subprocess stdin/stdout 模式)")
	}

	// 获取FAISSService目录的路径
	var faissServiceDir string

	// Zvec 模式下跳过 FAISS 服务启动
	if !useZvec {
		// （优先级最高）从命令行参数获取绝对路径
		if *faissServicePath != "" {
			// 检查用户提供的路径是否存在
			if _, err := os.Stat(*faissServicePath); err == nil {
				faissServiceDir = *faissServicePath
				log.Printf("正在从命令行参数获取FAISSService目录: %s", faissServiceDir)
			} else {
				log.Printf("警告：命令行指定的FAISSService目录 %s 不存在或无法访问: %v", *faissServicePath, err)
			}
		}

		// 如果方法4未找到，继续尝试其他方法
		if faissServiceDir == "" {
			// 方法1：尝试从源文件路径获取（适用于go run）
			sourceDir, err := utils.GetSourceFileDir()
			log.Printf("正在从源文件路径获取FAISSService目录: %s", sourceDir)
			if err == nil {
				// 检查源文件目录下是否存在FAISSService
				tempDir := filepath.Join(sourceDir, "FAISSService")
				if _, err := os.Stat(tempDir); err == nil {
					faissServiceDir = tempDir
					log.Printf("从源文件目录找到FAISSService: %s", faissServiceDir)
				}
			}
		}

		// 方法2：如果方法1失败，尝试从可执行文件路径获取（适用于编译后的二进制文件）
		if faissServiceDir == "" {
			execPath, err := os.Executable()
			if err != nil {
				log.Fatalf("无法获取可执行文件路径: %v", err)
			}
			execDir := filepath.Dir(execPath)
			tempDir := filepath.Join(execDir, "FAISSService")
			log.Printf("正在从可执行文件路径获取FAISSService目录: %s", execDir)
			if _, err := os.Stat(tempDir); err == nil {
				faissServiceDir = tempDir
				log.Printf("从可执行文件目录找到FAISSService: %s", faissServiceDir)
			}
		}

		// 方法3：如果前两种方法都失败，尝试从当前工作目录获取
		if faissServiceDir == "" {
			cwd, err := os.Getwd()
			if err != nil {
				log.Fatalf("无法获取当前工作目录: %v", err)
			}
			log.Printf("正在从当前工作目录获取FAISSService目录: %s", cwd)
			tempDir := filepath.Join(cwd, "cmd", "main", "FAISSService")
			if _, err := os.Stat(tempDir); err == nil {
				faissServiceDir = tempDir
				log.Printf("从当前工作目录找到FAISSService: %s", faissServiceDir)
			}
		}

		// 如果所有方法都失败，报错退出
		if faissServiceDir == "" {
			log.Fatalf("无法找到FAISSService目录，请确保FAISSService目录存在于源文件目录或可执行文件目录下")
		}

		// 检查Python环境
		if err := utils.CheckPythonEnvironment(*faissType, faissServiceDir); err != nil {
			log.Fatalf("Python环境检查失败: %v", err)
		}

		// 启动Faiss服务
		faissProcess, err := utils.StartFaissService(faissServiceDir)
		if err != nil {
			log.Fatalf("启动Faiss服务失败: %v", err)
		}

		// 确保在程序结束时停止Faiss服务
		defer utils.StopFaissService(faissProcess)

		log.Println("正在启动Faiss服务...")

		// 轮询检测Faiss服务状态
		maxRetries := 60
		retryInterval := time.Second
		for i := 0; i < maxRetries; i++ {
			resp, err := http.Get(index.DefaultFaissServerURL + "/health")
			if err == nil && resp.StatusCode == http.StatusOK {
				resp.Body.Close()
				log.Println("Faiss服务已成功启动")
				break
			}
			if i == maxRetries-1 {
				log.Fatalf("Faiss服务启动超时，超过%d秒仍未响应", maxRetries)
			}
			log.Printf("等待Faiss服务启动... (尝试 %d/%d)", i+1, maxRetries)
			time.Sleep(retryInterval)
		}
	} else {
		log.Println("Zvec 模式: 跳过 FAISS HTTP 服务启动")
	}

	// 创建.gitgo目录用于存储
	gitgoDir := filepath.Join(*projDir, ".gitgo")

	// 索引文件路径
	indexDBPath := filepath.Join(gitgoDir, "code_index.db")
	faissIndexPath, hasVectorIndex := existingVectorPath(gitgoDir, useZvec, *useFaiss)
	//faissMetaPath := filepath.Join(gitgoDir, "code_index.faiss.meta")

	// 检查是否为仅查询模式
	if *queryOnly {
		// 检查.gitgo目录和索引文件是否存在
		if _, err := os.Stat(gitgoDir); os.IsNotExist(err) {
			log.Fatalf("错误：仅查询模式需要已有的索引文件，但.gitgo目录不存在。请先运行索引构建。")
		}
		if _, err := os.Stat(indexDBPath); os.IsNotExist(err) {
			log.Fatalf("错误：仅查询模式需要已有的索引文件，但索引数据库文件不存在。请先运行索引构建。")
		}
		if !hasVectorIndex {
			log.Fatal(common.I18n("未找到所选引擎的向量索引，请先构建索引。", "No vector index for the selected engine. Build an index first."))
		}

		// 如果没有提供查询参数，提示用户
		if *query == "" {
			log.Fatalf("错误：仅查询模式需要提供查询参数。请使用 -query 参数指定查询内容。")
		}

		log.Println("仅查询模式：跳过索引构建，直接加载现有索引...")

		// 打开数据库
		db, err := index.EnsureIndexDB(*projDir)
		if err != nil {
			log.Fatalf("打开索引数据库失败: %v", err)
		}
		defer db.Close()

		// 确保storage_path是绝对路径
		absGitgoDir, err := filepath.Abs(gitgoDir)
		if err != nil {
			log.Fatalf("获取gitgo目录绝对路径失败: %v", err)
		}

		dim := config.ResolveVectorDim(*engineType, cfg)

		// 创建FaissWrapper，传入存储路径选项
		faissOptions := map[string]interface{}{
			"storage_path":    absGitgoDir,
			"server_url":      index.DefaultFaissServerURL,
			"index_id":        *projDir,
			"collection_path": filepath.Join(absGitgoDir, "zvec_collections"),
			"python_path":     cfg.ZvecConfig.PythonPath,
		}
		faissWrapper, fwErr := index.NewFaissWrapperByEngine(*engineType, dim, faissOptions)
		if fwErr != nil {
			log.Fatalf("Failed to initialize vector engine: %v", fwErr)
		}
		if useZvec {
			defer faissWrapper.Free()
		}
		idx := &index.Indexer{DB: db, FaissIndex: faissWrapper}

		// 加载现有索引
		err = idx.FaissIndex.LoadFromFile(faissIndexPath)
		if err != nil {
			log.Fatalf("加载现有Faiss索引失败: %v", err)
		}

		log.Println("成功加载现有Faiss索引")

		// 执行查询
		log.Println("执行查询...")

		// 构造搜索选项
		resolvedSearchMode, routeDecision := resolveSearchMode(*query, *searchMode)
		llmDecision := llm.DecideForSearch(cfg, llm.RouteInput{
			Query:      *query,
			Intent:     routeDecision.Intent,
			SearchMode: resolvedSearchMode,
			Limit:      *queryLimit,
		})
		opts := coreSearchOptions(useZvec, resolvedSearchMode, *queryLimit, *includeCode, llmDecision.ModelID)

		// SearchEngine，传入索引器
		engine := &search.SearchEngine{
			Indexer:      idx,
			ProjDir:      *projDir,
			Descriptions: make(map[int]string),
		}

		fmt.Println()
		fmt.Printf("查找: %s (模式: %s, 意图: %s, 模型: %s)\n", *query, opts.SearchMode, routeDecision.Intent, llmDecision.ModelID)
		results, queryErr := engine.Query(*query, opts)
		if queryErr != nil {
			if useZvec {
				faissWrapper.Free()
			}
			log.Fatalf("%s: %v", common.I18n("检索失败", "Search failed"), queryErr)
		}

		if len(results) == 0 {
			fmt.Println("未找到相关结果")
		} else {
			fmt.Println("搜索结果:")
			for _, res := range results {
				fmt.Printf("- %s (包名: %s, 文件: %s) 匹配度: %.3f\n", res.Name, res.Package, res.File, res.Score)
				fmt.Printf("  描述: %s\n", res.Description)
				if opts.IncludeCode && res.CodeSnippet != "" {
					fmt.Printf("  代码片段:\n%s\n", res.CodeSnippet)
				}
			}
		}
		return
	}

	log.Println("正在索引代码文件...")
	os.MkdirAll(gitgoDir, 0755)

	// 检查是否存在索引文件，如果存在则进行增量更新
	var filesToProcess []string
	var incrementalUpdate bool

	// 检查索引文件是否存在
	dbExists := false
	if _, err := os.Stat(indexDBPath); err == nil {
		if hasVectorIndex {
			dbExists = true
			log.Println("检测到现有索引文件，将进行增量更新")
		}
	}

	// 如果强制全量索引，则跳过增量更新逻辑
	if *forceFullIndex {
		log.Println("已指定强制全量索引，将忽略增量更新")
		dbExists = false
	}

	if dbExists && *filePath == "" && !*onlyVectors {
		// 检查.git目录是否存在
		gitDir := filepath.Join(*projDir, ".git")
		if _, err := os.Stat(gitDir); err == nil {
			log.Println("检测到.git目录，正在解析提交记录以获取变更文件...")

			// 打开数据库，准备查询和更新
			db, err := index.EnsureIndexDB(*projDir)
			if err != nil {
				log.Fatalf("打开索引数据库失败: %v", err)
			}
			defer db.Close()

			// 确保branch_index表存在
			if err := index.EnsureBranchIndexTable(db); err != nil {
				log.Printf("确保branch_index表存在失败: %v，将进行全量索引", err)
			} else {
				// 获取最新的分支索引信息
				branchInfo, err := index.GetLatestBranchIndexInfo(db, *branchName)
				if err != nil {
					log.Printf("获取分支索引信息失败: %v，将进行全量索引", err)
				} else {
					// 获取当前commit hash或使用指定的commit hash
					currentCommitHash := *commitHash
					if currentCommitHash == "" {
						// 使用git工具函数获取当前分支的最新commit hash
						currentCommitHash, err = utils.GetCurrentBranchCommitHash(*projDir)
						if err != nil {
							log.Printf("获取当前分支commit hash失败: %v，将进行全量索引", err)
							currentCommitHash = ""
						}
					}

					if currentCommitHash != "" {
						if branchInfo == nil {
							// 没有找到分支索引信息，获取当前commit的变更文件
							log.Printf("未找到分支索引信息，获取当前分支commit %s的变更文件...", currentCommitHash)
							changedFiles, err := utils.GetChangedFilesByCommitHash(*projDir, currentCommitHash)
							if err != nil {
								log.Printf("获取commit %s的变更文件失败: %v，将进行全量索引", currentCommitHash, err)
							} else if len(changedFiles) > 0 {
								log.Printf("检测到%d个变更文件", len(changedFiles))

								// 删除这些文件的索引记录
								for _, file := range changedFiles {
									_, err := db.Exec("DELETE FROM functions WHERE file = ?", file)
									if err != nil {
										log.Printf("删除文件 %s 的索引记录失败: %v", file, err)
									} else {
										log.Printf("已删除文件 %s 的索引记录", file)
									}
								}

								// 只处理变更的文件
								filesToProcess = changedFiles
								incrementalUpdate = true
							} else {
								log.Println("未检测到变更文件，将进行全量索引")
							}
						} else {
							// 找到了分支索引信息，获取两个commit之间的变更文件
							log.Printf("正在获取commit %s和%s之间的变更文件...", branchInfo.CommitHash, currentCommitHash)
							log.Printf("找到分支 %s 的索引信息，上次索引的commit: %s", branchInfo.BranchName, branchInfo.CommitHash)

							if branchInfo.CommitHash != currentCommitHash {
								changedFiles, err := utils.GetChangedFilesBetweenCommits(*projDir, branchInfo.CommitHash, currentCommitHash)
								if err != nil {
									log.Printf("获取commit %s和%s之间的变更文件失败: %v，将进行全量索引", branchInfo.CommitHash, currentCommitHash, err)
								} else if len(changedFiles) > 0 {
									log.Printf("检测到%d个变更文件", len(changedFiles))

									// 删除这些文件的索引记录
									for _, file := range changedFiles {
										_, err := db.Exec("DELETE FROM functions WHERE file = ?", file)
										if err != nil {
											log.Printf("删除文件 %s 的索引记录失败: %v", file, err)
										} else {
											log.Printf("已删除文件 %s 的索引记录", file)
										}
									}

									// 获取已索引的文件列表
									indexedFiles := branchInfo.GetIndexedFiles()

									// 合并已索引的文件和新变更的文件
									allIndexedFiles := make(map[string]bool)
									for _, file := range indexedFiles {
										allIndexedFiles[file] = true
									}

									// 移除已变更的文件（因为它们需要重新索引）
									for _, file := range changedFiles {
										delete(allIndexedFiles, file)
									}

									// 检查是否有缺失的文件（例如新增的文件）
									var allFiles []string
									err = filepath.Walk(*projDir, func(path string, info os.FileInfo, err error) error {
										if err != nil {
											return err
										}
										if info.IsDir() {
											// 跳过以点开头的隐藏目录
											if info.Name() != "." && info.Name() != ".." && strings.HasPrefix(info.Name(), ".") {
												return filepath.SkipDir
											}
											return nil
										}
										// 仅考虑特定的文件扩展名
										ext := filepath.Ext(path)
										if utils.Contains(common.SupportedLanguages, ext) && !strings.HasSuffix(path, "__init__.py") {
											allFiles = append(allFiles, path)
										}
										return nil
									})

									if err != nil {
										log.Printf("遍历项目目录失败: %v，将只处理变更文件", err)
									} else {
										// 找出未索引的文件
										var missingFiles []string
										for _, file := range allFiles {
											if !allIndexedFiles[file] && utils.Contains(changedFiles, file) {
												log.Printf("--- 文件 %s 未索引，将处理", file)
												missingFiles = append(missingFiles, file)
											}
										}

										if len(missingFiles) > 0 {
											log.Printf("检测到%d个未索引的文件，将一并处理", len(missingFiles))
											filesToProcess = append(filesToProcess, missingFiles...)
										}
									}

									incrementalUpdate = true
								} else {
									log.Println("未检测到变更文件，将检查是否有未索引的文件")

									// 检查是否有未索引的文件
									var allFiles []string
									err = filepath.Walk(*projDir, func(path string, info os.FileInfo, err error) error {
										if err != nil {
											return err
										}
										if info.IsDir() {
											// 跳过以点开头的隐藏目录
											if info.Name() != "." && info.Name() != ".." && strings.HasPrefix(info.Name(), ".") {
												return filepath.SkipDir
											}
											return nil
										}
										// 仅考虑特定的文件扩展名
										ext := filepath.Ext(path)
										if utils.Contains(common.SupportedLanguages, ext) && !strings.HasSuffix(path, "__init__.py") {
											allFiles = append(allFiles, path)
										}
										return nil
									})

									if err != nil {
										log.Printf("遍历项目目录失败: %v，将进行全量索引", err)
									} else {
										// 获取已索引的文件列表
										indexedFiles := branchInfo.GetIndexedFiles()
										indexedMap := make(map[string]bool)
										for _, file := range indexedFiles {
											indexedMap[file] = true
										}

										// 找出未索引的文件
										var missingFiles []string
										for _, file := range allFiles {
											if !indexedMap[file] {
												missingFiles = append(missingFiles, file)
											}
										}

										if len(missingFiles) > 0 {
											log.Printf("检测到%d个未索引的文件，将进行处理", len(missingFiles))
											filesToProcess = missingFiles
											incrementalUpdate = true
										} else {
											log.Println("所有文件已索引，无需更新")
										}
									}
								}
							} else {
								log.Printf("当前commit %s已经索引过，检查是否有未索引的文件", currentCommitHash)

								// 检查是否有未索引的文件
								var allFiles []string
								err = filepath.Walk(*projDir, func(path string, info os.FileInfo, err error) error {
									if err != nil {
										return err
									}
									if info.IsDir() {
										// 跳过以点开头的隐藏目录
										if info.Name() != "." && info.Name() != ".." && strings.HasPrefix(info.Name(), ".") {
											return filepath.SkipDir
										}
										return nil
									}
									// 仅考虑特定的文件扩展名
									ext := filepath.Ext(path)
									if utils.Contains(common.SupportedLanguages, ext) && !strings.HasSuffix(path, "__init__.py") {
										allFiles = append(allFiles, path)
									}
									return nil
								})

								if err != nil {
									log.Printf("遍历项目目录失败: %v，将进行全量索引", err)
								} else {
									// 获取已索引的文件列表
									indexedFiles := branchInfo.GetIndexedFiles()
									indexedMap := make(map[string]bool)
									for _, file := range indexedFiles {
										indexedMap[file] = true
									}

									// 找出未索引的文件
									var missingFiles []string
									for _, file := range allFiles {
										if !indexedMap[file] {
											missingFiles = append(missingFiles, file)
										}
									}

									if len(missingFiles) > 0 {
										log.Printf("检测到%d个未索引的文件，将进行处理", len(missingFiles))
										filesToProcess = missingFiles
										incrementalUpdate = true
									} else {
										log.Println("所有文件已索引，无需更新")
									}
								}
							}
						}
					}
				}
			}
		} else {
			log.Println(".git目录不存在，无法获取变更信息，将进行全量索引")
		}
	} else if !dbExists {
		log.Println("索引文件不存在或已指定强制全量索引，将进行全量索引")
	}

	log.Printf("标签： %v, 待索引文件： %s ", incrementalUpdate, filesToProcess)

	// 如果是强制全量索引，则删除分支索引信息
	if *forceFullIndex {
		log.Printf("强制全量索引，删除分支 %s 的索引信息", *branchName)
		db, err := index.EnsureIndexDB(*projDir)
		if err == nil {
			defer db.Close()
			err = index.DeleteBranchIndexInfo(db, *branchName)
			if err != nil {
				log.Printf("删除分支 %s 的索引信息失败: %v", *branchName, err)
			}
		}
	}

	// 1. 遍历项目目录以查找代码文件
	var files []string
	if *filePath != "" {
		log.Println("选择性更新模式：使用 -file 参数指定的文件/文件夹")
		fullPath, err := selectedPath(*projDir, *filePath)
		if err != nil {
			log.Fatal(err)
		}
		info, err := os.Stat(fullPath)
		if err != nil {
			log.Fatalf("无法访问指定的 -file 路径: %v", err)
		}
		// 打开数据库，准备删除旧记录
		db, err := index.EnsureIndexDB(*projDir)
		if err != nil {
			log.Fatalf("打开索引数据库失败: %v", err)
		}
		defer db.Close()
		if info.IsDir() {
			err = filepath.Walk(fullPath, func(path string, info os.FileInfo, err error) error {
				if err != nil {
					return err
				}
				if info.IsDir() {
					if info.Name() != "." && info.Name() != ".." && strings.HasPrefix(info.Name(), ".") {
						return filepath.SkipDir
					}
					return nil
				}
				ext := filepath.Ext(path)
				if info.Mode().IsRegular() && utils.Contains(common.SupportedLanguages, ext) && !strings.HasSuffix(path, "__init__.py") {
					// 删除该文件的旧索引记录
					relPath, err := filepath.Rel(*projDir, path)
					relPath = filepath.ToSlash(relPath)
					if err != nil {
						return fmt.Errorf(common.I18n("无法解析 %s 相对于 %s 的路径: %w", "Cannot resolve %s relative to %s: %w"), fullPath, *projDir, err)
					}
					n, err := db.Exec("DELETE FROM functions WHERE file = ?", relPath)
					if err != nil {
						log.Printf("删除文件 %s 的索引记录失败: %v", path, err)
					} else {
						log.Printf("已删除文件 %s(%s) 的索引记录, %s", path, relPath, n)
					}
					files = append(files, path)
				}
				return nil
			})
			if err != nil {
				log.Fatalf("遍历指定文件夹失败: %v", err)
			}
		} else {
			// 删除该文件的旧索引记录
			n, err := db.Exec("DELETE FROM functions WHERE file = ?", filepath.ToSlash(filepath.Clean(*filePath)))
			if err != nil {
				log.Printf(common.I18n("删除文件 %s 的索引记录失败: %v", "Failed to remove index records for %s: %v"), *filePath, err)
			} else {
				removed, _ := n.RowsAffected()
				log.Printf(common.I18n("已删除文件 %s 的 %d 条索引记录", "Removed index records for %s (%d)"), *filePath, removed)
			}
			files = append(files, fullPath)
		}
	} else if incrementalUpdate && len(filesToProcess) > 0 {
		// 增量更新模式：只处理变更文件
		log.Println("增量更新模式：只处理变更文件")
		log.Printf("变更文件列表: %v", strings.Join(filesToProcess, ";"))
		for _, file := range filesToProcess {
			// 获取文件的绝对路径
			absPath := filepath.Join(*projDir, file)
			// 检查文件是否存在
			if _, err := os.Stat(absPath); err == nil {
				// 检查文件扩展名
				ext := filepath.Ext(absPath)
				if utils.Contains(common.SupportedLanguages, ext) && !strings.HasSuffix(absPath, "__init__.py") {
					files = append(files, absPath)
				}
			}
		}
	} else if !*onlyVectors && needsFullScan(dbExists, incrementalUpdate, *forceFullIndex) {
		// 全量索引模式：遍历整个项目目录
		log.Println("全量索引模式：遍历整个项目目录")
		err := filepath.Walk(*projDir, func(path string, info os.FileInfo, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if info.IsDir() {
				// 跳过以点开头的隐藏目录
				if info.Name() != "." && info.Name() != ".." && strings.HasPrefix(info.Name(), ".") {
					log.Printf("跳过目录: %s", info.Name())
					return filepath.SkipDir
				}
				return nil
			}
			// 仅考虑特定的文件扩展名
			ext := filepath.Ext(path)
			if info.Mode().IsRegular() && utils.Contains(common.SupportedLanguages, ext) && !strings.HasSuffix(path, "__init__.py") {
				files = append(files, path)
			}
			return nil
		})
		if err != nil {
			log.Fatalf("遍历项目目录失败: %v", err)
		}
	}
	if len(files) == 0 && !*onlyVectors {
		log.Println("No source code files found in the provided directory.")
		return
	}

	var results []analyzer.LLMAnalysisResult

	if !*onlyVectors {
		log.Println("正在解析代码...")

		// 2. 并发解析所有文件
		var allFuncs []parser.FunctionInfo
		var mu sync.Mutex
		var wg sync.WaitGroup
		concurrency := 3
		fileChan := make(chan string, len(files))

		// 将文件放入channel
		for _, file := range files {
			fileChan <- file
		}
		close(fileChan)

		// 启动并发worker
		for i := 0; i < concurrency; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for file := range fileChan {
					lang := parser.DetectLang(file)
					if lang == "" {
						continue
					}
					p := parser.NewParser(lang)
					funcs, err := p.ParseFile(file)
					if err != nil {
						log.Printf("Error parsing file %s: %v\n", file, err)
						continue
					}
					mu.Lock()
					allFuncs = append(allFuncs, funcs...)
					mu.Unlock()
				}
			}()
		}

		wg.Wait()
		fmt.Printf("Parsed %d files, extracted %d functions.\n", len(files), len(allFuncs))

		log.Println("正在分析代码...")
		// 3. 分析函数（考虑依赖关系顺序）
		llmAnalyzer := analyzer.NewLLMAnalyzer(&sync.Map{}, true, 3)
		var err error
		results, err = llmAnalyzer.AnalyzeAll(allFuncs)
		if err != nil {
			logs.Errorf("Error analyzing functions: %v", err)
			return
		}
		fmt.Printf("Analyzed %d functions with AI summaries.\n", len(results))
	} else {
		log.Println("使用 --only_vectors，已跳过代码解析和 LLM 分析步骤")
	}

	log.Println("正在索引代码...")
	// 5. 初始化索引存储（SQLite和Faiss）
	db, err := index.EnsureIndexDB(*projDir)
	if err != nil {
		log.Fatalf("打开索引数据库失败: %v", err)
	}
	defer db.Close()

	// 确保storage_path是绝对路径
	absGitgoDir, err := filepath.Abs(gitgoDir)
	if err != nil {
		log.Fatalf("获取gitgo目录绝对路径失败: %v", err)
	}

	// 根据引擎类型创建向量索引
	var faissIdx index.FaissWrapper
	if useZvec {
		// 使用 Zvec 引擎 (subprocess stdin/stdout 模式)
		zvecCollPath := filepath.Join(absGitgoDir, "zvec_collections")
		zvecDim := config.ResolveVectorDim("zvec", cfg)
		log.Printf("创建 Zvec 引擎, collection_path=%s, dimension=%d", zvecCollPath, zvecDim)
		var zvecErr error
		faissIdx, zvecErr = index.NewZvecFaissWrapper(zvecDim, zvecCollPath, cfg.ZvecConfig.PythonPath)
		if zvecErr != nil {
			log.Fatalf("Failed to create Zvec engine: %v", zvecErr)
		}
		defer faissIdx.Free()
	} else {
		// 使用原有 FAISS 引擎
		faissOptions := map[string]interface{}{
			"storage_path": absGitgoDir,
			"server_url":   index.DefaultFaissServerURL,
			"index_id":     *projDir,
			"python_path":  cfg.ZvecConfig.PythonPath,
		}
		var fwErr error
		faissDim := config.ResolveVectorDim(*engineType, cfg)
		faissIdx, fwErr = index.NewFaissWrapperByEngine(*engineType, faissDim, faissOptions)
		if fwErr != nil {
			log.Fatalf("Failed to initialize FAISS engine: %v", fwErr)
		}
	}
	idx := &index.Indexer{DB: db, FaissIndex: faissIdx}
	if !*onlyVectors {
		err = idx.SaveAnalysisToDBHttp(results, *projDir)
		if err != nil {
			log.Fatalf("保存分析结果到数据库失败: %v", err)
		}
	}

	// 构建嵌入向量并添加到Faiss索引
	if incrementalUpdate {
		// 增量更新模式：先加载现有索引
		err = idx.FaissIndex.LoadFromFile(faissIndexPath)
		if err != nil {
			log.Printf("加载现有Faiss索引失败: %v，将创建新索引", err)
		} else {
			log.Println("成功加载现有Faiss索引")
		}
	}

	// 为每个分析结果添加向量
	err = embedding.EnsureEmbeddingsBatch(idx)
	if err != nil {
		log.Printf("为函数添加向量失败: %v", err)
		return
	}

	// 保存索引到文件
	err = idx.FaissIndex.SaveToFile(absGitgoDir + "/code_index.faiss")
	if err != nil {
		log.Printf("保存Faiss索引失败: %v", err)
	} else {
		log.Println("成功保存Faiss索引")

		// 保存分支索引信息
		if *commitHash != "" || !*forceFullIndex {
			// 获取当前commit hash
			currentCommitHash := *commitHash
			if currentCommitHash == "" {
				var err error
				currentCommitHash, err = utils.GetCurrentBranchCommitHash(*projDir)
				if err != nil {
					log.Printf("获取当前分支commit hash失败: %v，无法保存分支索引信息", err)
				}
			}

			if currentCommitHash != "" {
				// 获取所有已处理的文件列表
				var processedFiles []string
				if incrementalUpdate && len(filesToProcess) > 0 {
					processedFiles = filesToProcess
				} else {
					// 全量索引模式，获取所有文件
					processedFiles = files
				}

				// 创建分支索引信息
				branchInfo := index.BranchIndexInfo{
					BranchName: *branchName,
					CommitHash: currentCommitHash,
					IndexedAt:  time.Now(),
				}
				branchInfo.SetIndexedFiles(processedFiles)

				// 保存到数据库
				err := index.SaveBranchIndexInfo(db, branchInfo)
				if err != nil {
					log.Printf("保存分支索引信息失败: %v", err)
				} else {
					log.Printf("成功保存分支 %s (commit: %s) 的索引信息，共索引 %d 个文件",
						branchInfo.BranchName, branchInfo.CommitHash, len(processedFiles))
				}
			}
		}
	}

	log.Println("索引完成。")
	log.Println("正在构建知识图谱...")
	// 构建知识图谱
	kg := graph.BuildGraph(results, *projDir)
	// （可选）保存图结构用于调试
	// _ = kg.SaveGraphJSON(filepath.Join(*projDir, ".gitgo", "graph.json"))

	// 6. 计算并打印统计信息
	stats := visualize.ComputePackageStats(kg)
	visualize.PrintStats(stats)

	// 如果提供了查询，则执行搜索
	if *query != "" {
		log.Println("执行查询...")

		// 构造搜索选项
		resolvedSearchMode, routeDecision := resolveSearchMode(*query, *searchMode)
		llmDecision := llm.DecideForSearch(cfg, llm.RouteInput{
			Query:      *query,
			Intent:     routeDecision.Intent,
			SearchMode: resolvedSearchMode,
			Limit:      *queryLimit,
		})
		opts := coreSearchOptions(useZvec, resolvedSearchMode, *queryLimit, *includeCode, llmDecision.ModelID)

		// SearchEngine，传入索引器（idx 为 *index.Indexer）
		engine := &search.SearchEngine{
			Indexer:      idx,
			ProjDir:      *projDir,
			Descriptions: make(map[int]string), // 如果需要，也可以预加载描述信息
		}

		fmt.Println()
		logs.Infof("查找: %s (模式: %s, 意图: %s, 模型: %s)\n", *query, opts.SearchMode, routeDecision.Intent, llmDecision.ModelID)
		results, queryErr := engine.Query(*query, opts)
		if queryErr != nil {
			if useZvec {
				faissIdx.Free()
			}
			log.Fatalf("%s: %v", common.I18n("检索失败", "Search failed"), queryErr)
		}

		if len(results) == 0 {
			logs.Infof("未找到相关结果")
		} else {
			logs.Infof("搜索结果:")
			for _, res := range results {
				logs.Infof("- %s (包名: %s, 文件: %s) 匹配度: %.3f\n", res.Name, res.Package, res.File, res.Score)
				logs.Infof("  描述: %s\n", res.Description)
				if opts.IncludeCode && res.CodeSnippet != "" {
					logs.Infof("  代码片段:\n%s\n", res.CodeSnippet)
				}
			}
		}
	} else {
		logs.Infof("索引完成。您可以通过提供 -query 参数来执行查询。")
	}
}
