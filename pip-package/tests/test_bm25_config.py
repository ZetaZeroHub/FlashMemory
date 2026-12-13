import os
import sys
import unittest
from unittest.mock import Mock, patch
from flashmemory.zvec_engine import ZvecEngine


class BM25ConfigTest(unittest.TestCase):
    def test_disabled_bm25_does_not_load_encoder(self):
        extension = Mock()
        with patch.dict(os.environ, {"FM_BM25_ENABLED": "false"}), patch.dict(sys.modules, {"zvec.extension": extension}):
            engine = ZvecEngine("/unused", 1024)
            self.assertEqual(engine._generate_bm25_sparse("部署验收"), {})
            extension.BM25EmbeddingFunction.assert_not_called()
