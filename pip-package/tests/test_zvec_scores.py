"""Verify score direction against real Zvec using orthogonal vectors, no model."""
import pytest

from flashmemory.zvec_engine import ZvecEngine


def test_cosine_and_fusion_both_rank_higher_scores_first(tmp_path, monkeypatch):
    pytest.importorskip("zvec")
    monkeypatch.setenv("FM_BM25_ENABLED", "false")
    engine = ZvecEngine(str(tmp_path / "collections"), dimension=8)
    try:
        engine.init_func_collection()
        engine.init_module_collection()
        vectors = [[float(i == j) for j in range(8)] for i in range(2)]
        for i, vector in enumerate(vectors, start=1):
            engine.upsert_function(f"func_{i}", vector, {
                "func_name": f"Example{i}", "package": "example", "file_path": "example.go",
                "language": "go", "description": "example", "func_type": "function",
                "importance_score": 0.0, "start_line": 1, "end_line": 1,
            }, {i: 1.0})
            engine.upsert_module(f"mod_{i}", vector, {
                "name": f"Module{i}", "type": "file", "path": f"file{i}.go",
                "parent_path": "src", "description": "example",
            })
        query = vectors[0]
        for result in (engine.search_functions(query, 2),
                       engine.search_modules(query, 2),
                       engine.hybrid_search(query, top_k=2, query_text="no BM25")):
            assert result[0].id.endswith("_1")
            assert result[0].score == pytest.approx(1.0)
            assert result[1].score == pytest.approx(0.0)
        dense = engine.hybrid_search(query, {2: 1.0}, top_k=2, use_rrf=False)
        assert dense[0].id == "func_1" and dense[0].score == pytest.approx(1.0)
        fused = engine.hybrid_search(query, {1: 1.0}, top_k=2)
        assert fused[0].id == "func_1"
        assert 0 < fused[1].score < fused[0].score < 0.1
    finally:
        engine.close()
