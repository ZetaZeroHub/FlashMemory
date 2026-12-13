"""Keep published entry points and release assets consistent with the source tree."""
import json
from pathlib import Path

import pytest

from flashmemory import __version__


def test_sdk_metadata():
    root = Path(__file__).resolve().parents[1]
    text = (root / "pyproject.toml").read_text(encoding="utf-8")
    assert f'version = "{__version__}"' in text
    assert 'fm-mcp = "flashmemory.mcp_server:main"' in text
    assert "zvec" in text.split("mcp = [", 1)[1].split("]", 1)[0]


def test_repository_release_contract():
    root = Path(__file__).resolve().parents[2]
    if not (root / "cmd/cli/root.go").exists():
        pytest.skip("Requires the full checkout")
    assert json.loads((root / "npm-package/package.json").read_text())["version"] == __version__
    assert f'Version = "{__version__}"' in (root / "cmd/cli/root.go").read_text(encoding="utf-8")
    workflow = (root / ".github/workflows/release.yml").read_text()
    assert "cp fm.yaml " not in workflow and "rsync -a" not in workflow
    skill = root / "skills/flashmemory-index-retrieval/SKILL.md"
    text = skill.read_text(encoding="utf-8")
    for name in ("flashmemory_index", "flashmemory_search", "flashmemory_info", "--include-code", "--limit"):
        assert name in text
