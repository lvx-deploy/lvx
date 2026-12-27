# 02. Install the LVX Deploy CLI

## macOS and Linux

Use [Homebrew](https://brew.sh/) on macOS (Apple silicon or Intel) or Linux (x86-64).

```bash
brew install lvx-deploy/tap/lvx
lvx version
```

Homebrew installs completions for Bash, Zsh, and Fish. The CLI includes `lvx-auth`. You can create a
project in any writable directory without installing Go or cloning the source. You'll still need
[AWS access](01-aws-setup.md) and Docker Hub credentials for the [quick start](03-quick-start.md).

### Upgrade or uninstall

Back up each project's `lvx-plan.yaml` and `lvx-state.yaml` before upgrading.

```bash
brew update
brew upgrade lvx-deploy/tap/lvx
lvx version
```

To uninstall the CLI, run `brew uninstall lvx-deploy/tap/lvx`.

**Uninstalling may leave AWS resources running.** To stop charges for a deployment you no longer
require, follow [Project teardown](../02-deployment/12-project-teardown.md) before uninstalling.

### Install without Homebrew

Download the archive for your computer and `SHA256SUMS` from
[GitHub Releases](https://github.com/lvx-deploy/lvx/releases/latest). Save both files in a new
directory, then open a terminal there.

| Computer           | Archive suffix         |
| ------------------ | ---------------------- |
| Mac, Apple silicon | `_darwin_arm64.tar.gz` |
| Mac, Intel         | `_darwin_amd64.tar.gz` |
| Linux, x86-64      | `_linux_amd64.tar.gz`  |

Verify the download on macOS with `shasum -a 256 --check --ignore-missing SHA256SUMS` or on Linux
with `sha256sum --check --ignore-missing SHA256SUMS`. Check that the archive you downloaded shows
`OK` before extracting it.

The macOS binaries in v0.1.0 lack an Apple Developer ID signature. macOS may block the first launch
after a browser download. If that happens, use [Homebrew](#macos-and-linux) or
[build from source](#build-from-source).

```bash
tar -xzf lvx_*.tar.gz
./lvx version
```

[Install the binary on your PATH](../04-advanced/build-from-source.md#install-on-your-path). Keep
the license and third-party notices that came with the archive.

## Windows

**Native Windows and WSL installation and deployment haven't been qualified for release.**

If you're trying LVX Deploy on Windows, use Windows Subsystem for Linux (WSL 2) with a Linux
distribution such as Ubuntu.

1. Install Git, Go, and the AWS CLI inside WSL.
2. [Configure AWS access](01-aws-setup.md) in the WSL terminal.
3. Keep the checkout and project files in the Linux filesystem. Build and run `lvx` from WSL.

## Build from source

Build the CLI from the [LVX Deploy repository](https://github.com/lvx-deploy/lvx). Follow the
[build instructions](../04-advanced/build-from-source.md) to clone the repository, compile `lvx`,
and install it on your `PATH`.

Development builds use Go and the checkout to build images. The
[release build](../04-advanced/build-from-source.md#build-a-release-binary) packages the sidecar
inside `lvx`, so you can run it from any project directory without Go.

## Next step

Follow the [quick start](03-quick-start.md) to deploy your first model.
