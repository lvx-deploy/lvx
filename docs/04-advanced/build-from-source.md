# Build from source

Install Git and **Go 1.27.5 or later**. Clone the
[LVX Deploy repository](https://github.com/lvx-deploy/lvx).

```bash
git clone https://github.com/lvx-deploy/lvx.git
cd lvx
```

If you already have a checkout, run the build commands from its root, where `go.mod` lives.

## Build a development binary

```bash
go build -o lvx .
./lvx version
./lvx --help
```

Check the output of `./lvx version` before installing the binary.

| Field     | What to expect                                                                                   |
| --------- | ------------------------------------------------------------------------------------------------ |
| `Version` | `0.0.0-dev`, even on a tagged commit                                                             |
| `Commit`  | First eight characters of the Git commit when Go records it, plus `(modified)` for local changes |
| `Built`   | Build time when available                                                                        |

Missing commit or build time information appears as `unknown`.

Development builds compile [`lvx-auth`](lvx-auth-sidecar.md) from the current checkout when building
an image. Keep Go on your `PATH` and create projects under the checkout's ignored `.lvx-deploy/`
directory. Running `go build` at a release tag still produces a development binary.

## Build a release binary

Start with a clean checkout. Exactly one release tag in the form `vMAJOR.MINOR.PATCH` must point to
the current commit.

```bash
bash ./scripts/build-release.sh
```

The script builds the Linux AMD64 `lvx-auth` sidecar from the same commit and embeds it in the
native CLI. It uses `sha256sum` or `shasum` to record the sidecar's SHA-256 digest. It verifies the
version, commit, and UTC build time with `lvx version`, then prints the digest and the path to the
standalone binary under `dist/`. It leaves Git tags and published releases unchanged.

After installation, a release binary can build images from any project directory without Go or a
source checkout. For pending image builds, `lvx preflight` checks that the packaged sidecar matches
the target architecture and its recorded digest. If the check fails, reinstall a compatible CLI
release.

## Install on your PATH

**The copy replaces any existing `$HOME/.local/bin/lvx`.** If you built a release from source,
replace `./lvx` in the copy command with the path printed by the release script. For a downloaded
release, run the commands from the directory where you extracted `lvx`.

```bash
mkdir -p "$HOME/.local/bin"
cp ./lvx "$HOME/.local/bin/lvx"
export PATH="$HOME/.local/bin:$PATH"
lvx version
```

- **New terminals.** Add the `export PATH` line to your shell configuration.
- **First deployment.** Follow the [quick start](../01-getting-started/03-quick-start.md).

## Upgrade or remove the CLI

`lvx update` shows your installed version, upgrade instructions, and a link to the source
repository. It doesn't check for releases or install them.

If you installed with Homebrew, follow the
[Homebrew upgrade instructions](../01-getting-started/02-install-lvx-deploy-cli.md#upgrade-or-uninstall).

File formats can change between releases. An older binary may be unable to read files saved by a
newer version.

1. **Back up `lvx-plan.yaml` and `lvx-state.yaml` for each project.**
2. Check out a reviewed revision and rebuild the CLI.
3. [Replace the installed binary](#install-on-your-path) and verify its version.

Removing the binary leaves project files and AWS resources in place. To remove cloud resources,
follow [Project teardown](../02-deployment/12-project-teardown.md).
