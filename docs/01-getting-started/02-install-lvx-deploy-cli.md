# 02. Install the LVX Deploy CLI

## macOS and Linux

[Build the CLI from source](#build-from-source). The Homebrew formula isn't available yet.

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
