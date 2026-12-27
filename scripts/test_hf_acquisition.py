"""Offline checks for both embedded workers' Hugging Face file selection."""

import ast
import io
import json
import pathlib
import tempfile
import time
import types
import unittest
import urllib.error
import urllib.parse
import urllib.request

ROOT = pathlib.Path(__file__).resolve().parents[1]
WORKERS = (
    ROOT / "internal/deploy/providers/aws/workers/imagebuild/image_build_worker.py",
    ROOT / "internal/deploy/providers/aws/workers/modelstaging/model_staging_worker.py",
)
FILES = (
    "config.json", "params.json", "tekken.json", "tokenizer.json",
    "tokenizer_config.json", "chat_template.jinja", "model.safetensors.index.json",
    "model-00001-of-00003.safetensors", "consolidated.safetensors", "unused.h5",
)


def load_acquisition_functions(path, urlopen):
    tree = ast.parse(path.read_text())
    selected = [node for node in tree.body if isinstance(node, ast.FunctionDef)
                and node.name in {"hf_headers", "list_hf_files", "download_hf_file"}]
    namespace = {
        "json": json,
        "Path": pathlib.Path,
        "time": time,
        "urllib": types.SimpleNamespace(parse=urllib.parse, request=types.SimpleNamespace(
            Request=urllib.request.Request, urlopen=urlopen)),
        "HF_BASE": "https://huggingface.co",
        "HF_TOKEN": "fixture-token",
        "IGNORE_EXTS": (".msgpack", ".h5"),
    }
    exec(compile(ast.Module(body=selected, type_ignores=[]), str(path), "exec"), namespace)
    return namespace


class Response(io.BytesIO):
    headers = {}


class AcquisitionTests(unittest.TestCase):
    def test_both_workers_preserve_mistral_artifacts_and_authenticate(self):
        for worker in WORKERS:
            with self.subTest(worker=worker.name):
                def open_fixture(request):
                    self.assertEqual(request.get_header("Authorization"), "Bearer fixture-token")
                    self.assertIn("/tree/immutable-revision", request.full_url)
                    return Response(json.dumps([{"type": "file", "path": name} for name in FILES]).encode())

                functions = load_acquisition_functions(worker, open_fixture)
                result = functions["list_hf_files"]("mistralai/example", "immutable-revision")
                self.assertEqual(result, list(FILES[:-1]))

    def test_workers_escape_revision_and_filename_without_changing_local_path(self):
        for worker in WORKERS:
            with self.subTest(worker=worker.name), tempfile.TemporaryDirectory() as directory:
                filename = "data/café #1%.json"
                urls = []

                def open_fixture(request):
                    urls.append(request.full_url)
                    if len(urls) == 1:
                        return Response(json.dumps([{"type": "file", "path": filename}]).encode())
                    return Response(b"fixture")

                functions = load_acquisition_functions(worker, open_fixture)
                functions.update(LOCAL_MODEL_DIR=directory, LOCAL_DIR=directory)
                files = functions["list_hf_files"]("org/model", "refs/pr/1")
                functions["download_hf_file"]("org/model", "refs/pr/1", files[0])
                self.assertEqual(urls, [
                    "https://huggingface.co/api/models/org/model/tree/refs%2Fpr%2F1?recursive=true",
                    "https://huggingface.co/org/model/resolve/refs%2Fpr%2F1/data/caf%C3%A9%20%231%25.json?download=true",
                ])
                self.assertEqual((pathlib.Path(directory) / filename).read_bytes(), b"fixture")

    def test_gated_failure_does_not_include_token_in_exception(self):
        for worker in WORKERS:
            with self.subTest(worker=worker.name):
                def unauthorized(request):
                    raise urllib.error.HTTPError(request.full_url, 401, "Unauthorized", {}, None)

                functions = load_acquisition_functions(worker, unauthorized)
                with self.assertRaises(urllib.error.HTTPError) as caught:
                    functions["list_hf_files"]("meta-llama/example", "immutable-revision")
                self.assertNotIn("fixture-token", str(caught.exception))


if __name__ == "__main__":
    unittest.main()
