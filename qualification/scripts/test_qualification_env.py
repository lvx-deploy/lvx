import importlib.util
from pathlib import Path
import subprocess
import tempfile
import unittest


spec = importlib.util.spec_from_file_location("qualification_env", Path(__file__).with_name("qualification-env.py"))
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)


class QualificationEnvTests(unittest.TestCase):
    def setUp(self):
        self.config = {
            "aws_profile": "qualification", "region": "us-west-2",
            "dockerhub": {"keychain_service": "docker-test", "keychain_account": "test-user"},
            "huggingface": {"keychain_service": "hf-test", "keychain_account": "test-user"},
        }

    def test_existing_token_wins_and_unused_token_is_not_loaded(self):
        def fail(*args, **kwargs):
            self.fail("Keychain should not be queried")

        env = module.child_environment(self.config, {"DOCKER_HUB_TOKEN": "existing"}, True, False, fail)
        self.assertEqual(env["DOCKER_HUB_TOKEN"], "existing")
        self.assertNotIn("HUGGING_FACE_TOKEN", env)
        self.assertEqual(env["AWS_PROFILE"], "qualification")

    def test_required_token_is_captured_and_delivered_to_child_environment(self):
        def lookup(args, **kwargs):
            self.assertEqual(args[-4:], ["-s", "docker-test", "-a", "test-user", "-w"][-4:])
            self.assertEqual(kwargs["stdout"], subprocess.PIPE)
            return subprocess.CompletedProcess(args, 0, b"sentinel-secret\n", b"")

        env = module.child_environment(self.config, {}, True, False, lookup)
        self.assertEqual(env["DOCKER_HUB_TOKEN"], "sentinel-secret")

    def test_lookup_failure_redacts_stderr(self):
        def lookup(args, **kwargs):
            return subprocess.CompletedProcess(args, 1, b"", b"sentinel-secret")

        with self.assertRaises(module.ConfigurationError) as failure:
            module.child_environment(self.config, {}, True, False, lookup)
        self.assertNotIn("sentinel-secret", str(failure.exception))
        self.assertIn("docker-test", str(failure.exception))

    def test_profile_or_region_mismatch_fails_before_lookup(self):
        for variable, value in (("AWS_PROFILE", "other"), ("LVX_E2E_AWS_EXPECT_REGION", "us-east-1")):
            with self.subTest(variable=variable):
                with self.assertRaises(module.ConfigurationError):
                    module.child_environment(self.config, {variable: value}, True, False,
                                             lambda *a, **k: self.fail("unexpected lookup"))

    def test_empty_profile_and_region_are_populated(self):
        env = module.child_environment(self.config, {"AWS_PROFILE": "", "AWS_REGION": ""}, False, False)
        self.assertEqual(env["AWS_PROFILE"], "qualification")
        self.assertEqual(env["AWS_REGION"], "us-west-2")

    def test_token_file_and_permissions(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "token"
            path.write_text("sentinel-secret\n", encoding="utf-8")
            path.chmod(0o600)
            self.config["dockerhub"]["token_file"] = str(path)
            env = module.child_environment(self.config, {}, True, False)
            self.assertEqual(env["DOCKER_HUB_TOKEN"], "sentinel-secret")
            path.chmod(0o644)
            with self.assertRaises(module.ConfigurationError) as failure:
                module.child_environment(self.config, {}, True, False)
            self.assertNotIn("sentinel-secret", str(failure.exception))


if __name__ == "__main__":
    unittest.main()
