import pathlib
import tempfile
import unittest
from unittest.mock import Mock

from flashmemory.zvec_engine import ZvecEngine


class CollectionSafetyTest(unittest.TestCase):
    def test_open_failure_preserves_collection_and_lock(self):
        for message in ['Cannot lock read-write collection', 'recovery idmap failed', 'segment path not found']:
            with self.subTest(message=message), tempfile.TemporaryDirectory() as directory:
                path = pathlib.Path(directory) / 'functions'
                path.mkdir()
                lock = path / 'LOCK'
                lock.write_text('active lock')
                data = path / 'data.bin'
                data.write_bytes(b'existing vector data')
                module = Mock()
                module.open.side_effect = RuntimeError(message)
                create = Mock(return_value='replacement')
                engine = ZvecEngine(directory, 1024)
                with self.assertRaises(RuntimeError):
                    engine._try_open_collection(module, str(path), False, create)
                self.assertEqual(lock.read_text(), 'active lock')
                self.assertEqual(data.read_bytes(), b'existing vector data')
                create.assert_not_called()

    def test_new_collection_can_be_created(self):
        with tempfile.TemporaryDirectory() as directory:
            create = Mock(return_value='created')
            engine = ZvecEngine(directory, 1024)
            self.assertEqual(engine._try_open_collection(Mock(), str(pathlib.Path(directory) / 'new'), False, create), 'created')
            create.assert_called_once()
