"""Run the actual MCP transport twice, replacing only model loading."""
import asyncio
import json
import os
import sys

import pytest


def test_stdio_index_update_reopen_and_query(tmp_path):
    pytest.importorskip("zvec")
    pytest.importorskip("mcp")
    from mcp import ClientSession, StdioServerParameters
    from mcp.client.stdio import stdio_client

    # No model service, downloads, or project credentials are needed.
    bootstrap = """
from flashmemory.embedding_provider import EmbeddingProvider
EmbeddingProvider._create_local_dense = EmbeddingProvider._create_fallback_dense
from flashmemory.mcp_server import main
main()
"""
    server = StdioServerParameters(
        command=sys.executable, args=["-B", "-c", bootstrap],
        env={"FM_DEFAULT_PROJECT": str(tmp_path), "FM_BM25_ENABLED": "false",
             "PYTHONPATH": os.pathsep.join(sys.path), "HF_HUB_OFFLINE": "1"},
    )

    async def run(write):
        async with stdio_client(server) as pipes, ClientSession(*pipes) as session:
            await session.initialize()
            tools = await session.list_tools()
            assert {tool.name for tool in tools.tools} == {
                "flashmemory_search", "flashmemory_info", "flashmemory_index"
            }

            async def call(name, **args):
                reply = await session.call_tool(name, args)
                assert not reply.isError, reply.content
                return json.loads(reply.content[0].text)

            if write:
                for meta in ('{"language":"python"}', {"language": "go", "file_path": "src/upload.go"}):
                    added = await call("flashmemory_index", func_id="upload", text="upload file", metadata=meta)
                    assert added["status"] == "indexed"
                bad = await call("flashmemory_index", func_id="invalid", text="invalid", metadata="{")
                assert "error" in bad
                missing = tmp_path / "absent"
                assert "error" in await call("flashmemory_info", project_dir=str(missing))
                assert not missing.exists()

            info = await call("flashmemory_info")
            assert info["embedding"]["dense_type"] == "_FallbackDenseEmbedding"
            result = await call("flashmemory_search", query="upload file", language="go", top_k=1)
            assert result["count"] == 1
            assert result["results"][0]["fields"]["file_path"] == "src/upload.go"
            assert (await call("flashmemory_search", query="upload file", language="python"))["count"] == 0

    for write in (True, False):
        asyncio.run(asyncio.wait_for(run(write), timeout=45))
