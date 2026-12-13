package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/kinglegendzzh/flashmemory/cmd/common"
	"github.com/kinglegendzzh/flashmemory/internal/analyzer"
	"github.com/kinglegendzzh/flashmemory/internal/parser"
	"github.com/kinglegendzzh/flashmemory/internal/utils/logs"
)

func main() {
	if len(os.Args) != 2 {
		logs.Errorf("%s", common.I18n("请提供要分析的示例文件路径", "Provide a sample file path to analyze"))
		return
	}
	testFile := os.Args[1]

	// 解析文件获取函数信息
	var allFuncs []parser.FunctionInfo
	lang := parser.DetectLang(testFile)
	p := parser.NewParser(lang)
	if p == nil {
		logs.Errorf("%s", common.I18n("不支持的示例文件类型", "Unsupported sample file type"))
		return
	}
	funcs, parseErr := p.ParseFile(testFile)
	if parseErr != nil {
		logs.Errorf("%s: %v", common.I18n("样例解析失败", "Could not parse sample"), parseErr)
		return
	}
	allFuncs = append(allFuncs, funcs...)
	indent, _ := json.MarshalIndent(funcs, "", "  ")
	logs.Infof("FunctionInfo %s", indent)

	// 创建分析器实例
	llmAnalyzer := analyzer.NewLLMAnalyzer(&sync.Map{}, true, 3)

	// 分析函数
	results, err := llmAnalyzer.AnalyzeAll(allFuncs)
	if err != nil {
		logs.Errorf("Error analyzing functions: %v", err)
		return
	}

	// 将验证结果以json格式保存至本地log
	resultJSON, _ := json.MarshalIndent(results, "", "  ")
	timeNow := time.Now().Format("2006-01-02_15_04_05")
	logDir := filepath.Join(os.TempDir(), "flashmemory-playground")
	if _, err := os.Stat(logDir); os.IsNotExist(err) {
		err = os.MkdirAll(logDir, 0755)
	}
	logFile := filepath.Join(logDir, "analysis_results_"+timeNow+".json")
	_ = os.WriteFile(logFile, resultJSON, 0644)
	logs.Infof("Analysis results saved to: %s", logFile)
}
