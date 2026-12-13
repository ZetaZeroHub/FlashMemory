"""Real Zvec collections with a deterministic local test embedding."""
from unittest.mock import patch

import pytest

from flashmemory.client import FlashMemoryClient, handle_mcp_tool_call
from flashmemory.embedding_provider import EmbeddingProvider


def test_partial_metadata_upsert_batch_and_filter(tmp_path, monkeypatch):
    pytest.importorskip("zvec")
    monkeypatch.setenv("FM_BM25_ENABLED", "false")
    monkeypatch.setattr(EmbeddingProvider, "_create_local_dense", EmbeddingProvider._create_fallback_dense)
    meta = {"func_name": "Upload", "language": "go", "file_path": "api/upload.go"}
    with FlashMemoryClient(str(tmp_path)) as client:
        client.add_function("upload", "upload file", meta)
        client.add_functions_batch([{"func_id": "send", "text": "send request"}])
        assert len(meta) == 3
        hits = client.search_functions("upload file", language="go")
        assert [hit["id"] for hit in hits] == ["upload"]
        assert hits[0]["fields"]["description"] == "upload file"
        assert hits[0]["fields"]["file_path"] == "api/upload.go"
        assert {r["id"] for r in client.search_functions("send request")} == {"send", "upload"}
        with pytest.raises(ValueError):
            client.search_modules("file", language="go")


@pytest.mark.parametrize("tool,args", [
    ("unknown", {}),
    ("flashmemory_index", {"func_id": "", "text": "example"}),
    ("flashmemory_index", {"func_id": "example", "text": " ", "metadata": {}}),
    ("flashmemory_index", {"func_id": "example", "text": "example", "metadata": []}),
    ("flashmemory_search", {"query": "example", "search_type": "unknown"}),
    ("flashmemory_search", {"query": "example", "top_k": 0}),
    ("flashmemory_search", {"query": "example", "top_k": -1}),
    ("flashmemory_search", {"query": " "}),
])
def test_invalid_mcp_requests_do_not_open_collections(tool, args, tmp_path):
    with patch("flashmemory.client.FlashMemoryClient") as client:
        result = handle_mcp_tool_call(tool, dict(project_dir=str(tmp_path), **args))
    client.assert_not_called()
    assert result["error"]


def test_mcp_error_does_not_log_arguments(caplog, tmp_path):
    with patch("flashmemory.client.FlashMemoryClient") as client:
        client.return_value.search.side_effect = RuntimeError("private query")
        result = handle_mcp_tool_call("flashmemory_search",
                                      {"project_dir": str(tmp_path), "query": "private query"})
    assert "error" in result
    assert "private query" not in caplog.text
    client.return_value.close.assert_called_once()
