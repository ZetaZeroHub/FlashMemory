package search

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/kinglegendzzh/flashmemory/cmd/common"
	"github.com/kinglegendzzh/flashmemory/internal/anchor"
	"github.com/kinglegendzzh/flashmemory/internal/index"
	"github.com/kinglegendzzh/flashmemory/internal/utils"
	"github.com/kinglegendzzh/flashmemory/internal/utils/logs"
)

// SearchResult represents a single search result with metadata.
type SearchResult struct {
	ID          int     // Database ID
	AnchorID    string  // Stable object anchor ID
	Name        string  // Function name
	Package     string  // Package name
	File        string  // File path
	Source      string  // Provenance source
	Page        int     // Provenance page index
	Slide       int     // Provenance slide index
	Description string  // Function description
	Score       float32 // Similarity score (综合得分)
	CodeSnippet string  // 提取的代码片段（如果请求包含代码）
	StartLine   int     // 代码片段的起始行
	EndLine     int
	Type        string // 模块类型
	Path        string // 模块路径
	ParentPath  string // 父模块路径
}

// SearchOptions configures the search behavior.
type SearchOptions struct {
	Limit        int     // Maximum number of results to return
	MinScore     float32 // Minimum similarity score threshold
	IncludeCode  bool    // Whether to include code snippets
	SearchMode   string  // "semantic", "keyword", "hybrid"
	KeywordModel string  // Optional keyword model override
}

// SearchEngine ties together the SQLite DB and Faiss index for queries.
type SearchEngine struct {
	Indexer *index.Indexer
	// For fallback text search
	Descriptions map[int]string
	ProjDir      string
	Keywords     []string
	Module       bool
	// KeywordFallback is set only for the last hybrid query that had to use SQLite alone.
	KeywordFallback bool
}

var keywordCompletion = utils.DefaultModelCompletionWithModel
var queryEmbeddings = utils.EmbeddingsList

// KeywordFallbackMessage is shared by the CLI warning and the HTTP response.
func KeywordFallbackMessage() string {
	return common.I18n("向量服务不可用，已降级为关键词检索。", "Embeddings unavailable. Showing keyword results only.")
}

// Searcher encapsulates different search implementations.
type Searcher struct {
	Engine *SearchEngine
}

// NewSearcher creates a new searcher with the given search engine.
func NewSearcher(engine *SearchEngine) *Searcher {
	return &Searcher{Engine: engine}
}

// Query 根据SearchOptions的SearchMode调用相应的搜索策略
func (se *SearchEngine) Query(query string, opts SearchOptions) ([]SearchResult, error) {
	se.KeywordFallback = false
	var results []SearchResult
	var err error
	if opts.SearchMode != "semantic" {
		logs.Infof("Keywords llm search for query: %s", query)
		// 1. 调用大模型拿到 Keywords JSON 数组字符串
		keywordJsonArray, err := keywordCompletion(query, opts.KeywordModel)
		tokens := []string{"```", "json", "```json"}
		for _, v := range tokens {
			if strings.Contains(keywordJsonArray, v) {
				logs.Tokenf("(!remove: %v!)", v)
				keywordJsonArray = strings.Replace(keywordJsonArray, v, "", 2)
			}
		}
		if err != nil {
			logs.Errorf("Failed to invoke keyword model: %v", err)
		}
		logs.Infof("Keyword JSON Array: %s", keywordJsonArray)
		if keywordJsonArray == "" {
			logs.Warnf("Keyword JSON Array is empty")
		}

		// 2. 反序列化到 []string
		var keywords []string
		if err := json.Unmarshal([]byte(keywordJsonArray), &keywords); err != nil {
			logs.Errorf("Failed to unmarshal keyword JSON Array: %v", err)
		}
		se.Keywords = keywords
	}
	switch opts.SearchMode {
	case "keyword":
		results, err = keywordSearch(se, query, opts)
	case "hybrid":
		results, err = hybridSearch(se, query, opts)
	default: // 默认使用语义搜索
		logs.Infof("semantic llm search for query: %s", query)
		results, err = semanticSearch(se, query, opts)
	}
	if err != nil {
		log.Printf("Search error: %v", err)
		return nil, err
	}
	if len(results) == 0 {
		fmt.Println("No relevant functions found for query.")
		return nil, nil
	}
	// 打印结果
	fmt.Println("Search Results:")
	for _, res := range results {
		fmt.Printf("- %s (Package: %s, File: %s) Score: %.3f\n", res.Name, res.Package, res.File, res.Score)
		fmt.Printf("  Description: %s...\n", res.Description[:min(len(res.Description), 200)])
		if opts.IncludeCode && res.CodeSnippet != "" {
			fmt.Printf(" Has Code Snippet.\n")
		}
	}
	return results, nil
}

// semanticSearch performs vector similarity search using embeddings.
// When the underlying engine is ZvecWrapper, it automatically uses hybrid search
// with BM25 sparse vector generation from query text for improved ranking.
func semanticSearch(se *SearchEngine, query string, opts SearchOptions) ([]SearchResult, error) {
	var queryText string // Original query text for BM25 sparse generation
	if opts.SearchMode != "semantic" {
		se.Keywords = append(se.Keywords, query)
		logs.Infof("semanticSearch mixed semantic search: %s", se.Keywords)
		queryText = strings.Join(se.Keywords, " ")
	} else {
		logs.Infof("semanticSearch semantic search: %s", query)
		queryText = query
	}

	// Never score a query with an indexing placeholder. Provider errors can
	// contain endpoint details, so expose only the actionable failure.
	dim := se.Indexer.FaissIndex.Dimension()
	vectors, err := queryEmbeddings([]string{queryText}, dim)
	if err != nil || len(vectors) != 1 || !validQueryVector(vectors[0], dim) {
		return nil, common.NewLLMResponseError(common.I18n(
			"无法获取有效的查询向量，请检查向量服务或改用关键词检索。",
			"No valid query embedding. Check the embedding service or use keyword search."))
	}
	vector := vectors[0]

	// Search using vector index - prefer hybrid search with ZvecWrapper
	var funcIDs []int
	if zvecW, ok := se.Indexer.FaissIndex.(*index.ZvecWrapper); ok && !se.Module {
		// ZvecWrapper: use hybrid search with auto BM25 sparse generation from query text
		logs.Infof("Using ZvecWrapper hybrid search with query_text for auto BM25 sparse")
		funcIDs = zvecW.HybridSearchVectors(vector, nil, opts.Limit, "", queryText, false)
	} else if se.Module {
		funcIDs = se.Indexer.FaissIndex.SearchModuleVectors(vector, opts.Limit)
	} else {
		funcIDs = se.Indexer.FaissIndex.SearchVectors(vector, opts.Limit)
	}
	if len(funcIDs) == 0 {
		return nil, nil // No results
	}

	results := make([]SearchResult, 0, len(funcIDs))
	for _, id := range funcIDs {
		var res SearchResult
		var err error
		if se.Module {
			res, err = fetchModuleFromDB(se.Indexer.DB, id, opts.IncludeCode, se.ProjDir)
		} else {
			res, err = fetchFunctionFromDB(se.Indexer.DB, id, opts.IncludeCode, se.ProjDir)
		}
		if err != nil {
			logs.Warnf("fetch function from db error: %v", err)
			continue
		}
		// Get semantic similarity score
		res.Score = se.Indexer.FaissIndex.GetScore(id)
		// Filter out low-score results
		if res.Score >= opts.MinScore {
			results = append(results, res)
		}
	}
	return results, nil
}

// Rank before LIMIT. Only the field names and weights below enter the SQL
// expression. Query text remains a bound literal, including '_' and '%'.
type keywordField struct {
	name   string
	weight int
}

func keywordScoreSQL(terms []string, fields []keywordField) (string, []any) {
	var parts []string
	var args []any
	denominator := 0
	for _, field := range fields {
		for _, term := range terms {
			parts = append(parts, fmt.Sprintf("CASE WHEN instr(lower(%s), lower(?)) > 0 THEN %d ELSE 0 END", field.name, field.weight))
			args = append(args, term)
			denominator += field.weight
		}
	}
	return fmt.Sprintf("(%s) / %d.0", strings.Join(parts, " + "), denominator), args
}

func keywordSearch(se *SearchEngine, query string, opts SearchOptions) ([]SearchResult, error) {
	if opts.Limit <= 0 {
		return nil, nil
	}
	var terms []string
	seen := make(map[string]bool)
	for _, term := range append([]string{query}, se.Keywords...) {
		term = strings.TrimSpace(term)
		key := strings.ToLower(term)
		if term != "" && !seen[key] {
			terms = append(terms, term)
			seen[key] = true
		}
		// Bound expression depth even if a model returns a very long list.
		if len(terms) == 128 {
			break
		}
	}
	if len(terms) == 0 {
		return nil, nil
	}
	// Preserve the existing name/package/description weights (3/2/1).
	score, args := keywordScoreSQL(terms, []keywordField{{"name", 3}, {"package", 2}, {"description", 1}})
	rows, err := se.Indexer.DB.Query(`
		SELECT rowid, COALESCE(name, ''), COALESCE(package, ''), COALESCE(file, ''),
		       COALESCE(source, ''), COALESCE(page, 0), COALESCE(slide, 0), COALESCE(description, ''),
		       COALESCE(start_line, 0), COALESCE(end_line, 0), COALESCE(function_type, ''), `+score+` AS hit_score
		FROM functions WHERE hit_score > 0 ORDER BY hit_score DESC, rowid LIMIT ?`, append(args, opts.Limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var results []SearchResult
	for rows.Next() {
		var r SearchResult
		var functionType string
		if err := rows.Scan(&r.ID, &r.Name, &r.Package, &r.File, &r.Source, &r.Page, &r.Slide,
			&r.Description, &r.StartLine, &r.EndLine, &functionType, &r.Score); err != nil {
			return nil, err
		}
		r.Source = anchor.EffectiveSource(r.File, r.Source)
		r.AnchorID = anchor.BuildID(r.Name, r.Package, functionType, r.File, r.Source, r.Page, r.Slide, r.StartLine, r.EndLine)
		results = append(results, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	score, args = keywordScoreSQL(terms, []keywordField{{"name", 3}, {"type", 1}, {"path", 2}, {"description", 1}})
	modules, err := se.Indexer.DB.Query(`
		SELECT rowid, COALESCE(name, ''), COALESCE(type, ''), COALESCE(path, ''),
		       COALESCE(parent_path, ''), COALESCE(description, ''), `+score+` AS hit_score
		FROM code_desc WHERE hit_score > 0 ORDER BY hit_score DESC, rowid LIMIT ?`, append(args, opts.Limit)...)
	if err != nil {
		// Older indexes may contain functions only.
		if !strings.Contains(err.Error(), "no such table") {
			return nil, err
		}
	} else {
		defer modules.Close()
		for modules.Next() {
			var r SearchResult
			if err := modules.Scan(&r.ID, &r.Name, &r.Type, &r.Path, &r.ParentPath, &r.Description, &r.Score); err != nil {
				return nil, err
			}
			results = append(results, r)
		}
		if err := modules.Err(); err != nil {
			return nil, err
		}
	}

	results = topResults(results, opts.Limit)
	if opts.IncludeCode {
		for i := range results {
			r := &results[i]
			path := r.File
			if r.Type == "file" {
				path = r.Path
			}
			if path != "" {
				r.CodeSnippet, _ = getCodeSnippet(path, r.StartLine, r.EndLine, se.ProjDir)
			}
		}
	}
	return results, nil
}

func topResults(results []SearchResult, limit int) []SearchResult {
	if limit <= 0 {
		return nil
	}
	sort.Slice(results, func(i, j int) bool {
		a, b := results[i], results[j]
		if a.Score != b.Score {
			return a.Score > b.Score
		}
		if a.Type != b.Type {
			return a.Type < b.Type
		}
		return a.ID < b.ID
	})
	return results[:min(len(results), limit)]
}

func validQueryVector(vector []float32, dim int) bool {
	if len(vector) != dim {
		return false
	}
	nonzero := false
	for _, value := range vector {
		if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
			return false
		}
		nonzero = nonzero || value != 0
	}
	return nonzero
}

// hybridSearch combines semantic and keyword search results.
func hybridSearch(se *SearchEngine, query string, opts SearchOptions) ([]SearchResult, error) {
	semResults, err := semanticSearch(se, query, opts)
	if common.IsLLMError(err) {
		// Preserve SQLite's full scores and propagate any database failure.
		rows, keywordErr := keywordSearch(se, query, opts)
		if keywordErr == nil {
			se.KeywordFallback = true
			logs.Warnf("%s", KeywordFallbackMessage())
		}
		return rows, keywordErr
	}
	if err != nil {
		return nil, err
	}
	kwResults, err := keywordSearch(se, query, opts)
	if err != nil {
		return nil, err
	}
	// functions and code_desc have independent rowid spaces.
	type resultID struct {
		module bool
		id     int
	}
	resultMap := make(map[resultID]SearchResult)
	// 语义搜索权重0.7，关键词搜索权重0.3
	for _, res := range semResults {
		resultMap[resultID{se.Module, res.ID}] = res
	}
	for _, res := range kwResults {
		key := resultID{res.Type != "", res.ID}
		if existing, ok := resultMap[key]; ok {
			// 如果两者都命中，则加权合并得分
			combinedScore := 0.7*existing.Score + 0.3*res.Score
			existing.Score = combinedScore
			resultMap[key] = existing
		} else {
			// 只命中关键词的结果使用关键词权重
			res.Score = 0.3 * res.Score
			resultMap[key] = res
		}
	}
	// 转换map为slice
	results := []SearchResult{}
	for _, res := range resultMap {
		// 过滤低于阈值的结果
		if res.Score >= opts.MinScore {
			results = append(results, res)
		}
	}
	return topResults(results, opts.Limit), nil
}

// SimpleEmbedding retains the indexer's offline fallback. Queries must not use it.
func SimpleEmbedding(query string, dim int) []float32 {
	embedding, err := utils.EmbeddingsList([]string{query}, dim)
	if err != nil {
		log.Printf("embedding error: %v, falling back to dummy embedding", err)
		return dummyEmbedding(query, dim)
	}
	logs.Infof("embedding success: dim=%d", dim)
	return embedding[0]
}

func SimpleEmbeddingBatch(query []string, dim int) ([][]float32, error) {
	embedding, err := utils.EmbeddingsList(query, dim)
	if err != nil {
		log.Printf("batch embedding error: %v", err)
		return nil, err
	}
	logs.Infof("batch embedding success: len=%v, dim=%d", len(embedding), dim)
	return embedding, nil
}

// dummyEmbedding 为故障情况下的备用实现（与原实现类似）
// Deprecated: 不推荐使用，仅作为 embedding 失败时的兜底方案。
func dummyEmbedding(query string, dim int) []float32 {
	vec := make([]float32, dim)
	words := strings.Fields(query)
	if len(words) == 0 {
		return vec
	}
	for _, word := range words {
		hash := 0
		for i, c := range word {
			hash += int(c) * (i + 1)
		}
		for i := 0; i < dim; i++ {
			position := (hash + i) % dim
			value := float32(math.Cos(float64(hash+i) * 0.1))
			vec[position] += value
		}
	}
	var sum float32
	for _, v := range vec {
		sum += v * v
	}
	if sum > 0 {
		norm := float32(math.Sqrt(float64(sum)))
		for i := range vec {
			vec[i] /= norm
		}
	}
	return vec
}

// fetchFunctionFromDB 根据rowid获取函数信息，并在需要时提取代码片段
func fetchFunctionFromDB(db *sql.DB, id int, includeCode bool, projDir string) (SearchResult, error) {
	var name, pkg, file, source, desc, functionType string
	var startLine, endLine, page, slide int
	// Legacy code indexes have NULL provenance; leave stored rows untouched and
	// let EffectiveSource fall back to the code file when no source was recorded.
	err := db.QueryRow("SELECT name, package, file, COALESCE(source, ''), COALESCE(page, 0), COALESCE(slide, 0), description, start_line, end_line, function_type FROM functions WHERE rowid = ?", id).
		Scan(&name, &pkg, &file, &source, &page, &slide, &desc, &startLine, &endLine, &functionType)
	if err != nil {
		return SearchResult{}, err
	}
	source = anchor.EffectiveSource(file, source)
	anchorID := anchor.BuildID(name, pkg, functionType, file, source, page, slide, startLine, endLine)
	res := SearchResult{
		ID:          id,
		AnchorID:    anchorID,
		Name:        name,
		Package:     pkg,
		File:        file,
		Source:      source,
		Page:        page,
		Slide:       slide,
		Description: desc,
		StartLine:   startLine,
		EndLine:     endLine,
	}
	if includeCode {
		logs.Tokenf("Retrieving code snippets: %s, %d, %d\n", file, startLine, endLine)
		if snippet, err := getCodeSnippet(file, startLine, endLine, projDir); err == nil {
			res.CodeSnippet = snippet
		}
	}
	return res, nil
}

func fetchModuleFromDB(db *sql.DB, id int, includeCode bool, projDir string) (SearchResult, error) {
	var name, type_, path, parentPath, desc string
	err := db.QueryRow("SELECT name, type, path, parent_path, description FROM code_desc WHERE rowid = ?", id).
		Scan(&name, &type_, &path, &parentPath, &desc)
	if err != nil {
		return SearchResult{}, err
	}
	res := SearchResult{
		ID:          id,
		Name:        name,
		Type:        type_,
		Path:        path,
		ParentPath:  parentPath,
		Description: desc,
	}
	if includeCode && path != "" && type_ == "file" {
		logs.Tokenf("Retrieving code snippet: %s\n", path)
		if snippet, err := getCodeSnippet(path, 0, 0, projDir); err == nil {
			res.CodeSnippet = snippet
		}
	}
	return res, nil
}

// getCodeSnippet 从指定文件中提取从 startLine 到 endLine 的代码片段。如果 startLine 和 endLine 都为0，则默认读取全部（最大限制2000行）
// 如果文件不存在或读取失败，返回空字符串而不是错误
func getCodeSnippet(filePath string, startLine, endLine int, projDir string) (string, error) {
	if projDir == "" {
		logs.Warnf("projDir is empty and the code snippet cannot be read")
		return "", nil
	}

	root, err := filepath.EvalSymlinks(projDir)
	if err != nil || !filepath.IsLocal(filePath) {
		return "", nil
	}
	fullPath, err := filepath.EvalSymlinks(filepath.Join(root, filePath))
	if err != nil {
		return "", nil
	}
	rel, err := filepath.Rel(root, fullPath)
	if err != nil || !filepath.IsLocal(rel) {
		return "", nil
	}
	info, err := os.Stat(fullPath)
	if err != nil || !info.Mode().IsRegular() {
		return "", nil
	}
	data, err := os.ReadFile(fullPath)
	if err != nil {
		logs.Warnf("Failed to read file %s: %v, returning empty string", fullPath, err)
		return "", nil
	}

	lines := strings.Split(string(data), "\n")
	total := len(lines)

	// 默认全量读取（最大2000行）
	if startLine == 0 && endLine == 0 {
		startLine = 1
		if total > 2000 {
			endLine = 2000
		} else {
			endLine = total
		}
	}

	// 边界调整
	if startLine < 1 {
		startLine = 1
	}
	if endLine > total {
		endLine = total
	}
	if startLine > endLine {
		return "", fmt.Errorf("startLine (%d) > endLine (%d)", startLine, endLine)
	}

	snippet := strings.Join(lines[startLine-1:endLine], "\n")
	return snippet, nil
}
