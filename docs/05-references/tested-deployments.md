# Tested deployments

Seven configurations passed the November 2026 deployment tests on AWS. Each served an authenticated
API and completed **150 measured streaming requests without failures**.

These tests used different development builds. The full set of configurations still awaits review
and was not retested on v0.1.0. Check [Supported inference](../03-guides/supported-inference.md) for
the current support contract.

## Quick start

On December 27, 2026, the [quick start](../01-getting-started/03-quick-start.md) passed on commit
[`570421f`](https://github.com/lvx-deploy/lvx/commit/570421f761f21c3e6a71a1b48dc1e08560760b10),
released as [v0.1.0](https://github.com/lvx-deploy/lvx/releases/tag/v0.1.0). It used
`Qwen/Qwen2.5-0.5B-Instruct` with the default `vllm@v0.34.0` settings and `g5.xlarge` for both the
image worker and the service in `us-east-1`.

The API rejected missing and invalid keys. With a valid key, the test listed models and received
both streaming and non-streaming chat responses. A repeat deployment made no changes, and project
teardown passed. This check did not repeat the November performance tests.

## Tested configurations

All seven runs used the same baseline settings.

- **Runtime** — `vllm@v0.34.0`, the CLI default
- **AWS region** — `us-east-1`
- **Hardware** — `x86_64` with one NVIDIA GPU per instance and the same instance type for build and
  service
- **Context** — 8,192 tokens for prompt and output combined

Each run pinned a model revision. The linked Hugging Face model cards describe the checkpoints and
access requirements and may have changed since testing.

| Model / checkpoint                                                                       | Weight precision | Build and service instance | GPU  | Test date  |
| ---------------------------------------------------------------------------------------- | ---------------- | -------------------------- | ---- | ---------- |
| [Qwen3.5 4B](https://huggingface.co/Qwen/Qwen3.5-4B)                                     | BF16             | `g6.xlarge`                | L4   | 2026-11-25 |
| [Qwen3.5 9B](https://huggingface.co/Qwen/Qwen3.5-9B)                                     | BF16             | `g5.xlarge`                | A10G | 2026-11-29 |
| [Qwen3.5 9B](https://huggingface.co/Qwen/Qwen3.5-9B)                                     | BF16             | `g6.2xlarge`               | L4   | 2026-11-26 |
| [Ministral 3 8B Instruct](https://huggingface.co/mistralai/Ministral-3-8B-Instruct-2512) | Native FP8       | `g6.2xlarge`               | L4   | 2026-11-28 |
| [Llama 3.1 8B Instruct](https://huggingface.co/meta-llama/Llama-3.1-8B-Instruct)         | BF16             | `g5.2xlarge`               | A10G | 2026-11-28 |
| [Gemma 4 E4B-it](https://huggingface.co/google/gemma-4-E4B-it)                           | BF16             | `g6e.2xlarge`              | L40S | 2026-11-28 |
| [Qwen3.8 27B FP8](https://huggingface.co/Qwen/Qwen3.8-27B-FP8)                           | Native FP8       | `g6e.4xlarge`              | L40S | 2026-11-29 |

## What the tests demonstrated

Each configuration completed image build, service startup, authenticated model listing, chat
completions, and streaming through the load balancer and `lvx-auth`.

| Area                | What the runs exercised                                                                            |
| ------------------- | -------------------------------------------------------------------------------------------------- |
| Deployment          | Detach and resume, replacement instances, scaling to zero and restoring capacity, project teardown |
| Access and logging  | Key rate limits, token rotation, usage events, and privacy checks                                  |
| Model compatibility | Loading and chat templates across Qwen, Ministral, Llama, and Gemma                                |
| Gated access        | Download of the official Llama checkpoint with configured Hugging Face credentials                 |
| Text-only input     | Applicable Qwen, Ministral, and Gemma runs accepted text chat and rejected media inputs.           |

### Reading the hardware results

- **Qwen3.5 9B** ran on an A10G and an L4 with the same pinned checkpoint. The hosts also differed
  in CPU and RAM.
- **Checkpoint sizes** ranged from a 4B Qwen model to a 27B native-FP8 model on one GPU.
- **Gemma E4B** describes effective parameters. The label alone doesn't tell you how much memory the
  weights require.

## Scope of the results

- Each result applies to its recorded model revision, runtime digest, instance type, context length,
  date, and CLI candidate.
- The runs don't establish that all seven configurations passed on the current checkout or any
  single release candidate.
- Other compatible models can be used. These tests don't establish model quality, production
  capacity, or fit at another context length.
- Allow time for startup. Some runs spent tens of minutes reading checkpoint data from storage
  alone.

Compare [instance types](../03-guides/instance-types.md) for your workload or follow the
[quick start](../01-getting-started/03-quick-start.md) to deploy a first API.
