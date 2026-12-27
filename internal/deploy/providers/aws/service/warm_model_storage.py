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

"""Read baked checkpoints sequentially before mmap touches cold EBS blocks."""

from concurrent.futures import ThreadPoolExecutor
import json
from pathlib import Path
import stat
import sys
import time


BLOCK_BYTES = 16 * 1024 * 1024
READERS = 8
TRAINING_FILES = {
    "training_args.bin", "optimizer.bin", "optimizer.pt", "scheduler.pt", "scaler.pt",
}


def checkpoint_files(directory):
    root = Path(directory).resolve(strict=True)
    # Match the normal loader's preference. Do not traverse original/ or read
    # training state and duplicate PyTorch weights alongside safetensors.
    for pattern in ("*.safetensors", "*.bin", "*.pt"):
        files = sorted(p for p in root.glob(pattern) if p.name not in TRAINING_FILES)
        if files:
            break
    index = root / "model.safetensors.index.json"
    if files and files[0].suffix == ".safetensors" and index.is_file():
        with index.open() as source:
            names = set(json.load(source)["weight_map"].values())
        files = sorted(root / name for name in names)
    resolved = set()
    for path in files:
        path = path.resolve(strict=True)
        if root not in path.parents or not stat.S_ISREG(path.stat().st_mode):
            raise ValueError("checkpoint must be a regular file within the model directory")
        resolved.add(path)
    return sorted(resolved)


def read_checkpoint(path):
    # Reuse one buffer per reader; never allocate a checkpoint-sized byte string.
    buffer = bytearray(BLOCK_BYTES)
    total = 0
    with path.open("rb", buffering=0) as source:
        while True:
            count = source.readinto(buffer)
            if not count:
                return total
            total += count


def warm(directory):
    files = checkpoint_files(directory)
    if not files:
        return 0, 0  # Leave unfamiliar formats to the inference runtime.
    with ThreadPoolExecutor(max_workers=min(READERS, len(files))) as pool:
        return len(files), sum(pool.map(read_checkpoint, files))


if __name__ == "__main__":
    started = time.monotonic()
    try:
        count, size = warm(sys.argv[1])
    except (OSError, ValueError, TypeError, KeyError):
        # Do not expose repository-controlled filenames or metadata in boot logs.
        print("LVX service boot failed: could not read model checkpoints", file=sys.stderr)
        sys.exit(1)
    print("LVX service boot: model storage prepared "
          f"(files={count}, bytes={size}, seconds={time.monotonic() - started:.1f})")
