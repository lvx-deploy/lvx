# Copyright 2026 Lucas Verdante
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

import json
from pathlib import Path
import tempfile
import tracemalloc
import unittest

import warm_model_storage as storage


class WarmModelStorageTest(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        self.addCleanup(self.directory.cleanup)
        self.root = Path(self.directory.name)

    def write(self, name, contents=b"weights"):
        path = self.root / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(contents)
        return path

    def test_safetensors_preferred_and_only_indexed_files_read(self):
        self.write("model-1.safetensors", b"first")
        self.write("model-2.safetensors", b"second")
        self.write("duplicate.safetensors")
        self.write("pytorch_model.bin")
        self.write("original/model.pt")
        self.write("model.safetensors.index.json", json.dumps({"weight_map": {
            "a": "model-1.safetensors", "b": "model-1.safetensors", "c": "model-2.safetensors",
        }}).encode())
        self.assertEqual(storage.warm(self.root), (2, 11))

    def test_pytorch_fallback_skips_training_state(self):
        self.write("pytorch_model.bin", b"123")
        for name in storage.TRAINING_FILES:
            self.write(name)
        self.assertEqual(storage.warm(self.root), (1, 3))

    def test_unknown_format_is_left_to_runtime(self):
        self.write("config.json", b"{}")
        self.assertEqual(storage.warm(self.root), (0, 0))

    def test_external_symlink_is_rejected_and_internal_link_deduplicated(self):
        weights = self.write("model.safetensors")
        (self.root / "link.safetensors").symlink_to(weights)
        self.assertEqual(storage.warm(self.root), (1, 7))
        with tempfile.TemporaryDirectory() as outside:
            path = Path(outside) / "weights"
            path.write_bytes(b"external")
            (self.root / "outside.safetensors").symlink_to(path)
            with self.assertRaises(ValueError):
                storage.warm(self.root)

    def test_missing_indexed_checkpoint_fails(self):
        self.write("model.safetensors")
        self.write("model.safetensors.index.json", b'{"weight_map":{"a":"missing.safetensors"}}')
        with self.assertRaises(FileNotFoundError):
            storage.warm(self.root)

    def test_reads_entire_large_checkpoint_with_bounded_memory(self):
        path = self.root / "model.safetensors"
        size = 256 * 1024 * 1024 + 7
        with path.open("wb") as source:
            source.truncate(size)  # Sparse fixture, including a final partial block.
        tracemalloc.start()
        try:
            self.assertEqual(storage.warm(self.root), (1, size))
            _, peak = tracemalloc.get_traced_memory()
        finally:
            tracemalloc.stop()
        self.assertLess(peak, 2 * storage.BLOCK_BYTES)


if __name__ == "__main__":
    unittest.main()
