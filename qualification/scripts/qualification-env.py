#!/usr/bin/env python3
"""Run a qualification command with tokens from a private file or Keychain."""

import argparse
import json
import os
import stat
from pathlib import Path
import subprocess
import sys


class ConfigurationError(Exception):
    pass


def load_config(path):
    try:
        with path.open(encoding="utf-8") as source:
            config = json.load(source)
    except (OSError, ValueError):
        raise ConfigurationError(f"Cannot read qualification locator: {path}") from None
    if not isinstance(config, dict):
        raise ConfigurationError("Qualification locator must contain a JSON object")
    for field in ("aws_profile", "region"):
        if not isinstance(config.get(field), str) or not config[field].strip():
            raise ConfigurationError(f"Qualification locator requires {field}")
    return config


def token_from_keychain(config, kind, runner=subprocess.run):
    item = config.get(kind)
    if not isinstance(item, dict):
        raise ConfigurationError(f"Qualification locator requires a {kind} Keychain entry")
    service, account = item.get("keychain_service"), item.get("keychain_account")
    if not all(isinstance(value, str) and value.strip() for value in (service, account)):
        raise ConfigurationError(f"Qualification locator requires {kind} service and account")
    try:
        result = runner(
            ["/usr/bin/security", "find-generic-password", "-s", service, "-a", account, "-w"],
            stdout=subprocess.PIPE, stderr=subprocess.PIPE, check=False,
        )
    except OSError:
        raise ConfigurationError(f"Cannot access Keychain item {service} for {account}") from None
    if result.returncode != 0:
        raise ConfigurationError(f"Keychain lookup failed for {service} (account {account})")
    try:
        value = result.stdout.decode("utf-8").rstrip("\r\n")
    except UnicodeDecodeError:
        raise ConfigurationError(f"Keychain item {service} is not a UTF-8 token") from None
    if not value:
        raise ConfigurationError(f"Keychain item {service} contains an empty token")
    return value


def token_from_file(filename):
    path = Path(filename).expanduser()
    try:
        fd = os.open(path, os.O_RDONLY | getattr(os, "O_NOFOLLOW", 0))
        with os.fdopen(fd, "rb") as source:
            metadata = os.fstat(source.fileno())
            if not stat.S_ISREG(metadata.st_mode) or metadata.st_uid != os.getuid() or metadata.st_mode & 0o077:
                raise ConfigurationError("Token file must be a user-owned regular file with permissions 0600 or stricter")
            data = source.read(65537)
    except OSError:
        raise ConfigurationError("Cannot read configured qualification token file") from None
    if len(data) > 65536:
        raise ConfigurationError("Qualification token file exceeds the size limit")
    try:
        value = data.decode("utf-8").strip()
    except UnicodeDecodeError:
        raise ConfigurationError("Qualification token file is not UTF-8") from None
    if not value or "\n" in value or "\r" in value or "\x00" in value:
        raise ConfigurationError("Qualification token file must contain a single nonempty token")
    return value


def child_environment(config, base, require_docker, require_hf, runner=subprocess.run):
    env = dict(base)
    for variable, field in (("AWS_PROFILE", "aws_profile"), ("LVX_E2E_AWS_EXPECT_PROFILE", "aws_profile"),
                            ("AWS_REGION", "region"), ("AWS_DEFAULT_REGION", "region"),
                            ("LVX_E2E_AWS_EXPECT_REGION", "region")):
        existing = env.get(variable, "").strip()
        if existing and existing != config[field]:
            raise ConfigurationError(f"{variable} differs from the configured {field}")
    if not env.get("AWS_PROFILE", "").strip():
        env["AWS_PROFILE"] = config["aws_profile"]
    if not env.get("AWS_REGION", "").strip():
        env["AWS_REGION"] = config["region"]
    for required, variable, kind in ((require_docker, "DOCKER_HUB_TOKEN", "dockerhub"),
                                     (require_hf, "HUGGING_FACE_TOKEN", "huggingface")):
        if required and not env.get(variable, "").strip():
            item = config.get(kind)
            filename = item.get("token_file") if isinstance(item, dict) else None
            if filename is not None:
                if not isinstance(filename, str) or not filename.strip():
                    raise ConfigurationError(f"Invalid {kind} token file reference")
                env[variable] = token_from_file(filename)
            else:
                env[variable] = token_from_keychain(config, kind, runner)
    return env


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--config", type=Path, default=Path.home() / ".config/lvx-deploy/qualification.json")
    parser.add_argument("--dockerhub", action="store_true", help="Load Docker Hub token if absent")
    parser.add_argument("--huggingface", action="store_true", help="Load Hugging Face token if absent")
    parser.add_argument("command", nargs=argparse.REMAINDER, help="Command after --")
    args = parser.parse_args(argv)
    command = args.command[1:] if args.command[:1] == ["--"] else args.command
    if not command:
        parser.error("provide a command after --")
    try:
        config = load_config(args.config)
        env = child_environment(config, os.environ, args.dockerhub, args.huggingface)
        return subprocess.run(command, env=env, check=False).returncode
    except ConfigurationError as exc:
        print(f"qualification-env: {exc}", file=sys.stderr)
    except OSError:
        print("qualification-env: unable to launch the requested command", file=sys.stderr)
    return 1


if __name__ == "__main__":
    sys.exit(main())
